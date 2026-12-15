package cubepath

import (
	"context"
	"strings"
	"time"
)

// The security analytics (ranking and timeline) are read through the public GraphQL API.

const (
	cdnSecurityDefaultMinutes = 60
	cdnSecurityDefaultLimit   = 20
	cdnSecurityDefaultBucket  = 300
	// cdnSecurityMaxBuckets is how many points of a timeline the API takes.
	cdnSecurityMaxBuckets = 1500
	// cdnSecurityRetentionDays is how long the security log keeps events.
	cdnSecurityRetentionDays = 30
)

// cdnRuleMatcherNames are the four names the edge can give a rule: the short and the long base, each with and
// without "_blk". They filter the log by one rule (the rule_uuid of REST).
func cdnRuleMatcherNames(ruleUUID string) []string {
	clean := strings.ToLower(strings.ReplaceAll(ruleUUID, "-", ""))
	short := clean
	if len(short) > 8 {
		short = short[:8]
	}
	bases := []string{"r" + short, "r" + clean}
	return append(bases, bases[0]+"_blk", bases[1]+"_blk")
}

func cdnSecurityFilter(action, reason, ruleUUID string) map[string]interface{} {
	f := map[string]interface{}{}
	if action != "" {
		f["actions"] = []string{action}
	}
	if reason != "" {
		f["reason"] = reason
	}
	if ruleUUID != "" {
		f["ruleNames"] = cdnRuleMatcherNames(ruleUUID)
	}
	return f
}

// cdnSecurityTopQuery reads the ranking. displayLabel is the label REST gave: the name of the rule by RULE (a rule of
// the zone or a protection of the platform, the key when it has none), the readable name of a few reasons by REASON,
// label otherwise. The server resolves it, so the SDK reads no rule list. The ranking by rule is its own operation:
// it is the one that makes the server read the rules of the zone.
func cdnSecurityTopQuery(by string) string {
	op := "CdnSecurityAnalytics"
	if strings.EqualFold(by, CDNSecurityByRule) {
		op = "CdnSecurityAnalyticsByRule"
	}
	return "query " + op + "($zoneUuid: ID!, $minutes: Int!, $by: CdnSecurityTopBy!, $limit: Int!%s) { cdnSecurityTop(zoneUuid: $zoneUuid, minutes: $minutes, by: $by, limit: $limit%s) { key displayLabel events blocked challenged monitored rateLimited } }"
}

const cdnSecurityTimelineQuery = "query CdnSecurityTimeline($zoneUuid: ID!, $minutes: Int!, $bucketSeconds: Int!%s) { cdnSecurityTimeline(zoneUuid: $zoneUuid, minutes: $minutes, bucketSeconds: $bucketSeconds%s) { ts blocked challenged monitored rateLimited } }"

func withSecurityFilter(query string, filter map[string]interface{}, vars map[string]interface{}) string {
	if len(filter) == 0 {
		return strings.Replace(strings.Replace(query, "%s", "", 1), "%s", "", 1)
	}
	vars["filter"] = filter
	query = strings.Replace(query, "%s", ", $filter: CdnSecurityTopFilter", 1)
	return strings.Replace(query, "%s", ", filter: $filter", 1)
}

func (s *cdnService) SecurityAnalytics(ctx context.Context, zoneUUID string, by string, params *CDNSecurityAnalyticsParams) (*CDNSecurityTopResponse, error) {
	minutes, limit := cdnSecurityDefaultMinutes, cdnSecurityDefaultLimit
	var action, reason, ruleUUID string
	if params != nil {
		if params.Minutes > 0 {
			minutes = params.Minutes
		}
		if params.Limit > 0 {
			limit = params.Limit
		}
		action, reason, ruleUUID = params.Action, params.Reason, params.RuleUUID
	}
	vars := map[string]interface{}{"zoneUuid": zoneUUID, "minutes": minutes, "by": strings.ToUpper(by), "limit": limit}
	query := withSecurityFilter(cdnSecurityTopQuery(by), cdnSecurityFilter(action, reason, ruleUUID), vars)
	var data struct {
		Rows []struct {
			Key          string `json:"key"`
			DisplayLabel string `json:"displayLabel"`
			Events       int64  `json:"events"`
			Blocked      int64  `json:"blocked"`
			Challenged   int64  `json:"challenged"`
			Monitored    int64  `json:"monitored"`
			RateLimited  int64  `json:"rateLimited"`
		} `json:"cdnSecurityTop"`
	}
	if err := s.client.graphQL(ctx, query, vars, &data); err != nil {
		return nil, err
	}
	out := &CDNSecurityTopResponse{
		ZoneUUID:      zoneUUID,
		PeriodMinutes: minutes,
		By:            by,
		RetentionDays: cdnSecurityRetentionDays,
		// A visitor ranking only answers with the cdn_visitors:view permission; for the others
		// GraphQL does not say whether the caller has it.
		VisitorDataVisible: by == CDNSecurityByIP || by == CDNSecurityByUserAgent || by == CDNSecurityByJa4,
		Data:               make([]CDNSecurityTopRow, 0, len(data.Rows)),
	}
	for _, r := range data.Rows {
		out.Data = append(out.Data, CDNSecurityTopRow{
			Key: r.Key, Label: r.DisplayLabel, Events: r.Events, Blocked: r.Blocked, Challenged: r.Challenged,
			Monitored: r.Monitored, RateLimited: r.RateLimited,
		})
	}
	return out, nil
}

func (s *cdnService) SecurityTimeline(ctx context.Context, zoneUUID string, params *CDNSecurityTimelineParams) ([]CDNSecurityTimelinePoint, error) {
	minutes, bucket := cdnSecurityDefaultMinutes, 0
	var action, reason, ruleUUID string
	if params != nil {
		if params.Minutes > 0 {
			minutes = params.Minutes
		}
		bucket = params.BucketSeconds
		action, reason, ruleUUID = params.Action, params.Reason, params.RuleUUID
	}
	if bucket <= 0 {
		// 300 seconds, or the smallest width that keeps the window within the points the API takes.
		bucket = cdnSecurityDefaultBucket
		if w := (minutes*60 + cdnSecurityMaxBuckets - 1) / cdnSecurityMaxBuckets; w > bucket {
			bucket = w
		}
	}
	vars := map[string]interface{}{"zoneUuid": zoneUUID, "minutes": minutes, "bucketSeconds": bucket}
	query := withSecurityFilter(cdnSecurityTimelineQuery, cdnSecurityFilter(action, reason, ruleUUID), vars)
	var data struct {
		Rows []struct {
			TS          int64 `json:"ts"`
			Blocked     int64 `json:"blocked"`
			Challenged  int64 `json:"challenged"`
			Monitored   int64 `json:"monitored"`
			RateLimited int64 `json:"rateLimited"`
		} `json:"cdnSecurityTimeline"`
	}
	if err := s.client.graphQL(ctx, query, vars, &data); err != nil {
		return nil, err
	}
	out := make([]CDNSecurityTimelinePoint, 0, len(data.Rows))
	for _, r := range data.Rows {
		out = append(out, CDNSecurityTimelinePoint{
			TS:      time.Unix(r.TS, 0).UTC().Format(time.RFC3339),
			Blocked: r.Blocked, Challenged: r.Challenged, Monitored: r.Monitored, RateLimited: r.RateLimited,
		})
	}
	return out, nil
}
