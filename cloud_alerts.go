package cubepath

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
)

// CloudAlertService handles communication with the Cloud Alerts related methods of the CubePath
// API: alerts that watch a signal of a resource (a VPS, a baremetal server, a Kubernetes
// cluster, a load balancer...) and run actions (notify a channel, create or destroy a VPS) when
// a threshold is crossed or the resource gets into a bad state, and the notification channels
// they use. What can be watched is served by the API: see AlertCatalog.
type CloudAlertService interface {
	// AlertCatalog returns what can be watched: for each kind of resource, its signals with
	// their unit, threshold range, operators and the values a form should start with. It is the
	// same for every account.
	AlertCatalog(ctx context.Context) (*AlertCatalog, error)

	// Alerts
	List(ctx context.Context, opts *CloudAlertListOptions) ([]CloudAlertSummary, error)
	Get(ctx context.Context, alertID string) (*CloudAlert, error)
	Create(ctx context.Context, req *CreateCloudAlertRequest) (*CloudAlert, error)
	// Update changes an alert; nil fields are left unchanged and a non-nil Actions replaces
	// every action. Set Status to "enabled" or "disabled" to switch the alert on or off.
	Update(ctx context.Context, alertID string, req *UpdateCloudAlertRequest) (*CloudAlert, error)
	Delete(ctx context.Context, alertID string) error
	// History returns the fired and resolved events of an alert, newest first. Limit is
	// 1-200 (default 50 when 0).
	History(ctx context.Context, alertID string, limit int) ([]CloudAlertEvent, error)

	// Notification channels
	ListNotificationChannels(ctx context.Context) ([]NotificationChannel, error)
	GetNotificationChannel(ctx context.Context, channelID string) (*NotificationChannel, error)
	CreateNotificationChannel(ctx context.Context, req *CreateNotificationChannelRequest) (*NotificationChannel, error)
	UpdateNotificationChannel(ctx context.Context, channelID string, req *UpdateNotificationChannelRequest) (*NotificationChannel, error)
	DeleteNotificationChannel(ctx context.Context, channelID string) error
	// ListNotificationChannelTypes returns the channel types and the settings each one takes.
	ListNotificationChannelTypes(ctx context.Context) (*NotificationChannelTypes, error)
	// RotateNotificationChannelSecret creates a new signing secret for a signed webhook channel.
	RotateNotificationChannelSecret(ctx context.Context, channelID string) (*NotificationChannelSecretRotation, error)
}

// Cloud Alert target types. The API is the source of truth for what can be watched (see
// AlertCatalog): these constants are a convenience, any other value is sent as is and the API
// answers whether it is valid.
const (
	CloudAlertTargetVPS                 = "vps"
	CloudAlertTargetBaremetal           = "baremetal"
	CloudAlertTargetAvailabilityGroup   = "availability_group"
	CloudAlertTargetObjectStorageBucket = "object_storage_bucket"
	CloudAlertTargetOrganization        = "organization"
	CloudAlertTargetManagedDatabase     = "managed_database"
	CloudAlertTargetKubernetesCluster   = "kubernetes_cluster"
	CloudAlertTargetLoadBalancer        = "load_balancer"
	CloudAlertTargetNATGateway          = "nat_gateway"
	CloudAlertTargetCDNZone             = "cdn_zone"
)

// Cloud Alert metrics of the first targets. Signals of the other targets (and new ones) are
// listed by AlertCatalog and are plain strings.
const (
	CloudAlertMetricCPU        = "cpu"
	CloudAlertMetricRAM        = "ram"
	CloudAlertMetricDisk       = "disk"
	CloudAlertMetricNetworkIn  = "network_in"
	CloudAlertMetricNetworkOut = "network_out"
)

// Cloud Alert operators.
const (
	CloudAlertOperatorGreaterThan      = "gt"
	CloudAlertOperatorLessThan         = "lt"
	CloudAlertOperatorGreaterThanEqual = "gte"
	CloudAlertOperatorLessThanEqual    = "lte"
	CloudAlertOperatorEqual            = "eq"
)

// Cloud Alert rule kinds: a threshold the customer chose, or a state of the resource
// (operator "eq" and threshold 1, nothing to choose).
const (
	CloudAlertRuleKindThreshold = "threshold"
	CloudAlertRuleKindState     = "state"
)

// Cloud Alert action types.
const (
	CloudAlertActionNotify     = "notify"
	CloudAlertActionCreateVPS  = "create_vps"
	CloudAlertActionDestroyVPS = "destroy_vps"
)

// Notification channel types.
const (
	NotificationChannelSlack         = "slack"
	NotificationChannelDiscord       = "discord"
	NotificationChannelEmail         = "email"
	NotificationChannelPagerDuty     = "pagerduty"
	NotificationChannelSquadcast     = "squadcast"
	NotificationChannelBetterStack   = "betterstack"
	NotificationChannelSignedWebhook = "signed_webhook"
	NotificationChannelTeams         = "teams"
	NotificationChannelTelegram      = "telegram"
)

// Groups of notification channel types, as ListNotificationChannelTypes reports them.
const (
	NotificationChannelGroupMessaging = "messaging"
	NotificationChannelGroupOnCall    = "oncall"
	NotificationChannelGroupGeneric   = "generic"
)

// CloudAlertListOptions filters List. Status is "enabled", "disabled", "triggered" or
// "resolved".
type CloudAlertListOptions struct {
	ProjectID int
	Status    string
}

// CloudAlertAction is an action run when an alert fires.
type CloudAlertAction struct {
	ID                    string                 `json:"id"`
	ActionType            string                 `json:"action_type"`
	NotificationChannelID *string                `json:"notificator_id"`
	Config                map[string]interface{} `json:"config"`
	Order                 int                    `json:"order"`
	Enabled               bool                   `json:"enabled"`
	CreatedAt             string                 `json:"created_at"`
}

// CloudAlertSummary represents an alert in a list.
type CloudAlertSummary struct {
	ID          string  `json:"id"`
	ProjectID   int     `json:"project_id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	TargetType  string  `json:"target_type"`
	TargetID    string  `json:"target_id"`
	// TargetName is the name of the watched resource, when it has one.
	TargetName *string `json:"target_name"`
	MetricType string  `json:"metric_type"`
	// RuleKind is "threshold" or "state" (see CloudAlertRuleKindState).
	RuleKind     string  `json:"rule_kind"`
	Operator     string  `json:"operator"`
	Threshold    float64 `json:"threshold"`
	Status       string  `json:"status"`
	ActionsCount int     `json:"actions_count"`
	CreatedAt    string  `json:"created_at"`
}

// CloudAlert represents an alert with its actions. DurationSeconds is how long the condition
// must hold before the alert fires and CooldownSeconds the minimum time between two firings.
type CloudAlert struct {
	ID              string  `json:"id"`
	ProjectID       int     `json:"project_id"`
	Name            string  `json:"name"`
	Description     *string `json:"description"`
	TargetType      string  `json:"target_type"`
	TargetID        string  `json:"target_id"`
	TargetName      *string `json:"target_name"`
	MetricType      string  `json:"metric_type"`
	RuleKind        string  `json:"rule_kind"`
	Operator        string  `json:"operator"`
	Threshold       float64 `json:"threshold"`
	DurationSeconds int     `json:"duration_seconds"`
	CooldownSeconds int     `json:"cooldown_seconds"`
	Status          string  `json:"status"`
	// State is what the alert is doing now: "ok", "firing", "no_data" or "disabled".
	State           string             `json:"state"`
	LastTriggeredAt *string            `json:"last_triggered_at"`
	LastResolvedAt  *string            `json:"last_resolved_at"`
	CreatedAt       string             `json:"created_at"`
	UpdatedAt       string             `json:"updated_at"`
	Actions         []CloudAlertAction `json:"actions"`
}

// CloudAlertActionRequest describes an action of an alert. NotificationChannelID is required for
// "notify"; Config is required for "create_vps" (name, template_name, plan_name and
// location_name).
type CloudAlertActionRequest struct {
	ActionType            string                 `json:"action_type"`
	NotificationChannelID string                 `json:"notificator_id,omitempty"`
	Config                map[string]interface{} `json:"config,omitempty"`
	Order                 int                    `json:"order"`
	Enabled               *bool                  `json:"enabled,omitempty"`
}

// CreateCloudAlertRequest represents a request to create an alert. TargetID is the VPS id, the
// baremetal server uuid, the availability group uuid, the cluster, load balancer, NAT gateway
// or CDN zone uuid, and so on: the catalog tells which id each target takes. MetricType is a key
// of the catalog. Operator and Threshold are required for a threshold signal; leave both empty
// (Threshold nil) on a "state" signal, whose condition is fixed. When DurationSeconds and
// CooldownSeconds are 0 they are not sent and the API uses 300 and 600 seconds, whatever the
// signal; the defaults of a signal in the catalog (AlertCatalogDefaults) are not applied by the
// client, so pass them if you want them.
type CreateCloudAlertRequest struct {
	ProjectID       int                       `json:"project_id"`
	Name            string                    `json:"name"`
	Description     string                    `json:"description,omitempty"`
	TargetType      string                    `json:"target_type"`
	TargetID        string                    `json:"target_id"`
	MetricType      string                    `json:"metric_type"`
	Operator        string                    `json:"operator,omitempty"`
	Threshold       *float64                  `json:"threshold,omitempty"`
	DurationSeconds int                       `json:"duration_seconds,omitempty"`
	CooldownSeconds int                       `json:"cooldown_seconds,omitempty"`
	Actions         []CloudAlertActionRequest `json:"actions"`
}

// UpdateCloudAlertRequest represents a request to update an alert.
type UpdateCloudAlertRequest struct {
	Name            *string                    `json:"name,omitempty"`
	Description     *string                    `json:"description,omitempty"`
	TargetType      *string                    `json:"target_type,omitempty"`
	TargetID        *string                    `json:"target_id,omitempty"`
	MetricType      *string                    `json:"metric_type,omitempty"`
	Operator        *string                    `json:"operator,omitempty"`
	Threshold       *float64                   `json:"threshold,omitempty"`
	DurationSeconds *int                       `json:"duration_seconds,omitempty"`
	CooldownSeconds *int                       `json:"cooldown_seconds,omitempty"`
	Status          *string                    `json:"status,omitempty"`
	Actions         *[]CloudAlertActionRequest `json:"actions,omitempty"`
}

// CloudAlertEvent is a fired or resolved event of an alert.
type CloudAlertEvent struct {
	ID          string                 `json:"id"`
	TriggerID   string                 `json:"trigger_id"`
	EventType   string                 `json:"event_type"`
	MetricValue *float64               `json:"metric_value"`
	Details     map[string]interface{} `json:"details"`
	CreatedAt   string                 `json:"created_at"`
}

// NotificationChannel is a destination for alert notifications. The secret settings in Config
// (webhook URLs, routing keys, bot tokens) are masked in every response; send the mask back, or
// leave the setting out, to keep the stored value.
type NotificationChannel struct {
	ID        string                 `json:"id"`
	Name      string                 `json:"name"`
	Type      string                 `json:"type"`
	Config    map[string]interface{} `json:"config"`
	Enabled   bool                   `json:"enabled"`
	CreatedAt string                 `json:"created_at"`
	UpdatedAt string                 `json:"updated_at"`
	// SigningSecret is the signing secret of a new "signed_webhook" channel. It is returned only
	// when the channel is created (and by RotateNotificationChannelSecret): store it then.
	SigningSecret string `json:"signing_secret,omitempty"`
	// Warnings are advice about the settings that were saved, for example a Teams URL whose
	// domain does not belong to Microsoft.
	Warnings []string `json:"warnings,omitempty"`
}

// CreateNotificationChannelRequest represents a request to create a notification channel.
// Config holds one flat map of text settings and the API stores the secret ones encrypted:
// "webhook_url" for Slack, Discord, Squadcast, Better Stack, Teams and signed webhooks,
// "routing_key" (with "region" us or eu) for PagerDuty, "bot_token" and "chat_id" for Telegram,
// and the optional "severity", "lang" and "auth_token". ListNotificationChannelTypes gives the
// exact list for each type. Email needs no settings (the organization's email is used).
// Enabled defaults to true.
type CreateNotificationChannelRequest struct {
	Name    string                 `json:"name"`
	Type    string                 `json:"type"`
	Config  map[string]interface{} `json:"config,omitempty"`
	Enabled *bool                  `json:"enabled,omitempty"`
}

// UpdateNotificationChannelRequest represents a request to update a notification channel; nil
// fields are left unchanged.
type UpdateNotificationChannelRequest struct {
	Name    *string                `json:"name,omitempty"`
	Config  map[string]interface{} `json:"config,omitempty"`
	Enabled *bool                  `json:"enabled,omitempty"`
}

// NotificationChannelTypes is the answer of ListNotificationChannelTypes.
type NotificationChannelTypes struct {
	Version int                       `json:"version"`
	Types   []NotificationChannelType `json:"types"`
}

// NotificationChannelType describes a type of notification channel (see the
// NotificationChannel* constants).
type NotificationChannelType struct {
	ID    string            `json:"id"`
	Label map[string]string `json:"label"`
	// Group is one of the NotificationChannelGroup* constants.
	Group  string                     `json:"group"`
	Fields []NotificationChannelField `json:"fields"`
	// SupportsResolve is true when a recovery closes the incident at the provider.
	SupportsResolve bool `json:"supports_resolve"`
	SupportsEvents  bool `json:"supports_events"`
	// NeedsPlan is true when the type needs a plan with Cloud Alerts.
	NeedsPlan bool                    `json:"needs_plan"`
	Test      NotificationChannelTest `json:"test"`
}

// NotificationChannelTest says how the test of a channel behaves.
type NotificationChannelTest struct {
	// Steps is 2 when the test opens and then closes an incident.
	Steps int `json:"steps"`
	// MayNotifyOncall is true when the test can page the person on call.
	MayNotifyOncall bool `json:"may_notify_oncall"`
}

// NotificationChannelField is one setting of a channel type. Secret settings are stored
// encrypted and come back masked; Generated ones are created by the API.
type NotificationChannelField struct {
	Name      string            `json:"name"`
	Secret    bool              `json:"secret"`
	Required  bool              `json:"required"`
	Kind      string            `json:"kind"`
	Enum      []string          `json:"enum,omitempty"`
	Default   interface{}       `json:"default,omitempty"`
	MinLen    *int              `json:"min_len,omitempty"`
	MaxLen    *int              `json:"max_len,omitempty"`
	Pattern   string            `json:"pattern,omitempty"`
	Help      map[string]string `json:"help,omitempty"`
	Generated bool              `json:"generated,omitempty"`
}

// NotificationChannelSecretRotation is the answer of RotateNotificationChannelSecret. The new
// SigningSecret is shown only here; the previous one stays valid for 24 hours.
type NotificationChannelSecretRotation struct {
	ID            string                 `json:"id"`
	Type          string                 `json:"type"`
	Config        map[string]interface{} `json:"config"`
	SigningSecret string                 `json:"signing_secret"`
}

// AlertCatalog is what can be watched with Cloud Alerts.
type AlertCatalog struct {
	Version int                  `json:"version"`
	Targets []AlertCatalogTarget `json:"targets"`
	// Limits holds the lowest and highest value accepted for duration_seconds,
	// cooldown_seconds and renotify_seconds.
	Limits map[string][]int `json:"limits"`
}

// AlertCatalogTarget is a kind of resource that can be watched: the value of target_type, the
// kind of id target_id takes (for example "vps_id" or "kubernetes_cluster_uuid") and its signals.
type AlertCatalogTarget struct {
	Type    string               `json:"type"`
	IDKind  string               `json:"id_kind"`
	Signals []AlertCatalogSignal `json:"signals"`
}

// AlertCatalogSignal is something that can be watched on a target; Key is the value of
// metric_type. Kind is "threshold" or "state". Range is the lowest and highest threshold
// accepted. Fixed is only set on a "state" signal. Engines is only set on a managed database
// signal that does not apply to every engine.
type AlertCatalogSignal struct {
	Key               string               `json:"key"`
	Kind              string               `json:"kind"`
	Unit              string               `json:"unit"`
	Range             []float64            `json:"range"`
	RangeMinExclusive bool                 `json:"range_min_exclusive"`
	Operators         []string             `json:"operators"`
	Defaults          AlertCatalogDefaults `json:"defaults"`
	Hysteresis        float64              `json:"hysteresis"`
	Monthly           bool                 `json:"monthly"`
	Suggested         bool                 `json:"suggested"`
	SuggestOrder      *int                 `json:"suggest_order"`
	Fixed             *AlertCatalogFixed   `json:"fixed,omitempty"`
	Engines           []string             `json:"engines,omitempty"`
}

// AlertCatalogDefaults are the values a form starts with. Threshold is nil on a signal with no
// sensible starting value: the customer has to choose one.
type AlertCatalogDefaults struct {
	Operator        string   `json:"operator"`
	Threshold       *float64 `json:"threshold"`
	DurationSeconds int      `json:"duration_seconds"`
	CooldownSeconds int      `json:"cooldown_seconds"`
	Severity        string   `json:"severity"`
}

// AlertCatalogFixed is the condition a "state" signal always has.
type AlertCatalogFixed struct {
	Operator  string  `json:"operator"`
	Threshold float64 `json:"threshold"`
}

type cloudAlertService struct {
	client *Client
}

func (s *cloudAlertService) AlertCatalog(ctx context.Context) (*AlertCatalog, error) {
	var catalog AlertCatalog
	if err := s.client.get(ctx, "/triggers/catalog", &catalog); err != nil {
		return nil, err
	}
	return &catalog, nil
}

func (s *cloudAlertService) List(ctx context.Context, opts *CloudAlertListOptions) ([]CloudAlertSummary, error) {
	path := "/triggers/"
	if opts != nil {
		v := url.Values{}
		if opts.ProjectID > 0 {
			v.Set("project_id", strconv.Itoa(opts.ProjectID))
		}
		if opts.Status != "" {
			v.Set("status", opts.Status)
		}
		if len(v) > 0 {
			path += "?" + v.Encode()
		}
	}
	var alerts []CloudAlertSummary
	if err := s.client.get(ctx, path, &alerts); err != nil {
		return nil, err
	}
	return alerts, nil
}

func (s *cloudAlertService) Get(ctx context.Context, alertID string) (*CloudAlert, error) {
	var alert CloudAlert
	if err := s.client.get(ctx, "/triggers/"+url.PathEscape(alertID), &alert); err != nil {
		return nil, err
	}
	return &alert, nil
}

func (s *cloudAlertService) Create(ctx context.Context, req *CreateCloudAlertRequest) (*CloudAlert, error) {
	if req != nil {
		target, err := baremetalEcho(req.TargetType, req.TargetID)
		if err != nil {
			return nil, err
		}
		body := *req
		body.TargetID = target
		req = &body
	}
	var alert CloudAlert
	if err := s.client.post(ctx, "/triggers/", req, &alert); err != nil {
		return nil, err
	}
	return &alert, nil
}

func (s *cloudAlertService) Update(ctx context.Context, alertID string, req *UpdateCloudAlertRequest) (*CloudAlert, error) {
	if req != nil && req.TargetType != nil && req.TargetID != nil {
		target, err := baremetalEcho(*req.TargetType, *req.TargetID)
		if err != nil {
			return nil, err
		}
		body := *req
		body.TargetID = &target
		req = &body
	}
	var alert CloudAlert
	if err := s.client.put(ctx, "/triggers/"+url.PathEscape(alertID), req, &alert); err != nil {
		return nil, err
	}
	return &alert, nil
}

func (s *cloudAlertService) Delete(ctx context.Context, alertID string) error {
	return s.client.del(ctx, "/triggers/"+url.PathEscape(alertID))
}

func (s *cloudAlertService) History(ctx context.Context, alertID string, limit int) ([]CloudAlertEvent, error) {
	path := fmt.Sprintf("/triggers/%s/history", url.PathEscape(alertID))
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	var events []CloudAlertEvent
	if err := s.client.get(ctx, path, &events); err != nil {
		return nil, err
	}
	return events, nil
}

func (s *cloudAlertService) ListNotificationChannels(ctx context.Context) ([]NotificationChannel, error) {
	var channels []NotificationChannel
	if err := s.client.get(ctx, "/triggers/notificators/", &channels); err != nil {
		return nil, err
	}
	return channels, nil
}

func (s *cloudAlertService) GetNotificationChannel(ctx context.Context, channelID string) (*NotificationChannel, error) {
	var channel NotificationChannel
	if err := s.client.get(ctx, "/triggers/notificators/"+url.PathEscape(channelID), &channel); err != nil {
		return nil, err
	}
	return &channel, nil
}

func (s *cloudAlertService) CreateNotificationChannel(ctx context.Context, req *CreateNotificationChannelRequest) (*NotificationChannel, error) {
	var channel NotificationChannel
	if err := s.client.post(ctx, "/triggers/notificators/", req, &channel); err != nil {
		return nil, err
	}
	return &channel, nil
}

func (s *cloudAlertService) UpdateNotificationChannel(ctx context.Context, channelID string, req *UpdateNotificationChannelRequest) (*NotificationChannel, error) {
	var channel NotificationChannel
	if err := s.client.put(ctx, "/triggers/notificators/"+url.PathEscape(channelID), req, &channel); err != nil {
		return nil, err
	}
	return &channel, nil
}

func (s *cloudAlertService) DeleteNotificationChannel(ctx context.Context, channelID string) error {
	return s.client.del(ctx, "/triggers/notificators/"+url.PathEscape(channelID))
}

func (s *cloudAlertService) ListNotificationChannelTypes(ctx context.Context) (*NotificationChannelTypes, error) {
	var types NotificationChannelTypes
	if err := s.client.get(ctx, "/triggers/notificators/types", &types); err != nil {
		return nil, err
	}
	return &types, nil
}

func (s *cloudAlertService) RotateNotificationChannelSecret(ctx context.Context, channelID string) (*NotificationChannelSecretRotation, error) {
	var rotation NotificationChannelSecretRotation
	if err := s.client.post(ctx, "/triggers/notificators/"+url.PathEscape(channelID)+"/rotate-secret", nil, &rotation); err != nil {
		return nil, err
	}
	return &rotation, nil
}

// String hides the signing secret, which the API shows only once, from %v, %+v and logs.
func (c NotificationChannel) String() string {
	type plain NotificationChannel
	if c.SigningSecret != "" {
		c.SigningSecret = "[redacted]"
	}
	return fmt.Sprintf("%+v", plain(c))
}

// GoString hides the signing secret from %#v.
func (c NotificationChannel) GoString() string { return c.String() }

// String hides the signing secret, which the API shows only once, from %v, %+v and logs.
func (r NotificationChannelSecretRotation) String() string {
	type plain NotificationChannelSecretRotation
	if r.SigningSecret != "" {
		r.SigningSecret = "[redacted]"
	}
	return fmt.Sprintf("%+v", plain(r))
}

// GoString hides the signing secret from %#v.
func (r NotificationChannelSecretRotation) GoString() string { return r.String() }
