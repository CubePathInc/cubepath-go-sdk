package cubepath

import (
	"context"
	"regexp"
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

// cdnSecurityReasonLabels are the readable labels of the block reasons of the edge that have one.
var cdnSecurityReasonLabels = map[string]string{
	"rep_firehol":      "Listed by FireHOL level1",
	"bot_js_score":     "Browser signals scored low",
	"bot_ja4_mismatch": "Browser fingerprint does not match its User-Agent",
	"bot_no_score":     "No browser signals after several pages",
}

// cdnRuleMatcherNames are the four names the edge can give a rule: the short and the long base, each with and
// without "_blk".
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

const cdnSecurityTopQuery = "query CdnSecurityAnalytics($zoneUuid: ID!, $minutes: Int!, $by: CdnSecurityTopBy!, $limit: Int!%s) { cdnSecurityTop(zoneUuid: $zoneUuid, minutes: $minutes, by: $by, limit: $limit%s) { key label events blocked challenged monitored rateLimited } }"

const cdnSecurityTimelineQuery = "query CdnSecurityTimeline($zoneUuid: ID!, $minutes: Int!, $bucketSeconds: Int!%s) { cdnSecurityTimeline(zoneUuid: $zoneUuid, minutes: $minutes, bucketSeconds: $bucketSeconds%s) { ts blocked challenged monitored rateLimited } }"

func withSecurityFilter(query string, filter map[string]interface{}, vars map[string]interface{}) string {
	if len(filter) == 0 {
		return strings.Replace(strings.Replace(query, "%s", "", 1), "%s", "", 1)
	}
	vars["filter"] = filter
	query = strings.Replace(query, "%s", ", $filter: CdnSecurityTopFilter", 1)
	return strings.Replace(query, "%s", ", filter: $filter", 1)
}

// cdnRuleLabels maps a rule matcher of the edge ("r" + the first 8 or all 32 hex digits of the rule uuid,
// maybe "_blk") to the name of the zone rule, as the ranking by rule showed it.
func (s *cdnService) cdnRuleLabels(ctx context.Context, zoneUUID string) (func(key string) string, error) {
	rules, err := s.ListRules(ctx, zoneUUID)
	if err != nil {
		return nil, err
	}
	waf, err := s.ListWAFRules(ctx, zoneUUID)
	if err != nil {
		return nil, err
	}
	byFull := map[string]string{}
	byShort := map[string][]string{}
	seen := map[string]bool{}
	for _, r := range append(rules, waf...) {
		if seen[r.UUID] {
			continue
		}
		seen[r.UUID] = true
		clean := strings.ToLower(strings.ReplaceAll(r.UUID, "-", ""))
		byFull[clean] = r.Name
		if len(clean) >= 8 {
			byShort[clean[:8]] = append(byShort[clean[:8]], r.Name)
		}
	}
	return func(key string) string {
		m := cdnMatcherRe.FindStringSubmatch(key)
		if m == nil {
			return ""
		}
		if len(m[1]) == 32 {
			return byFull[m[1]]
		}
		// Two rules that share the prefix are told apart by the long name; the short one is not a guess.
		if names := byShort[m[1]]; len(names) == 1 {
			return names[0]
		}
		return ""
	}, nil
}

var cdnMatcherRe = regexp.MustCompile(`^r([0-9a-f]{8}|[0-9a-f]{32})(_blk)?$`)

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
	query := withSecurityFilter(cdnSecurityTopQuery, cdnSecurityFilter(action, reason, ruleUUID), vars)
	var data struct {
		Rows []struct {
			Key         string `json:"key"`
			Label       string `json:"label"`
			Events      int64  `json:"events"`
			Blocked     int64  `json:"blocked"`
			Challenged  int64  `json:"challenged"`
			Monitored   int64  `json:"monitored"`
			RateLimited int64  `json:"rateLimited"`
		} `json:"cdnSecurityTop"`
	}
	if err := s.client.graphQL(ctx, query, vars, &data); err != nil {
		return nil, err
	}
	var ruleLabel func(string) string
	if strings.EqualFold(by, CDNSecurityByRule) && len(data.Rows) > 0 {
		var err error
		if ruleLabel, err = s.cdnRuleLabels(ctx, zoneUUID); err != nil {
			return nil, err
		}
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
		label := r.Label
		switch {
		case ruleLabel != nil:
			if name := ruleLabel(r.Key); name != "" {
				label = name
			}
		case strings.EqualFold(by, CDNSecurityByReason):
			if l, ok := cdnSecurityReasonLabels[r.Key]; ok {
				label = l
			}
		}
		out.Data = append(out.Data, CDNSecurityTopRow{
			Key: r.Key, Label: label, Events: r.Events, Blocked: r.Blocked, Challenged: r.Challenged,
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
