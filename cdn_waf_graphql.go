package cubepath

import (
	"context"
	"encoding/json"
	"time"
)

// The WAF reports (metrics/waf and metrics/waf/events) read four cdnWaf* fields in one request, or the
// events field, so they do not fit the one-field cdnReport table. The output has the keys the REST routes
// gave, as the other SDKs build it.

const cdnWAFQuery = `query CdnMetricsWaf($zoneUuid: ID!, $minutes: Int!) { ` +
	`summary: cdnWafSummary(zoneUuid: $zoneUuid, minutes: $minutes) { evaluated flagged wouldBlock blocked skipped ruleset notes } ` +
	`rules: cdnWafRules(zoneUuid: $zoneUuid, minutes: $minutes, limit: 20) { ruleId category description hits } ` +
	`paths: cdnWafPaths(zoneUuid: $zoneUuid, minutes: $minutes, limit: 20) { path hits } ` +
	`countries: cdnWafCountries(zoneUuid: $zoneUuid, minutes: $minutes, limit: 20) { country hits } }`

const cdnWAFEventsQuery = `query CdnMetricsWafEvents($zoneUuid: ID!, $minutes: Int!, $limit: Int!, $minScore: Int!) { ` +
	`cdnWafEvents(zoneUuid: $zoneUuid, minutes: $minutes, limit: $limit, minScore: $minScore) { ` +
	`timestampMs host method path status country asn clientIp score wouldBlock ruleIds ruleset requestId pop } }`

func (c *Client) runCDNWAF(ctx context.Context, metricType, zoneUUID string, p *CDNMetricsParams) (json.RawMessage, error) {
	minutes := cdnDefaultMinutes
	if p != nil && p.Minutes > 0 {
		minutes = p.Minutes
	}
	vars := map[string]interface{}{"zoneUuid": zoneUUID, "minutes": minutes}
	var data map[string]json.RawMessage
	var out map[string]interface{}
	if metricType == CDNMetricWAF {
		if err := c.graphQL(ctx, cdnWAFQuery, vars, &data); err != nil {
			return nil, err
		}
		var err error
		if out, err = shapeCDNWAF(data, minutes); err != nil {
			return nil, err
		}
	} else {
		vars["limit"] = 50
		vars["minScore"] = 0
		if p != nil && p.Limit > 0 {
			vars["limit"] = p.Limit
		}
		if p != nil && p.MinScore > 0 {
			vars["minScore"] = p.MinScore
		}
		if err := c.graphQL(ctx, cdnWAFEventsQuery, vars, &data); err != nil {
			return nil, err
		}
		var err error
		if out, err = shapeCDNWAFEvents(data); err != nil {
			return nil, err
		}
	}
	return json.Marshal(out)
}

func wafRows(raw json.RawMessage, keys map[string]string) ([]interface{}, error) {
	rows, err := decodeRows(raw)
	if err != nil {
		return nil, err
	}
	out := make([]interface{}, 0, len(rows))
	for _, r := range rows {
		o := cdnRow{}
		for from, to := range keys {
			o[to] = r[from]
		}
		out = append(out, o)
	}
	return out, nil
}

func shapeCDNWAF(data map[string]json.RawMessage, minutes int) (map[string]interface{}, error) {
	s, err := decodeRow(data["summary"])
	if err != nil {
		return nil, err
	}
	rules, err := wafRows(data["rules"], map[string]string{"ruleId": "rule_id", "category": "category", "description": "description", "hits": "hits"})
	if err != nil {
		return nil, err
	}
	paths, err := wafRows(data["paths"], map[string]string{"path": "path", "hits": "hits"})
	if err != nil {
		return nil, err
	}
	countries, err := wafRows(data["countries"], map[string]string{"country": "country", "hits": "hits"})
	if err != nil {
		return nil, err
	}
	var ruleset interface{}
	if v, ok := s["ruleset"].(string); ok && v != "" {
		ruleset = v
	}
	return map[string]interface{}{
		"ruleset":        ruleset,
		"period_minutes": minutes,
		"evaluated":      s["evaluated"],
		"flagged":        s["flagged"],
		"would_block":    s["wouldBlock"],
		"blocked":        s["blocked"],
		"skipped":        s["skipped"],
		"top_rules":      rules,
		"top_paths":      paths,
		"top_countries":  countries,
		"notes":          s["notes"],
	}, nil
}

func shapeCDNWAFEvents(data map[string]json.RawMessage) (map[string]interface{}, error) {
	rows, err := decodeRows(data["cdnWafEvents"])
	if err != nil {
		return nil, err
	}
	events := make([]interface{}, 0, len(rows))
	visible := len(rows) == 0
	for _, r := range rows {
		if r["clientIp"] != nil {
			visible = true
		}
		ms := numInt(r["timestampMs"])
		events = append(events, cdnRow{
			"timestamp":   time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z"),
			"score":       r["score"],
			"would_block": r["wouldBlock"],
			"rule_ids":    r["ruleIds"],
			"ruleset":     r["ruleset"],
			"host":        r["host"],
			"method":      r["method"],
			"path":        r["path"],
			"status":      r["status"],
			"country":     r["country"],
			"asn":         r["asn"],
			"client_ip":   r["clientIp"],
			"request_id":  r["requestId"],
			"pop":         r["pop"],
		})
	}
	return map[string]interface{}{"events": events, "visitor_data_visible": visible}, nil
}
