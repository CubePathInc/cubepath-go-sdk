package cubepath

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
)

// CDNService handles communication with the CDN related methods of the CubePath API.
type CDNService interface {
	// Zones
	ListZones(ctx context.Context) ([]CDNZone, error)
	GetZone(ctx context.Context, zoneUUID string) (*CDNZone, error)
	CreateZone(ctx context.Context, req *CreateCDNZoneRequest) (*CDNZone, error)
	UpdateZone(ctx context.Context, zoneUUID string, req *UpdateCDNZoneRequest) (*CDNZone, error)
	DeleteZone(ctx context.Context, zoneUUID string) error
	GetZonePricing(ctx context.Context, zoneUUID string) (json.RawMessage, error)
	ListPlans(ctx context.Context) ([]CDNPlan, error)

	// Origins
	ListOrigins(ctx context.Context, zoneUUID string) ([]CDNOrigin, error)
	CreateOrigin(ctx context.Context, zoneUUID string, req *CreateCDNOriginRequest) (*CDNOrigin, error)
	UpdateOrigin(ctx context.Context, zoneUUID, originUUID string, req *UpdateCDNOriginRequest) (*CDNOrigin, error)
	DeleteOrigin(ctx context.Context, zoneUUID, originUUID string) error

	// Rules
	ListRules(ctx context.Context, zoneUUID string) ([]CDNRule, error)
	GetRule(ctx context.Context, zoneUUID, ruleUUID string) (*CDNRule, error)
	CreateRule(ctx context.Context, zoneUUID string, req *CreateCDNRuleRequest) (*CDNRule, error)
	UpdateRule(ctx context.Context, zoneUUID, ruleUUID string, req *UpdateCDNRuleRequest) (*CDNRule, error)
	DeleteRule(ctx context.Context, zoneUUID, ruleUUID string) error

	// WAF Rules
	ListWAFRules(ctx context.Context, zoneUUID string) ([]CDNRule, error)
	GetWAFRule(ctx context.Context, zoneUUID, ruleUUID string) (*CDNRule, error)
	CreateWAFRule(ctx context.Context, zoneUUID string, req *CreateCDNRuleRequest) (*CDNRule, error)
	UpdateWAFRule(ctx context.Context, zoneUUID, ruleUUID string, req *UpdateCDNRuleRequest) (*CDNRule, error)
	DeleteWAFRule(ctx context.Context, zoneUUID, ruleUUID string) error

	// Metrics
	// GetMetrics returns one analytics report of the zone as raw JSON. metricType is one of
	// the CDNMetric constants.
	GetMetrics(ctx context.Context, zoneUUID string, metricType string, params *CDNMetricsParams) (json.RawMessage, error)

	// Actions
	RequestSSL(ctx context.Context, zoneUUID string) error
	MoveZoneToProject(ctx context.Context, zoneUUID string, projectID int) error

	// Cache limits
	// GetCacheLimits returns the limits that apply to the cache of a zone and how much of them is
	// used. The CubePath team sets the limits: a null (nil) value means no limit.
	GetCacheLimits(ctx context.Context, zoneUUID string) (*CDNCacheLimits, error)

	// Security analytics
	// SecurityAnalytics ranks the security events of the zone by one dimension (the CDNSecurityBy
	// constants). params may be nil.
	SecurityAnalytics(ctx context.Context, zoneUUID string, by string, params *CDNSecurityAnalyticsParams) (*CDNSecurityTopResponse, error)
	// SecurityTimeline returns the security events of the zone over time.
	SecurityTimeline(ctx context.Context, zoneUUID string, params *CDNSecurityTimelineParams) ([]CDNSecurityTimelinePoint, error)
	// TopJa4 returns the most frequent JA4 TLS fingerprints of the zone (needs the
	// cdn_visitors:view permission).
	TopJa4(ctx context.Context, zoneUUID string, params *CDNMetricsParams) (*CDNTopJa4Response, error)

	// Cache purge
	// PurgeCache queues a purge on every edge location. Set Everything, or list up to 100
	// Paths (a path ending in * purges the prefix). An identical purge that has not started yet
	// is reused.
	PurgeCache(ctx context.Context, zoneUUID string, req *CDNPurgeRequest) (*CDNPurge, error)
	// ListPurges returns the latest 20 purges of the zone with their progress per location.
	ListPurges(ctx context.Context, zoneUUID string) ([]CDNPurgeStatus, error)

	// Token Auth
	// RotateTokenSecret generates a new Token Auth secret (and enables Token Auth). Every URL
	// signed with the old secret stops working.
	RotateTokenSecret(ctx context.Context, zoneUUID string) (string, error)
	// SignURL returns a signed URL for a zone with Token Auth enabled.
	SignURL(ctx context.Context, zoneUUID string, req *CDNSignURLRequest) (*CDNSignedURL, error)
}

// CDN analytics reports, for GetMetrics.
const (
	CDNMetricSummary        = "summary"
	CDNMetricRequests       = "requests"
	CDNMetricBandwidth      = "bandwidth"
	CDNMetricCache          = "cache"
	CDNMetricStatusCodes    = "status-codes"
	CDNMetricTopURLs        = "top-urls"
	CDNMetricTopCountries   = "top-countries"
	CDNMetricTopASN         = "top-asn"
	CDNMetricTopUserAgents  = "top-user-agents"
	CDNMetricBlocked        = "blocked"
	CDNMetricPOPs           = "pops"
	CDNMetricFileExtensions = "file-extensions"
	CDNMetricTopJa4         = "top-ja4"
)

// Values of the action of a firewall rule (action_config.action of the firewall_ip,
// firewall_country, firewall_asn and firewall_ua rule types). A rule without action blocks.
// CDNFirewallActionAllow is not valid for firewall_ua.
const (
	CDNFirewallActionBlock     = "block"
	CDNFirewallActionChallenge = "challenge"
	CDNFirewallActionAllow     = "allow"
)

// Protections a bypass rule can skip (action_config.skip of a bypass rule). CDNBypassSkipBotProtection
// and CDNBypassSkipReputation are the skips of the bot protection and of the security level.
const (
	CDNBypassSkipBotProtection = "bot_protection"
	CDNBypassSkipReputation    = "reputation"
)

// Values of the by parameter of SecurityAnalytics. ip, user_agent and ja4 need the
// cdn_visitors:view permission.
const (
	CDNSecurityByReason    = "reason"
	CDNSecurityByRule      = "rule"
	CDNSecurityByIP        = "ip"
	CDNSecurityByASN       = "asn"
	CDNSecurityByCountry   = "country"
	CDNSecurityByPath      = "path"
	CDNSecurityByUserAgent = "user_agent"
	CDNSecurityByPOP       = "pop"
	CDNSecurityByJa4       = "ja4"
)

// Values of the action filter of the security analytics.
const (
	CDNSecurityActionBlocked     = "blocked"
	CDNSecurityActionChallenged  = "challenged"
	CDNSecurityActionRateLimited = "rate_limited"
	CDNSecurityActionMonitored   = "monitored"
)

// Values of the action of a rate_limit rule (action_config.action) and of its by key.
const (
	CDNRateLimitActionBlock     = "block"
	CDNRateLimitActionChallenge = "challenge"

	CDNRateLimitByIP      = "ip"
	CDNRateLimitByIPPath  = "ip_path"
	CDNRateLimitByNet     = "net"
	CDNRateLimitByASN     = "asn"
	CDNRateLimitByCountry = "country"
	CDNRateLimitByJa4     = "ja4"
	CDNRateLimitByHeader  = "header"
	CDNRateLimitByCookie  = "cookie"
	CDNRateLimitByQuery   = "query"
)

// CDNZone represents a CDN zone.
type CDNZone struct {
	UUID         string      `json:"uuid"`
	Name         string      `json:"name"`
	Domain       string      `json:"domain"`
	CustomDomain string      `json:"custom_domain"`
	Status       string      `json:"status"`
	PlanName     string      `json:"plan_name"`
	SSLType      string      `json:"ssl_type"`
	ProjectID    int         `json:"project_id"`
	Origins      []CDNOrigin `json:"origins"`
	Rules        []CDNRule   `json:"rules"`
	// TokenAuthSecret is only returned to callers that can change the zone, and by
	// UpdateZone when Token Auth is enabled for the first time.
	TokenAuthEnabled   bool    `json:"token_auth_enabled"`
	TokenAuthIPBinding bool    `json:"token_auth_ip_binding"`
	TokenAuthSecret    *string `json:"token_auth_secret,omitempty"`
	CORSEnabled        bool    `json:"cors_enabled"`
	CORSAllowOrigins   *string `json:"cors_allow_origins,omitempty"`
	CreatedAt          string  `json:"created_at"`
	UpdatedAt          string  `json:"updated_at"`

	// CacheLimits is only in the zone detail. Read only: the CubePath team sets the limits.
	CacheLimits *CDNCacheLimits `json:"cache_limits,omitempty"`
	// BotProtection and Security are in the zone list and detail.
	BotProtection *CDNBotProtection `json:"bot_protection,omitempty"`
	Security      *CDNSecurity      `json:"security,omitempty"`
}

// CDNCacheLimits are the limits of the cache of a zone, set by the CubePath team. A nil value
// is no limit. The usage fields (Used, UsedLastHour, HeavyUsedLastHour, QuotaBytesUsed) are only
// filled by GetCacheLimits.
type CDNCacheLimits struct {
	// MaxObjectBytes is the largest object stored in the cache: a larger one is served without
	// storing it.
	MaxObjectBytes    *int64             `json:"max_object_bytes"`
	MinRuleTTLSeconds *int               `json:"min_rule_ttl_seconds"`
	CacheRules        CDNCacheRulesLimit `json:"cache_rules"`
	CacheKey          CDNCacheKeyLimit   `json:"cache_key"`
	Stale             CDNCacheStaleLimit `json:"stale"`
	Purge             CDNCachePurgeLimit `json:"purge"`
	QuotaBytes        *int64             `json:"quota_bytes"`
	QuotaBytesUsed    *int64             `json:"quota_bytes_used,omitempty"`
	AnalyticsDays     *int               `json:"analytics_days"`
}

// CDNCacheRulesLimit is how many cache rules the zone admits (nil: no limit) and how many it has.
type CDNCacheRulesLimit struct {
	Max  *int `json:"max"`
	Used *int `json:"used,omitempty"`
}

// CDNCacheKeyLimit is how much a cache key rule may use. Level is "basic", "lists" or "headers".
type CDNCacheKeyLimit struct {
	Level          string `json:"level"`
	MaxQueryParams int    `json:"max_query_params"`
	MaxVaryHeaders int    `json:"max_vary_headers"`
}

// CDNCacheStaleLimit is the longest grace and stale-if-error a cache rule may set (nil: no limit).
type CDNCacheStaleLimit struct {
	MaxGraceSeconds        *int `json:"max_grace_seconds"`
	MaxStaleIfErrorSeconds *int `json:"max_stale_if_error_seconds"`
}

// CDNCachePurgeLimit is how many purges per hour the zone admits (nil: no limit); HeavyPerHour
// counts the whole-zone and prefix purges.
type CDNCachePurgeLimit struct {
	PerHour           *int `json:"per_hour"`
	HeavyPerHour      *int `json:"heavy_per_hour"`
	UsedLastHour      *int `json:"used_last_hour,omitempty"`
	HeavyUsedLastHour *int `json:"heavy_used_last_hour,omitempty"`
}

// CDNBotProtection is the bot protection of a zone. Mode is "off", "log", "challenge" or
// "block"; AICrawlers is "allow" or "block". Available and LogAvailable tell whether the
// platform lets the zone use modes other than off and the log mode.
type CDNBotProtection struct {
	Mode         string `json:"mode"`
	AICrawlers   string `json:"ai_crawlers"`
	Available    bool   `json:"available"`
	LogAvailable bool   `json:"log_available"`
}

// CDNBotProtectionUpdate changes the bot protection of a zone. Only the keys that are set change.
type CDNBotProtectionUpdate struct {
	Mode       *string `json:"mode,omitempty"`
	AICrawlers *string `json:"ai_crawlers,omitempty"`
}

// CDNSecurity is the security level of a zone: "off", "low", "medium" or "high". LevelEffective
// is "under_attack" while the Under Attack mode is on, otherwise the same as Level (read only).
// Lists says, by level, which reputation lists the level applies.
type CDNSecurity struct {
	Level          string              `json:"level"`
	LevelEffective string              `json:"level_effective"`
	Available      bool                `json:"available"`
	Lists          map[string][]string `json:"lists"`
}

// CDNSecurityUpdate changes the security level of a zone. under_attack is not a level: use the
// Under Attack settings of the zone.
type CDNSecurityUpdate struct {
	Level *string `json:"level,omitempty"`
}

// CDNSecurityAnalyticsParams are the optional parameters of SecurityAnalytics. Minutes is 1 to
// 43200 (default 60), Action one of the CDNSecurityAction constants, Limit 1 to 100 (default 20).
type CDNSecurityAnalyticsParams struct {
	Minutes  int
	Action   string
	Reason   string
	RuleUUID string
	Limit    int
}

// CDNSecurityTimelineParams are the optional parameters of SecurityTimeline. BucketSeconds is
// the width of each point, 60 to 86400 (default 300).
type CDNSecurityTimelineParams struct {
	Minutes       int
	BucketSeconds int
	Action        string
	Reason        string
	RuleUUID      string
}

// CDNSecurityTopRow is one row of the ranking of the security events.
type CDNSecurityTopRow struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Events      int64  `json:"events"`
	Blocked     int64  `json:"blocked"`
	Challenged  int64  `json:"challenged"`
	Monitored   int64  `json:"monitored"`
	RateLimited int64  `json:"rate_limited"`
}

// CDNSecurityTopResponse is the security events of a zone ranked by one dimension.
type CDNSecurityTopResponse struct {
	ZoneUUID           string              `json:"zone_uuid"`
	Domain             string              `json:"domain"`
	PeriodMinutes      int                 `json:"period_minutes"`
	By                 string              `json:"by"`
	RetentionDays      int                 `json:"retention_days"`
	VisitorDataVisible bool                `json:"visitor_data_visible"`
	Data               []CDNSecurityTopRow `json:"data"`
}

// CDNSecurityTimelinePoint is one bucket of the security events over time.
type CDNSecurityTimelinePoint struct {
	TS          string `json:"ts"`
	Blocked     int64  `json:"blocked"`
	Challenged  int64  `json:"challenged"`
	Monitored   int64  `json:"monitored"`
	RateLimited int64  `json:"rate_limited"`
}

// CDNJa4Row is one JA4 TLS fingerprint of the top-ja4 report.
type CDNJa4Row struct {
	Ja4             string `json:"ja4"`
	Requests        int64  `json:"requests"`
	UserAgentSample string `json:"user_agent_sample"`
}

// CDNTopJa4Response is the most frequent JA4 fingerprints of a zone.
type CDNTopJa4Response struct {
	ZoneUUID      string      `json:"zone_uuid"`
	Domain        string      `json:"domain"`
	PeriodMinutes int         `json:"period_minutes"`
	Data          []CDNJa4Row `json:"data"`
}

// CDNOrigin represents a CDN origin server.
type CDNOrigin struct {
	UUID               string `json:"uuid"`
	Name               string `json:"name"`
	Address            string `json:"address"`
	Port               int    `json:"port"`
	Protocol           string `json:"protocol"`
	Weight             int    `json:"weight"`
	Priority           int    `json:"priority"`
	IsBackup           bool   `json:"is_backup"`
	HealthCheckEnabled bool   `json:"health_check_enabled"`
	HealthCheckPath    string `json:"health_check_path"`
	// HealthCheckType is "tcp" or "http"; the path, method and expected status only apply to "http".
	HealthCheckType           string `json:"health_check_type"`
	HealthCheckMethod         string `json:"health_check_method"`
	HealthCheckExpectedStatus string `json:"health_check_expected_status"`
	HealthCheckInterval       int    `json:"health_check_interval"`
	HealthCheckThreshold      int    `json:"health_check_threshold"`
	// HealthStatus is healthy, unhealthy or unknown. "unknown" means no data yet, or "not checked" when no
	// origin of the zone has its check on (the nodes check every origin of a zone once one has it on).
	HealthStatus string `json:"health_status"`
	// HealthDetail says why the origin is down, nil when there is nothing to report.
	HealthDetail *string `json:"health_detail,omitempty"`
	// HealthChangedAt is the ISO 8601 UTC time of the last health status change.
	HealthChangedAt *string `json:"health_changed_at,omitempty"`
	VerifySSL       bool    `json:"verify_ssl"`
	HostHeader      string  `json:"host_header"`
	BasePath        string  `json:"base_path"`
	Enabled         bool    `json:"enabled"`
	// ObjectStorageBucketUUID is set when the origin serves a CubePath Object Storage bucket.
	ObjectStorageBucketUUID *string `json:"object_storage_bucket_uuid,omitempty"`
	CreatedAt               string  `json:"created_at"`
	UpdatedAt               string  `json:"updated_at"`
}

// CDNRule represents a CDN edge rule or WAF rule.
type CDNRule struct {
	UUID            string          `json:"uuid"`
	Name            string          `json:"name"`
	RuleType        string          `json:"rule_type"`
	Priority        int             `json:"priority"`
	MatchConditions json.RawMessage `json:"match_conditions"`
	ActionConfig    json.RawMessage `json:"action_config"`
	Enabled         bool            `json:"enabled"`
	ExpiresAt       string          `json:"expires_at"`
	CreatedAt       string          `json:"created_at"`
	UpdatedAt       string          `json:"updated_at"`
}

// CDNPlan represents a CDN plan.
type CDNPlan struct {
	UUID              string          `json:"uuid"`
	Name              string          `json:"name"`
	Description       string          `json:"description"`
	PricePerGB        json.RawMessage `json:"price_per_gb"`
	BasePricePerHour  float64         `json:"base_price_per_hour"`
	MaxZones          int             `json:"max_zones"`
	MaxOriginsPerZone int             `json:"max_origins_per_zone"`
	MaxRulesPerZone   int             `json:"max_rules_per_zone"`
	CustomSSLAllowed  bool            `json:"custom_ssl_allowed"`
}

// CDNMetricsParams represents query parameters for CDN metrics. Minutes is the look-back
// window (default 60), IntervalSeconds the bucket size of time series and Limit the size of
// top lists. The filters are optional: Country and ASN are comma separated lists, Status a
// comma separated list of status codes (it wins over StatusRange: "2xx" to "5xx"),
// CacheStatus "HIT" or "MISS", DeviceType "mobile", "desktop" or "bot". GroupBy is not
// supported by the API and is ignored.
type CDNMetricsParams struct {
	Minutes         int    `json:"minutes,omitempty"`
	IntervalSeconds int    `json:"interval_seconds,omitempty"`
	GroupBy         string `json:"group_by,omitempty"`
	Limit           int    `json:"limit,omitempty"`
	Country         string `json:"country,omitempty"`
	ASN             string `json:"asn,omitempty"`
	Status          string `json:"status,omitempty"`
	StatusRange     string `json:"status_range,omitempty"`
	CacheStatus     string `json:"cache_status,omitempty"`
	DeviceType      string `json:"device_type,omitempty"`
	PathPrefix      string `json:"path_prefix,omitempty"`
}

// CDNPurgeRequest selects what to purge: Everything, or a list of Paths.
type CDNPurgeRequest struct {
	Everything bool     `json:"everything,omitempty"`
	Paths      []string `json:"paths,omitempty"`
}

// CDNPurge is the response of a purge request.
type CDNPurge struct {
	Detail    string `json:"detail"`
	PurgeUUID string `json:"purge_uuid"`
	Status    string `json:"status"`
}

// CDNPurgeProgress counts the edge nodes of a purge.
type CDNPurgeProgress struct {
	Expected  int `json:"expected"`
	Completed int `json:"completed"`
	Failed    int `json:"failed"`
}

// CDNPurgePOP is the progress of a purge in one location.
type CDNPurgePOP struct {
	POP       string `json:"pop"`
	Expected  int    `json:"expected"`
	Completed int    `json:"completed"`
	Failed    int    `json:"failed"`
}

// CDNPurgeStatus is a purge with its progress. Status is "pending" or "in_progress", or one of
// the final states "completed", "partial", "failed" and "expired".
type CDNPurgeStatus struct {
	PurgeUUID   string           `json:"purge_uuid"`
	Scope       string           `json:"scope"`
	Paths       []string         `json:"paths"`
	Status      string           `json:"status"`
	RequestedAt string           `json:"requested_at"`
	CompletedAt *string          `json:"completed_at"`
	Nodes       CDNPurgeProgress `json:"nodes"`
	POPs        []CDNPurgePOP    `json:"pops"`
}

// CDNSignURLRequest represents a request to sign a URL. Path is a path or full URL (only the
// path is signed). ExpiresIn is 60-604800 seconds (default 3600). ClientIP is required when
// the zone binds tokens to the client IP.
type CDNSignURLRequest struct {
	Path      string `json:"path"`
	ExpiresIn int    `json:"expires_in,omitempty"`
	ClientIP  string `json:"client_ip,omitempty"`
}

// CDNSignedURL is a signed URL. Expires is a Unix time.
type CDNSignedURL struct {
	Detail    string `json:"detail"`
	SignedURL string `json:"signed_url"`
	Token     string `json:"token"`
	Expires   int64  `json:"expires"`
}

// CreateCDNZoneRequest represents a request to create a CDN zone.
type CreateCDNZoneRequest struct {
	Name         string `json:"name"`
	PlanName     string `json:"plan_name"`
	CustomDomain string `json:"custom_domain,omitempty"`
	ProjectID    *int   `json:"project_id,omitempty"`
}

// UpdateCDNZoneRequest represents a request to update a CDN zone.
//
// Enabling Token Auth for the first time generates a secret, returned once in
// CDNZone.TokenAuthSecret. CORSAllowOrigins is "*" or a comma separated list of origins.
type UpdateCDNZoneRequest struct {
	Name               *string `json:"name,omitempty"`
	CustomDomain       *string `json:"custom_domain,omitempty"`
	SSLType            *string `json:"ssl_type,omitempty"`
	CertificateUUID    *string `json:"certificate_uuid,omitempty"`
	TokenAuthEnabled   *bool   `json:"token_auth_enabled,omitempty"`
	TokenAuthIPBinding *bool   `json:"token_auth_ip_binding,omitempty"`
	CORSEnabled        *bool   `json:"cors_enabled,omitempty"`
	CORSAllowOrigins   *string `json:"cors_allow_origins,omitempty"`

	BotProtection *CDNBotProtectionUpdate `json:"bot_protection,omitempty"`
	Security      *CDNSecurityUpdate      `json:"security,omitempty"`
}

// CreateCDNOriginRequest represents a request to create a CDN origin.
//
// To serve a CubePath Object Storage bucket, set ObjectStorageBucketUUID and only Name,
// Weight, Priority and IsBackup: the API fills the address, TLS, health check and read only
// credentials of the bucket, and refuses any other field. The request is serialized that way
// automatically when ObjectStorageBucketUUID is set.
type CreateCDNOriginRequest struct {
	Name               string `json:"name"`
	OriginURL          string `json:"origin_url,omitempty"`
	Address            string `json:"address,omitempty"`
	Port               *int   `json:"port,omitempty"`
	Protocol           string `json:"protocol,omitempty"`
	Weight             int    `json:"weight"`
	Priority           int    `json:"priority"`
	IsBackup           bool   `json:"is_backup"`
	HealthCheckEnabled bool   `json:"health_check_enabled"`
	// HealthCheckPath is only used when HealthCheckType is "http" (the API defaults it to "/").
	HealthCheckPath string `json:"health_check_path,omitempty"`
	// HealthCheckType is "tcp" (default) or "http". The fields below are omitted when empty or
	// zero so the API defaults apply.
	HealthCheckType string `json:"health_check_type,omitempty"`
	// HealthCheckMethod is "GET" (default) or "HEAD".
	HealthCheckMethod string `json:"health_check_method,omitempty"`
	// HealthCheckExpectedStatus is 1 to 8 statuses or classes separated by spaces, such as
	// "200" or "2xx 3xx" (default).
	HealthCheckExpectedStatus string `json:"health_check_expected_status,omitempty"`
	// HealthCheckInterval is in seconds, 5 to 300 (default 10).
	HealthCheckInterval int `json:"health_check_interval,omitempty"`
	// HealthCheckThreshold is the number of checks that flip the status, 1 to 10 (default 3).
	HealthCheckThreshold int    `json:"health_check_threshold,omitempty"`
	VerifySSL            bool   `json:"verify_ssl"`
	HostHeader           string `json:"host_header,omitempty"`
	BasePath             string `json:"base_path,omitempty"`
	Enabled              bool   `json:"enabled"`
	// ObjectStorageBucketUUID makes the origin serve a CubePath Object Storage bucket.
	ObjectStorageBucketUUID string `json:"object_storage_bucket_uuid,omitempty"`
}

// MarshalJSON sends only the fields the API accepts next to object_storage_bucket_uuid when the
// origin is a bucket origin, and the regular fields otherwise.
func (r CreateCDNOriginRequest) MarshalJSON() ([]byte, error) {
	type plain CreateCDNOriginRequest
	if r.ObjectStorageBucketUUID == "" {
		return json.Marshal(plain(r))
	}
	body := map[string]interface{}{
		"name":                       r.Name,
		"object_storage_bucket_uuid": r.ObjectStorageBucketUUID,
		"is_backup":                  r.IsBackup,
	}
	if r.Weight > 0 {
		body["weight"] = r.Weight
	}
	if r.Priority > 0 {
		body["priority"] = r.Priority
	}
	return json.Marshal(body)
}

// UpdateCDNOriginRequest represents a request to update a CDN origin.
type UpdateCDNOriginRequest struct {
	Name               *string `json:"name,omitempty"`
	Address            *string `json:"address,omitempty"`
	Port               *int    `json:"port,omitempty"`
	Protocol           *string `json:"protocol,omitempty"`
	Weight             *int    `json:"weight,omitempty"`
	Priority           *int    `json:"priority,omitempty"`
	IsBackup           *bool   `json:"is_backup,omitempty"`
	HostHeader         *string `json:"host_header,omitempty"`
	BasePath           *string `json:"base_path,omitempty"`
	HealthCheckEnabled *bool   `json:"health_check_enabled,omitempty"`
	HealthCheckPath    *string `json:"health_check_path,omitempty"`
	// Health check fields: see CreateCDNOriginRequest. A nil field stays unchanged.
	HealthCheckType           *string `json:"health_check_type,omitempty"`
	HealthCheckMethod         *string `json:"health_check_method,omitempty"`
	HealthCheckExpectedStatus *string `json:"health_check_expected_status,omitempty"`
	HealthCheckInterval       *int    `json:"health_check_interval,omitempty"`
	HealthCheckThreshold      *int    `json:"health_check_threshold,omitempty"`
	VerifySSL                 *bool   `json:"verify_ssl,omitempty"`
	Enabled                   *bool   `json:"enabled,omitempty"`
}

// CreateCDNRuleRequest represents a request to create a CDN rule.
type CreateCDNRuleRequest struct {
	Name            string          `json:"name"`
	RuleType        string          `json:"rule_type"`
	Priority        int             `json:"priority"`
	MatchConditions json.RawMessage `json:"match_conditions,omitempty"`
	ActionConfig    json.RawMessage `json:"action_config"`
	Enabled         bool            `json:"enabled"`
}

// UpdateCDNRuleRequest represents a request to update a CDN rule.
type UpdateCDNRuleRequest struct {
	Name            *string          `json:"name,omitempty"`
	Priority        *int             `json:"priority,omitempty"`
	MatchConditions *json.RawMessage `json:"match_conditions,omitempty"`
	ActionConfig    *json.RawMessage `json:"action_config,omitempty"`
	Enabled         *bool            `json:"enabled,omitempty"`
}

type cdnService struct {
	client *Client
}

// Zones

func (s *cdnService) ListZones(ctx context.Context) ([]CDNZone, error) {
	var zones []CDNZone
	if err := s.client.get(ctx, "/cdn/zones", &zones); err != nil {
		return nil, err
	}
	return zones, nil
}

func (s *cdnService) GetZone(ctx context.Context, zoneUUID string) (*CDNZone, error) {
	var zone CDNZone
	if err := s.client.get(ctx, fmt.Sprintf("/cdn/zones/%s", zoneUUID), &zone); err != nil {
		return nil, err
	}
	return &zone, nil
}

func (s *cdnService) CreateZone(ctx context.Context, req *CreateCDNZoneRequest) (*CDNZone, error) {
	var zone CDNZone
	if err := s.client.post(ctx, "/cdn/zones", req, &zone); err != nil {
		return nil, err
	}
	return &zone, nil
}

func (s *cdnService) UpdateZone(ctx context.Context, zoneUUID string, req *UpdateCDNZoneRequest) (*CDNZone, error) {
	var zone CDNZone
	if err := s.client.patch(ctx, fmt.Sprintf("/cdn/zones/%s", zoneUUID), req, &zone); err != nil {
		return nil, err
	}
	return &zone, nil
}

func (s *cdnService) DeleteZone(ctx context.Context, zoneUUID string) error {
	return s.client.del(ctx, fmt.Sprintf("/cdn/zones/%s", zoneUUID))
}

func (s *cdnService) GetZonePricing(ctx context.Context, zoneUUID string) (json.RawMessage, error) {
	data, err := s.client.getRaw(ctx, fmt.Sprintf("/cdn/zones/%s/pricing", zoneUUID))
	if err != nil {
		return nil, err
	}
	return json.RawMessage(data), nil
}

func (s *cdnService) ListPlans(ctx context.Context) ([]CDNPlan, error) {
	var plans []CDNPlan
	if err := s.client.get(ctx, "/cdn/plans", &plans); err != nil {
		return nil, err
	}
	return plans, nil
}

// Origins

func (s *cdnService) ListOrigins(ctx context.Context, zoneUUID string) ([]CDNOrigin, error) {
	var origins []CDNOrigin
	if err := s.client.get(ctx, fmt.Sprintf("/cdn/zones/%s/origins", zoneUUID), &origins); err != nil {
		return nil, err
	}
	return origins, nil
}

func (s *cdnService) CreateOrigin(ctx context.Context, zoneUUID string, req *CreateCDNOriginRequest) (*CDNOrigin, error) {
	var origin CDNOrigin
	if err := s.client.post(ctx, fmt.Sprintf("/cdn/zones/%s/origins", zoneUUID), req, &origin); err != nil {
		return nil, err
	}
	return &origin, nil
}

func (s *cdnService) UpdateOrigin(ctx context.Context, zoneUUID, originUUID string, req *UpdateCDNOriginRequest) (*CDNOrigin, error) {
	var origin CDNOrigin
	if err := s.client.patch(ctx, fmt.Sprintf("/cdn/zones/%s/origins/%s", zoneUUID, originUUID), req, &origin); err != nil {
		return nil, err
	}
	return &origin, nil
}

func (s *cdnService) DeleteOrigin(ctx context.Context, zoneUUID, originUUID string) error {
	return s.client.del(ctx, fmt.Sprintf("/cdn/zones/%s/origins/%s", zoneUUID, originUUID))
}

// Rules

func (s *cdnService) ListRules(ctx context.Context, zoneUUID string) ([]CDNRule, error) {
	var rules []CDNRule
	if err := s.client.get(ctx, fmt.Sprintf("/cdn/zones/%s/rules", zoneUUID), &rules); err != nil {
		return nil, err
	}
	return rules, nil
}

func (s *cdnService) GetRule(ctx context.Context, zoneUUID, ruleUUID string) (*CDNRule, error) {
	var rule CDNRule
	if err := s.client.get(ctx, fmt.Sprintf("/cdn/zones/%s/rules/%s", zoneUUID, ruleUUID), &rule); err != nil {
		return nil, err
	}
	return &rule, nil
}

func (s *cdnService) CreateRule(ctx context.Context, zoneUUID string, req *CreateCDNRuleRequest) (*CDNRule, error) {
	var rule CDNRule
	if err := s.client.post(ctx, fmt.Sprintf("/cdn/zones/%s/rules", zoneUUID), req, &rule); err != nil {
		return nil, err
	}
	return &rule, nil
}

func (s *cdnService) UpdateRule(ctx context.Context, zoneUUID, ruleUUID string, req *UpdateCDNRuleRequest) (*CDNRule, error) {
	var rule CDNRule
	if err := s.client.patch(ctx, fmt.Sprintf("/cdn/zones/%s/rules/%s", zoneUUID, ruleUUID), req, &rule); err != nil {
		return nil, err
	}
	return &rule, nil
}

func (s *cdnService) DeleteRule(ctx context.Context, zoneUUID, ruleUUID string) error {
	return s.client.del(ctx, fmt.Sprintf("/cdn/zones/%s/rules/%s", zoneUUID, ruleUUID))
}

// WAF Rules

func (s *cdnService) ListWAFRules(ctx context.Context, zoneUUID string) ([]CDNRule, error) {
	var rules []CDNRule
	if err := s.client.get(ctx, fmt.Sprintf("/cdn/zones/%s/waf-rules", zoneUUID), &rules); err != nil {
		return nil, err
	}
	return rules, nil
}

func (s *cdnService) GetWAFRule(ctx context.Context, zoneUUID, ruleUUID string) (*CDNRule, error) {
	var rule CDNRule
	if err := s.client.get(ctx, fmt.Sprintf("/cdn/zones/%s/waf-rules/%s", zoneUUID, ruleUUID), &rule); err != nil {
		return nil, err
	}
	return &rule, nil
}

func (s *cdnService) CreateWAFRule(ctx context.Context, zoneUUID string, req *CreateCDNRuleRequest) (*CDNRule, error) {
	var rule CDNRule
	if err := s.client.post(ctx, fmt.Sprintf("/cdn/zones/%s/waf-rules", zoneUUID), req, &rule); err != nil {
		return nil, err
	}
	return &rule, nil
}

func (s *cdnService) UpdateWAFRule(ctx context.Context, zoneUUID, ruleUUID string, req *UpdateCDNRuleRequest) (*CDNRule, error) {
	var rule CDNRule
	if err := s.client.patch(ctx, fmt.Sprintf("/cdn/zones/%s/waf-rules/%s", zoneUUID, ruleUUID), req, &rule); err != nil {
		return nil, err
	}
	return &rule, nil
}

func (s *cdnService) DeleteWAFRule(ctx context.Context, zoneUUID, ruleUUID string) error {
	return s.client.del(ctx, fmt.Sprintf("/cdn/zones/%s/waf-rules/%s", zoneUUID, ruleUUID))
}

// Metrics

func (s *cdnService) GetMetrics(ctx context.Context, zoneUUID string, metricType string, params *CDNMetricsParams) (json.RawMessage, error) {
	path := metricsPath(zoneUUID, metricType, params)

	data, err := s.client.getRaw(ctx, path)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(data), nil
}

func metricsPath(zoneUUID, metricType string, params *CDNMetricsParams) string {
	path := fmt.Sprintf("/cdn/zones/%s/metrics/%s", zoneUUID, metricType)

	if params != nil {
		v := url.Values{}
		if params.Minutes > 0 {
			v.Set("minutes", strconv.Itoa(params.Minutes))
		}
		if params.IntervalSeconds > 0 {
			v.Set("interval_seconds", strconv.Itoa(params.IntervalSeconds))
		}
		if params.Limit > 0 {
			v.Set("limit", strconv.Itoa(params.Limit))
		}
		for k, val := range map[string]string{
			"country":      params.Country,
			"asn":          params.ASN,
			"status":       params.Status,
			"status_range": params.StatusRange,
			"cache_status": params.CacheStatus,
			"device_type":  params.DeviceType,
			"path_prefix":  params.PathPrefix,
		} {
			if val != "" {
				v.Set(k, val)
			}
		}
		if len(v) > 0 {
			path += "?" + v.Encode()
		}
	}
	return path
}

// TopJa4 returns the most frequent JA4 TLS fingerprints of the zone.
func (s *cdnService) TopJa4(ctx context.Context, zoneUUID string, params *CDNMetricsParams) (*CDNTopJa4Response, error) {
	var out CDNTopJa4Response
	if err := s.client.get(ctx, metricsPath(zoneUUID, CDNMetricTopJa4, params), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetCacheLimits returns the cache limits of the zone with how much of them is used.
func (s *cdnService) GetCacheLimits(ctx context.Context, zoneUUID string) (*CDNCacheLimits, error) {
	var out CDNCacheLimits
	if err := s.client.get(ctx, fmt.Sprintf("/cdn/zones/%s/cache-limits", zoneUUID), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SecurityAnalytics ranks the security events of the zone by one dimension.
func (s *cdnService) SecurityAnalytics(ctx context.Context, zoneUUID string, by string, params *CDNSecurityAnalyticsParams) (*CDNSecurityTopResponse, error) {
	v := url.Values{}
	v.Set("by", by)
	if params != nil {
		if params.Minutes > 0 {
			v.Set("minutes", strconv.Itoa(params.Minutes))
		}
		if params.Limit > 0 {
			v.Set("limit", strconv.Itoa(params.Limit))
		}
		setIfNotEmpty(v, "action", params.Action)
		setIfNotEmpty(v, "reason", params.Reason)
		setIfNotEmpty(v, "rule_uuid", params.RuleUUID)
	}
	var out CDNSecurityTopResponse
	if err := s.client.get(ctx, fmt.Sprintf("/cdn/zones/%s/security-analytics?%s", zoneUUID, v.Encode()), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SecurityTimeline returns the security events of the zone over time.
func (s *cdnService) SecurityTimeline(ctx context.Context, zoneUUID string, params *CDNSecurityTimelineParams) ([]CDNSecurityTimelinePoint, error) {
	path := fmt.Sprintf("/cdn/zones/%s/security-analytics/timeline", zoneUUID)
	if params != nil {
		v := url.Values{}
		if params.Minutes > 0 {
			v.Set("minutes", strconv.Itoa(params.Minutes))
		}
		if params.BucketSeconds > 0 {
			v.Set("bucket", strconv.Itoa(params.BucketSeconds))
		}
		setIfNotEmpty(v, "action", params.Action)
		setIfNotEmpty(v, "reason", params.Reason)
		setIfNotEmpty(v, "rule_uuid", params.RuleUUID)
		if len(v) > 0 {
			path += "?" + v.Encode()
		}
	}
	var out []CDNSecurityTimelinePoint
	if err := s.client.get(ctx, path, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func setIfNotEmpty(v url.Values, key, val string) {
	if val != "" {
		v.Set(key, val)
	}
}

// Actions

// RequestSSL re-triggers automatic SSL issuance for the zone's current
// custom_domain. Use after fixing a missing/incorrect CNAME — the initial
// PATCH zone flow only queues a cert task when custom_domain changes, so
// this is the way to retry without resetting the field.
func (s *cdnService) RequestSSL(ctx context.Context, zoneUUID string) error {
	return s.client.post(ctx, fmt.Sprintf("/cdn/zones/%s/request-ssl", zoneUUID), nil, nil)
}

// MoveZoneToProject reassigns a CDN zone to a different project within
// the same organization.
func (s *cdnService) MoveZoneToProject(ctx context.Context, zoneUUID string, projectID int) error {
	body := map[string]any{"project_id": projectID}
	return s.client.post(ctx, fmt.Sprintf("/cdn/zones/%s/move-project", zoneUUID), body, nil)
}

// Cache purge

func (s *cdnService) PurgeCache(ctx context.Context, zoneUUID string, req *CDNPurgeRequest) (*CDNPurge, error) {
	var purge CDNPurge
	if err := s.client.post(ctx, fmt.Sprintf("/cdn/zones/%s/purge-cache", zoneUUID), req, &purge); err != nil {
		return nil, err
	}
	return &purge, nil
}

func (s *cdnService) ListPurges(ctx context.Context, zoneUUID string) ([]CDNPurgeStatus, error) {
	var purges []CDNPurgeStatus
	if err := s.client.get(ctx, fmt.Sprintf("/cdn/zones/%s/purge-cache", zoneUUID), &purges); err != nil {
		return nil, err
	}
	return purges, nil
}

// Token Auth

func (s *cdnService) RotateTokenSecret(ctx context.Context, zoneUUID string) (string, error) {
	var result struct {
		TokenAuthSecret string `json:"token_auth_secret"`
	}
	if err := s.client.post(ctx, fmt.Sprintf("/cdn/zones/%s/token-auth/rotate-secret", zoneUUID), nil, &result); err != nil {
		return "", err
	}
	return result.TokenAuthSecret, nil
}

func (s *cdnService) SignURL(ctx context.Context, zoneUUID string, req *CDNSignURLRequest) (*CDNSignedURL, error) {
	var signed CDNSignedURL
	if err := s.client.post(ctx, fmt.Sprintf("/cdn/zones/%s/token-auth/sign-url", zoneUUID), req, &signed); err != nil {
		return nil, err
	}
	return &signed, nil
}
