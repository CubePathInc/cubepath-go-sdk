package cubepath

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
)

// ManagedDatabaseService handles communication with the Managed Databases (MySQL, PostgreSQL,
// Valkey, ClickHouse and Apache Kafka) related methods of the CubePath API.
//
// Every change is applied asynchronously: a database is created with status "provisioning",
// and scaling, credential rotation and configuration changes move it to "scaling" or
// "updating". Poll Get until the status is back to "active" before the next operation (the
// API answers 409 while another operation of the same database is running).
type ManagedDatabaseService interface {
	// ListPlans returns the plans per location. Engine (one of the names ListEngines
	// returns, such as "mysql", "clickhouse" or "kafka") filters the list; leave it empty for
	// every engine. Prices are per node per hour.
	ListPlans(ctx context.Context, engine string) ([]ManagedDatabaseLocationPlans, error)
	// ListEngines returns the engines the platform offers with their versions, node counts,
	// endpoints, features and tunable parameters.
	ListEngines(ctx context.Context) ([]ManagedDatabaseEngine, error)

	List(ctx context.Context) ([]ManagedDatabaseSummary, error)
	Get(ctx context.Context, uuid string) (*ManagedDatabase, error)
	Create(ctx context.Context, req *CreateManagedDatabaseRequest) (*ManagedDatabaseCreated, error)
	Update(ctx context.Context, uuid string, req *UpdateManagedDatabaseRequest) error
	// Delete deletes the database and all its data. A protected database, or one that is
	// still provisioning, cannot be deleted.
	Delete(ctx context.Context, uuid string) error
	SetProtection(ctx context.Context, uuid string, enabled bool) error

	// Backup starts a full backup right now, in addition to the daily one. The database stays
	// available while it runs.
	Backup(ctx context.Context, uuid string) (*ManagedDatabaseBackupResponse, error)
	// Restore creates a new database from the backups of an existing one; the original is
	// never touched. Provisioning continues in the background: poll Get until the new
	// database is "active".
	Restore(ctx context.Context, uuid string, req *RestoreManagedDatabaseRequest) (*ManagedDatabaseCreated, error)

	// Scale changes the number of replicas or the plan. Set exactly one of Replicas and PlanUUID.
	Scale(ctx context.Context, uuid string, req *ScaleManagedDatabaseRequest) (*ManagedDatabaseScaleResponse, error)
	// GetCredentials returns the admin user, password and connection URI. Only available
	// while the database is active or degraded.
	GetCredentials(ctx context.Context, uuid string) (*ManagedDatabaseCredentials, error)
	// RotateCredentials sets a new admin password in the background. Read it with
	// GetCredentials once the database is active again.
	RotateCredentials(ctx context.Context, uuid string) error
	GetConfig(ctx context.Context, uuid string) (*ManagedDatabaseConfig, error)
	// UpdateConfig changes tunable parameters. RequiresRestart in the response lists the
	// parameters that are applied with a rolling restart.
	UpdateConfig(ctx context.Context, uuid string, params map[string]interface{}) (*ManagedDatabaseConfigUpdateResponse, error)
	GetMetrics(ctx context.Context, uuid string, opts *ManagedDatabaseMetricsOptions) (*ManagedDatabaseMetrics, error)

	// Logical databases
	ListDatabases(ctx context.Context, uuid string) ([]ManagedDatabaseLogicalDatabase, error)
	CreateDatabase(ctx context.Context, uuid, name string) (*ManagedDatabaseLogicalDatabaseCreated, error)
	DeleteDatabase(ctx context.Context, uuid, databaseUUID string) error

	// Users
	ListUsers(ctx context.Context, uuid string) ([]ManagedDatabaseUser, error)
	// CreateUser creates a database user. Leave Password empty to have one generated; the
	// password is only returned by this call.
	CreateUser(ctx context.Context, uuid string, req *CreateManagedDatabaseUserRequest) (*ManagedDatabaseUserCreated, error)
	// UpdateUser changes the access level and the logical databases of a user. The change is
	// applied in the background.
	UpdateUser(ctx context.Context, uuid, userUUID string, req *UpdateManagedDatabaseUserRequest) (*ManagedDatabaseUserUpdated, error)
	DeleteUser(ctx context.Context, uuid, userUUID string) error

	// Apache Kafka topics. Every change is applied in the background: follow Status.
	ListTopics(ctx context.Context, uuid string) ([]ManagedDatabaseTopic, error)
	CreateTopic(ctx context.Context, uuid string, req *CreateManagedDatabaseTopicRequest) (*ManagedDatabaseTopicChange, error)
	UpdateTopic(ctx context.Context, uuid, topicUUID string, req *UpdateManagedDatabaseTopicRequest) (*ManagedDatabaseTopicChange, error)
	DeleteTopic(ctx context.Context, uuid, topicUUID string) (*ManagedDatabaseTopicChange, error)

	// Apache Kafka ACL rules: what each user can do on which topics and consumer groups.
	// A new user has access to nothing until it gets a rule.
	ListACLs(ctx context.Context, uuid string) ([]ManagedDatabaseACL, error)
	CreateACL(ctx context.Context, uuid string, req *CreateManagedDatabaseACLRequest) (*ManagedDatabaseACLCreated, error)
	DeleteACL(ctx context.Context, uuid, aclUUID string) error
}

// ManagedDatabasePlan represents a Managed Database plan. PricePerHour is per node.
type ManagedDatabasePlan struct {
	UUID         string  `json:"uuid"`
	Name         string  `json:"name"`
	Description  string  `json:"description"`
	Engine       string  `json:"engine"`
	CPU          int     `json:"cpu"`
	MemoryGB     int     `json:"memory_gb"`
	StorageGB    int     `json:"storage_gb"`
	MaxReplicas  int     `json:"max_replicas"`
	PricePerHour float64 `json:"price_per_hour"`
	// Versions are the engine versions an instance on the plan can be created with, newest
	// first (the first is the default). Limits holds the limits of the plan that matter to a
	// customer (max_partitions, max_partitions_per_topic, producer_byte_rate,
	// consumer_byte_rate, max_table_num_to_throw); a value is nil when the plan sets none.
	Versions []string        `json:"versions,omitempty"`
	Limits   map[string]*int `json:"limits,omitempty"`
}

// ManagedDatabaseLocationPlans represents the plans available at a location.
type ManagedDatabaseLocationPlans struct {
	LocationName        string                `json:"location_name"`
	LocationDescription string                `json:"location_description"`
	Plans               []ManagedDatabasePlan `json:"plans"`
}

// ManagedDatabaseSummary represents a Managed Database in a list. EndpointHost and
// EndpointPort are nil until the database is provisioned.
type ManagedDatabaseSummary struct {
	UUID         string  `json:"uuid"`
	ProjectID    int     `json:"project_id"`
	Name         string  `json:"name"`
	Label        *string `json:"label"`
	Engine       string  `json:"engine"`
	Version      string  `json:"version"`
	Status       string  `json:"status"`
	EndpointHost *string `json:"endpoint_host"`
	EndpointPort *int    `json:"endpoint_port"`
	Replicas     int     `json:"replicas"`
	Protected    bool    `json:"protected"`
}

// ManagedDatabase represents a Managed Database with its plan, location and backup policy.
// Credentials are not included; use GetCredentials.
type ManagedDatabase struct {
	ManagedDatabaseSummary
	Topology            string              `json:"topology"`
	Plan                ManagedDatabasePlan `json:"plan"`
	Location            Location            `json:"location"`
	BackupEnabled       bool                `json:"backup_enabled"`
	BackupScheduleCron  *string             `json:"backup_schedule_cron"`
	BackupRetentionDays int                 `json:"backup_retention_days"`
	// BackupHourUTC is the hour of the daily full backup (nil when unknown).
	BackupHourUTC *int `json:"backup_hour_utc"`
	// EngineVersion is the lowest exact engine version among the active servers; Version
	// stays the series chosen at creation. Only set by Get.
	EngineVersion *string `json:"engine_version"`
	// ReadHost is the host for reads (nil for engines without one, such as ClickHouse and Kafka).
	ReadHost    *string `json:"read_host"`
	BillingType string  `json:"billing_type"`
	UpdatedAt   string  `json:"updated_at"`
	// AllowedCIDRs are the networks typed on the database (not the ones that come from its
	// lists); nil means none were typed.
	AllowedCIDRs []string `json:"allowed_cidrs"`
	// AllowedCIDRLists are the uuids of the Managed Lists (kind ip) whose items are also
	// allowed to connect. Empty when the database uses no list.
	AllowedCIDRLists []string `json:"allowed_cidr_lists"`
	// AllowedCIDRsEffective is what the firewall applies: AllowedCIDRs plus the items of
	// AllowedCIDRLists, sorted and without duplicates. nil means any address can connect.
	AllowedCIDRsEffective []string `json:"allowed_cidrs_effective"`
	// RestoreReport is set on a finished Apache Kafka restore; nil otherwise.
	RestoreReport *ManagedDatabaseRestoreReport `json:"restore_report"`
}

// ManagedDatabaseRestoreReport says what a restored Apache Kafka database got: a summary,
// every restored topic with its gaps and final retention, and warnings.
type ManagedDatabaseRestoreReport struct {
	Summary  string                        `json:"summary"`
	Topics   []ManagedDatabaseRestoreTopic `json:"topics"`
	Warnings []string                      `json:"warnings"`
}

// ManagedDatabaseRestoreTopic is a restored topic. Records and the retentions are nil when
// the backup did not say. RetentionExtended is true when the retention was lengthened so
// the restored records are not deleted at once.
type ManagedDatabaseRestoreTopic struct {
	Name                string                      `json:"name"`
	Records             *int64                      `json:"records"`
	RetentionMsOriginal *int64                      `json:"retention_ms_original"`
	RetentionMsFinal    *int64                      `json:"retention_ms_final"`
	RetentionExtended   bool                        `json:"retention_extended"`
	Gaps                []ManagedDatabaseRestoreGap `json:"gaps"`
}

// ManagedDatabaseRestoreGap is a range of offsets of a partition the backup did not have.
type ManagedDatabaseRestoreGap struct {
	Partition  int   `json:"partition"`
	FromOffset int64 `json:"from_offset"`
	ToOffset   int64 `json:"to_offset"`
}

// ManagedDatabaseBackupConfig is the backup policy set at creation. Backups are always on:
// HourUTC (0-23) is the hour of the daily full backup (chosen for you when nil) and
// RetentionDays how long they are kept (1-30, default 7; 1-25 for ClickHouse and Kafka).
type ManagedDatabaseBackupConfig struct {
	HourUTC       *int `json:"hour_utc,omitempty"`
	RetentionDays int  `json:"retention_days,omitempty"`
}

// CreateManagedDatabaseRequest represents a request to create a Managed Database.
//
// Engine is one of the names ListEngines returns ("mysql", "postgresql", "valkey",
// "clickhouse", "kafka"); Version must be one of the versions the platform offers for the
// plan (see ManagedDatabasePlan.Versions); PlanUUID comes from ListPlans. Replicas is the
// number of servers: 1 by default, or 3 for high availability (check the node counts of the
// engine). Topology defaults per engine. AllowedCIDRs limits the networks that can connect
// (IPv4 or IPv6 CIDR; private, loopback, link-local and carrier-grade NAT ranges are
// refused). AllowedCIDRLists adds the items of up to 10 of your Managed Lists of kind ip
// (uuids). The effective set, typed networks plus list items, has at most 256 entries and is
// never empty when either is given; leave both nil to leave the database open to any address.
type CreateManagedDatabaseRequest struct {
	ProjectID int                          `json:"project_id"`
	Name      string                       `json:"name"`
	Engine    string                       `json:"engine"`
	Version   string                       `json:"version"`
	PlanUUID  string                       `json:"plan_uuid"`
	Replicas  int                          `json:"replicas,omitempty"`
	Topology  string                       `json:"topology,omitempty"`
	Backup    *ManagedDatabaseBackupConfig `json:"backup,omitempty"`

	AllowedCIDRs     []string `json:"allowed_cidrs,omitempty"`
	AllowedCIDRLists []string `json:"allowed_cidr_lists,omitempty"`
}

// ManagedDatabaseCreated is the response of a creation. Provisioning continues in the
// background; poll Get until Status is "active".
type ManagedDatabaseCreated struct {
	Detail  string `json:"detail"`
	UUID    string `json:"uuid"`
	Name    string `json:"name"`
	Engine  string `json:"engine"`
	Version string `json:"version"`
	Status  string `json:"status"`
}

// ManagedDatabaseBackupUpdate changes the backup policy; nil fields are left unchanged.
// Backups cannot be turned off.
type ManagedDatabaseBackupUpdate struct {
	HourUTC       *int `json:"hour_utc,omitempty"`
	RetentionDays *int `json:"retention_days,omitempty"`
}

// UpdateManagedDatabaseRequest represents a request to update the name, label, backup
// policy or allowed networks of a Managed Database. At least one field is required.
//
// AllowedCIDRs replaces the networks typed on the database and AllowedCIDRLists the lists it
// uses; a part left unset keeps its value. ClearAllowedCIDRs clears only the typed networks and
// ClearAllowedCIDRLists only the lists (the effective set must not end up empty while one part
// is left). OpenToAnyAddress clears both, which opens the database to any address again; it
// cannot be combined with the other four.
type UpdateManagedDatabaseRequest struct {
	Name             *string                      `json:"name,omitempty"`
	Label            *string                      `json:"label,omitempty"`
	Backup           *ManagedDatabaseBackupUpdate `json:"backup,omitempty"`
	AllowedCIDRs     []string                     `json:"-"`
	OpenToAnyAddress bool                         `json:"-"`

	AllowedCIDRLists      []string `json:"-"`
	ClearAllowedCIDRs     bool     `json:"-"`
	ClearAllowedCIDRLists bool     `json:"-"`
}

// MarshalJSON writes allowed_cidrs and allowed_cidr_lists only when they are set, and an
// explicit null to clear one of them; OpenToAnyAddress writes null for both.
func (r UpdateManagedDatabaseRequest) MarshalJSON() ([]byte, error) {
	body := map[string]interface{}{}
	if r.Name != nil {
		body["name"] = r.Name
	}
	if r.Label != nil {
		body["label"] = r.Label
	}
	if r.Backup != nil {
		body["backup"] = r.Backup
	}
	if r.OpenToAnyAddress {
		if len(r.AllowedCIDRs) > 0 || len(r.AllowedCIDRLists) > 0 || r.ClearAllowedCIDRs || r.ClearAllowedCIDRLists {
			return nil, errors.New("cubepath: OpenToAnyAddress cannot be combined with AllowedCIDRs, AllowedCIDRLists or their Clear fields")
		}
		body["allowed_cidrs"] = nil
		body["allowed_cidr_lists"] = nil
		return json.Marshal(body)
	}
	if len(r.AllowedCIDRs) > 0 {
		body["allowed_cidrs"] = r.AllowedCIDRs
	} else if r.ClearAllowedCIDRs {
		body["allowed_cidrs"] = nil
	}
	if len(r.AllowedCIDRLists) > 0 {
		body["allowed_cidr_lists"] = r.AllowedCIDRLists
	} else if r.ClearAllowedCIDRLists {
		body["allowed_cidr_lists"] = nil
	}
	return json.Marshal(body)
}

// ScaleManagedDatabaseRequest scales a database horizontally (Replicas) or vertically
// (PlanUUID, a plan of the same engine and location). Set exactly one of them.
//
// ConfirmDataRedundancyLoss must be true to go from 3 servers to 1 in Apache Kafka, because
// every topic then keeps a single copy of its data.
type ScaleManagedDatabaseRequest struct {
	Replicas                  *int    `json:"replicas,omitempty"`
	PlanUUID                  *string `json:"plan_uuid,omitempty"`
	ConfirmDataRedundancyLoss bool    `json:"confirm_data_redundancy_loss,omitempty"`
}

// ManagedDatabaseScaleResponse is the response of a scale request: Replicas is set for
// horizontal scaling and Plan (the plan name) for vertical scaling.
type ManagedDatabaseScaleResponse struct {
	Detail   string  `json:"detail"`
	UUID     string  `json:"uuid"`
	Replicas *int    `json:"replicas"`
	Plan     *string `json:"plan"`
}

// ManagedDatabaseEndpoint is one address a client connects to. Role is "primary", "read",
// "bootstrap" (Kafka: the address that finds the brokers), "broker" (Kafka: one server) or
// "schema_registry" (Kafka: the Schema Registry, same user and password as Kafka).
// Protocol is "mysql", "postgresql", "redis", "clickhouse-native", "https" or "kafka".
type ManagedDatabaseEndpoint struct {
	Name     string `json:"name"`
	Role     string `json:"role"`
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	TLS      bool   `json:"tls"`
}

// ManagedDatabaseCredentials are the connection credentials of the admin user. Host, Port
// and URI are the main endpoint (the Kafka URI is the bootstrap host:port); Endpoints lists
// every address and ConnectionOptions the client settings that are not a host or a port
// (Kafka: security_protocol and sasl_mechanism).
type ManagedDatabaseCredentials struct {
	Host              string                    `json:"host"`
	ReadHost          *string                   `json:"read_host"`
	Port              int                       `json:"port"`
	Username          string                    `json:"username"`
	Password          string                    `json:"password"`
	URI               string                    `json:"uri"`
	Endpoints         []ManagedDatabaseEndpoint `json:"endpoints"`
	ConnectionOptions map[string]string         `json:"connection_options"`
}

// SchemaRegistryURL returns the https URL of the Schema Registry (Kafka), built from the
// endpoint with role "schema_registry". It is empty when the engine has none. The user
// and password are the ones of the credentials (HTTP Basic).
func (c *ManagedDatabaseCredentials) SchemaRegistryURL() string {
	for _, e := range c.Endpoints {
		if e.Role == "schema_registry" {
			return fmt.Sprintf("https://%s:%d", e.Host, e.Port)
		}
	}
	return ""
}

// ManagedDatabaseConfigParam describes one tunable parameter. Min and Max are set for
// numeric parameters and Enum for parameters with a fixed set of values.
type ManagedDatabaseConfigParam struct {
	Type            string          `json:"type"`
	Default         json.RawMessage `json:"default"`
	Value           json.RawMessage `json:"value"`
	ValueSource     string          `json:"value_source"`
	RequiresRestart bool            `json:"requires_restart"`
	Description     string          `json:"description"`
	Min             json.RawMessage `json:"min,omitempty"`
	Max             json.RawMessage `json:"max,omitempty"`
	Enum            json.RawMessage `json:"enum,omitempty"`
}

// ManagedDatabaseConfig is the tunable configuration of a database, keyed by parameter name.
type ManagedDatabaseConfig struct {
	Engine string                                `json:"engine"`
	Params map[string]ManagedDatabaseConfigParam `json:"params"`
	Note   string                                `json:"note"`
}

// ManagedDatabaseConfigUpdateResponse is the response of a configuration change.
type ManagedDatabaseConfigUpdateResponse struct {
	Detail          string   `json:"detail"`
	UUID            string   `json:"uuid"`
	RequiresRestart []string `json:"requires_restart"`
}

// ManagedDatabaseMetricsOptions selects the metrics and the time range. Metrics are names of the series of the
// engine ("connections", "cpu", "memory", "replication_lag_seconds"...; default: the list of the engine, an
// unknown name is a 400). TimeRange is one of "1h", "3h", "6h", "12h", "24h", "3d", "7d" or "30d" (default
// "1h"); the metrics are read over GraphQL (ManagedDatabase.metrics).
type ManagedDatabaseMetricsOptions struct {
	Metrics   []string
	TimeRange string
}

// ManagedDatabaseMetrics are time series keyed by metric name; each point is
// [unix_timestamp, value]. A series is empty when no data is available.
type ManagedDatabaseMetrics struct {
	Start   int64                   `json:"start"`
	End     int64                   `json:"end"`
	Step    int                     `json:"step"`
	Metrics map[string][][2]float64 `json:"metrics"`
}

// ManagedDatabaseLogicalDatabase represents a logical database inside a Managed Database.
type ManagedDatabaseLogicalDatabase struct {
	UUID      string  `json:"uuid"`
	Name      string  `json:"name"`
	Status    string  `json:"status"`
	CreatedAt *string `json:"created_at"`
}

// ManagedDatabaseLogicalDatabaseCreated is the response of a logical database creation.
type ManagedDatabaseLogicalDatabaseCreated struct {
	Detail string `json:"detail"`
	UUID   string `json:"uuid"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

// ManagedDatabaseUser represents a database user. The password is never listed.
type ManagedDatabaseUser struct {
	UUID     string `json:"uuid"`
	Username string `json:"username"`
	Status   string `json:"status"`
	// AccessLevel is "read", "write" or "admin" in ClickHouse; the other engines keep "write".
	AccessLevel string `json:"access_level"`
	// DatabaseScope lists the logical databases the user reaches; nil means every database.
	DatabaseScope []string `json:"database_scope"`
	// PasswordManaged is false for a user created with SQL whose password the platform does
	// not know until a password reset is made.
	PasswordManaged bool    `json:"password_managed"`
	CreatedAt       *string `json:"created_at"`
}

// CreateManagedDatabaseUserRequest represents a request to create a database user. The
// password (12-64 characters) is generated when empty.
//
// AccessLevel ("read", "write" or "admin"; ClickHouse only, default "write") and
// DatabaseScope (the logical databases the user can reach; nil means every database) are
// refused by the engines that have no such thing.
type CreateManagedDatabaseUserRequest struct {
	Username      string   `json:"username"`
	Password      string   `json:"password,omitempty"`
	AccessLevel   string   `json:"access_level,omitempty"`
	DatabaseScope []string `json:"database_scope,omitempty"`
}

// UpdateManagedDatabaseUserRequest changes the access of a user. Set at least one field.
// AccessLevel is "read", "write" or "admin" (ClickHouse only). DatabaseScope replaces the
// logical databases the user can reach; to give the user every database again set
// AllDatabases instead.
type UpdateManagedDatabaseUserRequest struct {
	AccessLevel   string
	DatabaseScope []string
	AllDatabases  bool
}

// MarshalJSON writes only the fields that are set; AllDatabases is an explicit null
// database_scope.
func (r UpdateManagedDatabaseUserRequest) MarshalJSON() ([]byte, error) {
	body := map[string]interface{}{}
	if r.AccessLevel != "" {
		body["access_level"] = r.AccessLevel
	}
	if len(r.DatabaseScope) > 0 {
		body["database_scope"] = r.DatabaseScope
	} else if r.AllDatabases {
		body["database_scope"] = nil
	}
	return json.Marshal(body)
}

// ManagedDatabaseUserUpdated is the response of a user change, applied in the background:
// follow Status.
type ManagedDatabaseUserUpdated struct {
	Detail   string `json:"detail"`
	UUID     string `json:"uuid"`
	Username string `json:"username"`
	Status   string `json:"status"`
}

// ManagedDatabaseUserCreated is the response of a user creation, with its password.
type ManagedDatabaseUserCreated struct {
	Detail   string `json:"detail"`
	UUID     string `json:"uuid"`
	Username string `json:"username"`
	Password string `json:"password"`
	Status   string `json:"status"`
	// Notice is set in Kafka: a new user has access to nothing until it gets ACL rules.
	Notice *string `json:"notice"`
}

// ManagedDatabaseEngineEndpoint is an address kind of an engine. A "<ordinal>" in Name
// stands for the number of a server (Kafka brokers).
type ManagedDatabaseEngineEndpoint struct {
	Name     string `json:"name"`
	Role     string `json:"role"`
	Protocol string `json:"protocol"`
	Port     int    `json:"port"`
	TLS      bool   `json:"tls"`
}

// ManagedDatabaseEngineFeatures says what an engine supports. UserLevels lists the access
// levels of a user (nil: the engine has none).
type ManagedDatabaseEngineFeatures struct {
	Databases            bool     `json:"databases"`
	Topics               bool     `json:"topics"`
	ACLs                 bool     `json:"acls"`
	UserLevels           []string `json:"user_levels"`
	Backups              bool     `json:"backups"`
	PointInTime          bool     `json:"point_in_time"`
	PointInTimePrecision *string  `json:"point_in_time_precision"`
	RestoreTopics        bool     `json:"restore_topics"`
	ReadHost             bool     `json:"read_host"`
	Failovers            bool     `json:"failovers"`
	Switchover           bool     `json:"switchover"`
	AllowedCIDRs         bool     `json:"allowed_cidrs"`
	SchemaRegistry       bool     `json:"schema_registry"`
}

// ManagedDatabaseEngineBackupRetention is the range of days backups are kept for an engine.
type ManagedDatabaseEngineBackupRetention struct {
	Min     int `json:"min"`
	Max     int `json:"max"`
	Default int `json:"default"`
}

// ManagedDatabaseEngineConfigParam describes a tunable parameter of an engine. Max is null
// when it depends on the plan (MaxFromPlan: "vcpu", "ram_0.6" or "disk_0.8"); AlsoAllow
// lists the values accepted besides the range.
type ManagedDatabaseEngineConfigParam struct {
	Type            string          `json:"type"`
	Default         json.RawMessage `json:"default"`
	Min             json.RawMessage `json:"min"`
	Max             json.RawMessage `json:"max"`
	Enum            json.RawMessage `json:"enum"`
	Decimals        *int            `json:"decimals"`
	MaxLength       *int            `json:"max_length"`
	MaxFromPlan     *string         `json:"max_from_plan"`
	AlsoAllow       []int           `json:"also_allow"`
	RequiresRestart bool            `json:"requires_restart"`
	Description     string          `json:"description"`
}

// ManagedDatabaseEngine is one database engine: its versions, topology, node counts,
// endpoints, features, tunable parameters and the kinds of objects the API manages for it
// (ObjectTypes: "database", "user", "topic", "acl"). Model is "withprimary" or "leaderless".
type ManagedDatabaseEngine struct {
	Engine            string                                      `json:"engine"`
	Label             string                                      `json:"label"`
	Versions          []string                                    `json:"versions"`
	DefaultVersion    *string                                     `json:"default_version"`
	Topology          string                                      `json:"topology"`
	Model             string                                      `json:"model"`
	NodeCounts        []int                                       `json:"node_counts"`
	DefaultPort       int                                         `json:"default_port"`
	Endpoints         []ManagedDatabaseEngineEndpoint             `json:"endpoints"`
	ConnectionOptions map[string]string                           `json:"connection_options"`
	Features          ManagedDatabaseEngineFeatures               `json:"features"`
	BackupRetention   ManagedDatabaseEngineBackupRetention        `json:"backup_retention"`
	Config            map[string]ManagedDatabaseEngineConfigParam `json:"config"`
	ObjectTypes       []string                                    `json:"object_types"`
	AlertMetrics      []string                                    `json:"alert_metrics"`
}

// ManagedDatabaseBackupResponse confirms that an on-demand backup was started.
type ManagedDatabaseBackupResponse struct {
	Detail string `json:"detail"`
	UUID   string `json:"uuid"`
}

// RestoreManagedDatabaseRequest creates a new database from the backups of an existing one.
//
// Name is the name of the new database. RestoreToTime (ISO 8601, UTC without offset) is the
// moment to restore to: PostgreSQL and MySQL restore to the exact second, Valkey to the last
// backup at or before it, Apache Kafka to the copy cycle closest to it (about 5 minutes);
// ClickHouse does not restore to a moment and always uses the latest backup. Leave it empty
// for the most recent data. RestoreTopics (Kafka only, at most 100, no repeats) names the
// topics to bring; leave it nil for every topic. ProjectID and PlanUUID default to the
// original's (the plan needs the same engine and location, with at least the original's
// disk).
type RestoreManagedDatabaseRequest struct {
	Name          string   `json:"name"`
	RestoreToTime string   `json:"restore_to_time,omitempty"`
	RestoreTopics []string `json:"restore_topics,omitempty"`
	ProjectID     *int     `json:"project_id,omitempty"`
	PlanUUID      string   `json:"plan_uuid,omitempty"`
}

// ManagedDatabaseTopic is an Apache Kafka topic. Source is "managed" (created through the
// API) or "external" (created with your own Kafka client and adopted). Status is "pending",
// "active", "error" or "deleting". ReplicationFactor is the number of servers.
type ManagedDatabaseTopic struct {
	UUID              string  `json:"uuid"`
	Name              string  `json:"name"`
	Partitions        int     `json:"partitions"`
	ReplicationFactor int     `json:"replication_factor"`
	RetentionMs       *int64  `json:"retention_ms"`
	RetentionBytes    *int64  `json:"retention_bytes"`
	CleanupPolicy     string  `json:"cleanup_policy"`
	MaxMessageBytes   *int    `json:"max_message_bytes"`
	Source            string  `json:"source"`
	Status            string  `json:"status"`
	CreatedAt         *string `json:"created_at"`
	UpdatedAt         *string `json:"updated_at"`
}

// CreateManagedDatabaseTopicRequest creates a topic. Name is 1 to 249 letters, digits, ".",
// "_" or "-". Partitions goes from 1 to the cap of the plan. RetentionMs is from 3600000
// (1 hour) to 31536000000 (365 days); RetentionBytes is per partition and replica, at least
// 1048576; CleanupPolicy is "delete" (default), "compact" or "compact,delete";
// MaxMessageBytes is from 1024 to 16777216. A nil optional field leaves the default.
type CreateManagedDatabaseTopicRequest struct {
	Name            string `json:"name"`
	Partitions      int    `json:"partitions"`
	RetentionMs     *int64 `json:"retention_ms,omitempty"`
	RetentionBytes  *int64 `json:"retention_bytes,omitempty"`
	CleanupPolicy   string `json:"cleanup_policy,omitempty"`
	MaxMessageBytes *int   `json:"max_message_bytes,omitempty"`
}

// UpdateManagedDatabaseTopicRequest changes a topic; set at least one field. Partitions can
// only grow. A field left nil is not sent; to put the default of the cluster back on a
// setting, name it in ResetToDefault ("retention_ms", "retention_bytes" or
// "max_message_bytes"), which sends an explicit null.
type UpdateManagedDatabaseTopicRequest struct {
	Partitions      *int
	RetentionMs     *int64
	RetentionBytes  *int64
	CleanupPolicy   *string
	MaxMessageBytes *int
	ResetToDefault  []string
}

// MarshalJSON writes only the fields that are set, and an explicit null for each name in
// ResetToDefault.
func (r UpdateManagedDatabaseTopicRequest) MarshalJSON() ([]byte, error) {
	body := map[string]interface{}{}
	if r.Partitions != nil {
		body["partitions"] = *r.Partitions
	}
	if r.RetentionMs != nil {
		body["retention_ms"] = *r.RetentionMs
	}
	if r.RetentionBytes != nil {
		body["retention_bytes"] = *r.RetentionBytes
	}
	if r.CleanupPolicy != nil {
		body["cleanup_policy"] = *r.CleanupPolicy
	}
	if r.MaxMessageBytes != nil {
		body["max_message_bytes"] = *r.MaxMessageBytes
	}
	for _, name := range r.ResetToDefault {
		switch name {
		case "retention_ms", "retention_bytes", "max_message_bytes":
			if _, set := body[name]; !set {
				body[name] = nil
			}
		default:
			return nil, fmt.Errorf("UpdateManagedDatabaseTopicRequest.ResetToDefault: %q cannot be reset", name)
		}
	}
	return json.Marshal(body)
}

// ManagedDatabaseTopicChange is the response of a topic creation, change or deletion,
// applied in the background: follow Status.
type ManagedDatabaseTopicChange struct {
	Detail string `json:"detail"`
	UUID   string `json:"uuid"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

// ManagedDatabaseACL is an Apache Kafka access rule. Role is "producer", "consumer",
// "producer_consumer" or "admin"; "admin" is read and write plus the configuration of the
// topics it matches and the deletion of their consumer groups, it does not create, change or
// delete topics (CreateTopic, UpdateTopic and DeleteTopic do). With a "prefixed" pattern every
// role but "consumer" can also create topics under the prefix with its own Kafka client. The
// pattern types are "literal" or "prefixed". A nil group
// pattern means the same type and pattern as the topic's. Status is "pending", "active",
// "error" or "deleting".
type ManagedDatabaseACL struct {
	UUID             string  `json:"uuid"`
	UserUUID         string  `json:"user_uuid"`
	Role             string  `json:"role"`
	TopicPatternType string  `json:"topic_pattern_type"`
	TopicPattern     string  `json:"topic_pattern"`
	GroupPatternType *string `json:"group_pattern_type"`
	GroupPattern     *string `json:"group_pattern"`
	Status           string  `json:"status"`
	CreatedAt        *string `json:"created_at"`
	UpdatedAt        *string `json:"updated_at"`
}

// CreateManagedDatabaseACLRequest creates an access rule of a user on topics and, for the
// roles that read, on consumer groups. TopicPattern is a topic name ("literal") or its
// start ("prefixed"), 1 to 249 letters, digits, ".", "_" and "-"; a single "*" with
// "literal" means every topic. GroupPatternType and GroupPattern only apply to "consumer",
// "producer_consumer" and "admin"; leave both empty to use the topic pattern.
type CreateManagedDatabaseACLRequest struct {
	UserUUID         string `json:"user_uuid"`
	Role             string `json:"role"`
	TopicPatternType string `json:"topic_pattern_type"`
	TopicPattern     string `json:"topic_pattern"`
	GroupPatternType string `json:"group_pattern_type,omitempty"`
	GroupPattern     string `json:"group_pattern,omitempty"`
}

// ManagedDatabaseACLCreated is the response of an ACL rule creation, applied in the
// background: follow Status.
type ManagedDatabaseACLCreated struct {
	Detail string `json:"detail"`
	UUID   string `json:"uuid"`
	Status string `json:"status"`
}

type managedDatabaseService struct {
	client *Client
}

func mdbPath(uuid string, rest ...string) string {
	p := "/managed-databases/" + url.PathEscape(uuid)
	for _, r := range rest {
		p += "/" + r
	}
	return p
}

func (s *managedDatabaseService) ListPlans(ctx context.Context, engine string) ([]ManagedDatabaseLocationPlans, error) {
	path := "/managed-database-plans/"
	if engine != "" {
		path += "?engine=" + url.QueryEscape(engine)
	}
	var plans []ManagedDatabaseLocationPlans
	if err := s.client.get(ctx, path, &plans); err != nil {
		return nil, err
	}
	return plans, nil
}

func (s *managedDatabaseService) List(ctx context.Context) ([]ManagedDatabaseSummary, error) {
	var dbs []ManagedDatabaseSummary
	if err := s.client.get(ctx, "/managed-databases/", &dbs); err != nil {
		return nil, err
	}
	return dbs, nil
}

func (s *managedDatabaseService) Get(ctx context.Context, uuid string) (*ManagedDatabase, error) {
	var db ManagedDatabase
	if err := s.client.get(ctx, mdbPath(uuid), &db); err != nil {
		return nil, err
	}
	return &db, nil
}

func (s *managedDatabaseService) Create(ctx context.Context, req *CreateManagedDatabaseRequest) (*ManagedDatabaseCreated, error) {
	var created ManagedDatabaseCreated
	if err := s.client.post(ctx, "/managed-databases/", req, &created); err != nil {
		return nil, err
	}
	return &created, nil
}

func (s *managedDatabaseService) Update(ctx context.Context, uuid string, req *UpdateManagedDatabaseRequest) error {
	return s.client.patch(ctx, mdbPath(uuid), req, nil)
}

func (s *managedDatabaseService) Delete(ctx context.Context, uuid string) error {
	return s.client.del(ctx, mdbPath(uuid))
}

func (s *managedDatabaseService) SetProtection(ctx context.Context, uuid string, enabled bool) error {
	body := map[string]interface{}{
		"enabled": enabled,
	}
	return s.client.post(ctx, mdbPath(uuid, "protection"), body, nil)
}

func (s *managedDatabaseService) Scale(ctx context.Context, uuid string, req *ScaleManagedDatabaseRequest) (*ManagedDatabaseScaleResponse, error) {
	var result ManagedDatabaseScaleResponse
	if err := s.client.post(ctx, mdbPath(uuid, "scale"), req, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *managedDatabaseService) GetCredentials(ctx context.Context, uuid string) (*ManagedDatabaseCredentials, error) {
	var creds ManagedDatabaseCredentials
	if err := s.client.get(ctx, mdbPath(uuid, "credentials"), &creds); err != nil {
		return nil, err
	}
	return &creds, nil
}

func (s *managedDatabaseService) RotateCredentials(ctx context.Context, uuid string) error {
	return s.client.post(ctx, mdbPath(uuid, "credentials", "rotate"), nil, nil)
}

func (s *managedDatabaseService) GetConfig(ctx context.Context, uuid string) (*ManagedDatabaseConfig, error) {
	var cfg ManagedDatabaseConfig
	if err := s.client.get(ctx, mdbPath(uuid, "config"), &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (s *managedDatabaseService) UpdateConfig(ctx context.Context, uuid string, params map[string]interface{}) (*ManagedDatabaseConfigUpdateResponse, error) {
	body := map[string]interface{}{
		"params": params,
	}
	var result ManagedDatabaseConfigUpdateResponse
	if err := s.client.patch(ctx, mdbPath(uuid, "config"), body, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *managedDatabaseService) ListDatabases(ctx context.Context, uuid string) ([]ManagedDatabaseLogicalDatabase, error) {
	var dbs []ManagedDatabaseLogicalDatabase
	if err := s.client.get(ctx, mdbPath(uuid, "databases"), &dbs); err != nil {
		return nil, err
	}
	return dbs, nil
}

func (s *managedDatabaseService) CreateDatabase(ctx context.Context, uuid, name string) (*ManagedDatabaseLogicalDatabaseCreated, error) {
	body := map[string]interface{}{
		"name": name,
	}
	var created ManagedDatabaseLogicalDatabaseCreated
	if err := s.client.post(ctx, mdbPath(uuid, "databases"), body, &created); err != nil {
		return nil, err
	}
	return &created, nil
}

func (s *managedDatabaseService) DeleteDatabase(ctx context.Context, uuid, databaseUUID string) error {
	return s.client.del(ctx, mdbPath(uuid, "databases", url.PathEscape(databaseUUID)))
}

func (s *managedDatabaseService) ListUsers(ctx context.Context, uuid string) ([]ManagedDatabaseUser, error) {
	var users []ManagedDatabaseUser
	if err := s.client.get(ctx, mdbPath(uuid, "users"), &users); err != nil {
		return nil, err
	}
	return users, nil
}

func (s *managedDatabaseService) CreateUser(ctx context.Context, uuid string, req *CreateManagedDatabaseUserRequest) (*ManagedDatabaseUserCreated, error) {
	if req == nil || req.Username == "" {
		return nil, fmt.Errorf("CreateManagedDatabaseUserRequest.Username is required")
	}
	var created ManagedDatabaseUserCreated
	if err := s.client.post(ctx, mdbPath(uuid, "users"), req, &created); err != nil {
		return nil, err
	}
	return &created, nil
}

func (s *managedDatabaseService) DeleteUser(ctx context.Context, uuid, userUUID string) error {
	return s.client.del(ctx, mdbPath(uuid, "users", url.PathEscape(userUUID)))
}

func (s *managedDatabaseService) ListEngines(ctx context.Context) ([]ManagedDatabaseEngine, error) {
	var engines []ManagedDatabaseEngine
	if err := s.client.get(ctx, "/managed-databases/engines", &engines); err != nil {
		return nil, err
	}
	return engines, nil
}

func (s *managedDatabaseService) Backup(ctx context.Context, uuid string) (*ManagedDatabaseBackupResponse, error) {
	var result ManagedDatabaseBackupResponse
	if err := s.client.post(ctx, mdbPath(uuid, "backups"), nil, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *managedDatabaseService) Restore(ctx context.Context, uuid string, req *RestoreManagedDatabaseRequest) (*ManagedDatabaseCreated, error) {
	if req == nil || req.Name == "" {
		return nil, fmt.Errorf("RestoreManagedDatabaseRequest.Name is required")
	}
	var created ManagedDatabaseCreated
	if err := s.client.post(ctx, mdbPath(uuid, "restore"), req, &created); err != nil {
		return nil, err
	}
	return &created, nil
}

func (s *managedDatabaseService) UpdateUser(ctx context.Context, uuid, userUUID string, req *UpdateManagedDatabaseUserRequest) (*ManagedDatabaseUserUpdated, error) {
	if req == nil || (req.AccessLevel == "" && len(req.DatabaseScope) == 0 && !req.AllDatabases) {
		return nil, fmt.Errorf("UpdateManagedDatabaseUserRequest needs AccessLevel, DatabaseScope or AllDatabases")
	}
	var result ManagedDatabaseUserUpdated
	if err := s.client.patch(ctx, mdbPath(uuid, "users", url.PathEscape(userUUID)), req, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *managedDatabaseService) ListTopics(ctx context.Context, uuid string) ([]ManagedDatabaseTopic, error) {
	var topics []ManagedDatabaseTopic
	if err := s.client.get(ctx, mdbPath(uuid, "topics"), &topics); err != nil {
		return nil, err
	}
	return topics, nil
}

// CreateTopic creates a topic. A database holds at most 6000 topics (the API answers 400
// managed_database.topic_count_limit beyond that) and the plan limits the total partitions.
func (s *managedDatabaseService) CreateTopic(ctx context.Context, uuid string, req *CreateManagedDatabaseTopicRequest) (*ManagedDatabaseTopicChange, error) {
	if req == nil || req.Name == "" {
		return nil, fmt.Errorf("CreateManagedDatabaseTopicRequest.Name is required")
	}
	var created ManagedDatabaseTopicChange
	if err := s.client.post(ctx, mdbPath(uuid, "topics"), req, &created); err != nil {
		return nil, err
	}
	return &created, nil
}

func (s *managedDatabaseService) UpdateTopic(ctx context.Context, uuid, topicUUID string, req *UpdateManagedDatabaseTopicRequest) (*ManagedDatabaseTopicChange, error) {
	if req == nil {
		return nil, fmt.Errorf("UpdateManagedDatabaseTopicRequest is required")
	}
	var result ManagedDatabaseTopicChange
	if err := s.client.patch(ctx, mdbPath(uuid, "topics", url.PathEscape(topicUUID)), req, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *managedDatabaseService) DeleteTopic(ctx context.Context, uuid, topicUUID string) (*ManagedDatabaseTopicChange, error) {
	var result ManagedDatabaseTopicChange
	if err := s.client.delWithResult(ctx, mdbPath(uuid, "topics", url.PathEscape(topicUUID)), &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *managedDatabaseService) ListACLs(ctx context.Context, uuid string) ([]ManagedDatabaseACL, error) {
	var acls []ManagedDatabaseACL
	if err := s.client.get(ctx, mdbPath(uuid, "acls"), &acls); err != nil {
		return nil, err
	}
	return acls, nil
}

func (s *managedDatabaseService) CreateACL(ctx context.Context, uuid string, req *CreateManagedDatabaseACLRequest) (*ManagedDatabaseACLCreated, error) {
	if req == nil || req.UserUUID == "" {
		return nil, fmt.Errorf("CreateManagedDatabaseACLRequest.UserUUID is required")
	}
	var created ManagedDatabaseACLCreated
	if err := s.client.post(ctx, mdbPath(uuid, "acls"), req, &created); err != nil {
		return nil, err
	}
	return &created, nil
}

func (s *managedDatabaseService) DeleteACL(ctx context.Context, uuid, aclUUID string) error {
	return s.client.del(ctx, mdbPath(uuid, "acls", url.PathEscape(aclUUID)))
}
