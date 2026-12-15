package cubepath

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The CDN analytics reports (GetMetrics, TopJa4) and the security analytics are read through the public
// GraphQL API. Each report asks for one root field and turns the answer back into the JSON the REST routes
// gave, so a caller sees the same keys and the same values as before.
//
// What GraphQL does not carry stays out of the JSON: the zone "domain" and the window "from" and "to"
// (only cdnSummary returns its window). The country_name of top-countries is the country code, as the REST
// route answered.

// cdnCall is what a report knows about the request: the zone and the window it echoes.
type cdnCall struct {
	zone     string
	minutes  int
	interval int
}

// cdnReport describes one report: the GraphQL field with its selection and the conversion to the REST JSON.
type cdnReport struct {
	op        string
	field     string
	selection string
	// takes says which optional arguments the field has.
	interval bool
	limit    bool
	filter   bool
	// omit lists the filters the REST route did not take, because they are the report's own breakdown.
	omit    []string
	convert func(call cdnCall, data json.RawMessage) (map[string]interface{}, error)
}

const (
	cdnDefaultMinutes  = 60
	cdnDefaultInterval = 60
)

// Filters a report leaves out because they are its own breakdown (the REST routes dropped them).
var (
	cdnStatusFilters = []string{"status", "status_range"}
	cdnBlockedOmits  = []string{"status", "status_range", "cache_status"}
)

var cdnReports = map[string]*cdnReport{
	CDNMetricSummary: {
		op: "CdnMetricsSummary", field: "cdnSummary", filter: true,
		selection: "totalRequests totalBandwidth cacheHitRate errorRate cacheHits cacheMisses cacheHitBytes cacheMissBytes cacheByteHitRate error4xxRate error5xxRate from to",
		convert:   convertCDNSummary,
	},
	CDNMetricRequests: {
		op: "CdnMetricsRequests", field: "cdnRequests", interval: true, filter: true,
		selection: "ts value",
		convert:   convertCDNTimeSeries(false),
	},
	CDNMetricBandwidth: {
		op: "CdnMetricsBandwidthTime", field: "cdnBandwidth", interval: true, filter: true,
		selection: "ts value",
		convert:   convertCDNTimeSeries(true),
	},
	CDNMetricCache: {
		op: "CdnMetricsCache", field: "cdnCache", interval: true, filter: true,
		selection: "ts cacheStatus requests bytes",
		convert:   convertCDNCache,
	},
	CDNMetricStatusCodes: {
		op: "CdnMetricsStatusCodes", field: "cdnStatusCodes", filter: true, omit: cdnStatusFilters,
		selection: "status2xx status3xx status4xx status5xx blocked",
		convert:   convertCDNStatusCodes,
	},
	CDNMetricStatusSeries: {
		op: "CdnMetricsStatusSeries", field: "cdnStatusSeries", interval: true, filter: true, omit: cdnStatusFilters,
		selection: "ts status2xx status3xx status4xx status5xx blocked",
		convert: convertCDNRows(echoInterval, []string{"ts", "timestamp"},
			[]string{"status2xx", "status_2xx"}, []string{"status3xx", "status_3xx"}, []string{"status4xx", "status_4xx"},
			[]string{"status5xx", "status_5xx"}, []string{"blocked", "blocked"}),
	},
	CDNMetricTopURLs: {
		op: "CdnMetricsTopUrls", field: "cdnTopUrls", limit: true, filter: true,
		selection: "url requests bandwidth",
		convert:   convertCDNRows(echoPeriod, []string{"url", "url"}, []string{"requests", "requests"}, []string{"bandwidth", "bandwidth"}),
	},
	CDNMetricTopCountries: {
		op: "CdnMetricsTopCountries", field: "cdnTopCountries", limit: true, filter: true, omit: []string{"country"},
		selection: "country requests bandwidth",
		convert:   convertCDNTopCountries,
	},
	CDNMetricTopASN: {
		op: "CdnMetricsTopAsn", field: "cdnTopAsns", limit: true, filter: true, omit: []string{"asn"},
		selection: "asn organization requests bandwidth",
		convert: convertCDNRows(echoPeriod, []string{"asn", "asn"}, []string{"organization", "asn_name"},
			[]string{"requests", "requests"}, []string{"bandwidth", "bandwidth"}),
	},
	CDNMetricTopUserAgents: {
		op: "CdnMetricsTopUserAgents", field: "cdnTopUserAgents", limit: true, filter: true,
		selection: "userAgent requests",
		convert:   convertCDNRows(echoPeriod, []string{"userAgent", "user_agent"}, []string{"requests", "requests"}),
	},
	CDNMetricTopJa4: {
		op: "CdnMetricsTopJa4", field: "cdnTopJa4", limit: true, filter: true,
		selection: "ja4 requests userAgent",
		convert: convertCDNRows(echoPeriod, []string{"ja4", "ja4"}, []string{"requests", "requests"},
			[]string{"userAgent", "user_agent_sample"}),
	},
	CDNMetricBlocked: {
		op: "CdnMetricsBlocked", field: "cdnBlocked", filter: true, omit: cdnBlockedOmits,
		selection: "reason requests",
		convert:   convertCDNRows(echoPeriod, []string{"reason", "reason"}, []string{"requests", "requests"}),
	},
	CDNMetricPOPs: {
		op: "CdnMetricsPops", field: "cdnPops", filter: true,
		selection: "pop requests bandwidth cacheHitPct",
		convert: convertCDNRows(echoPeriod, []string{"pop", "pop"}, []string{"requests", "requests"},
			[]string{"bandwidth", "bandwidth"}, []string{"cacheHitPct", "cache_hit_pct"}),
	},
	CDNMetricFileExtensions: {
		op: "CdnMetricsFileExtensions", field: "cdnFileExtensions", limit: true, filter: true,
		selection: "extension requests bandwidth",
		// The REST answer of this report carries only the window and the rows.
		convert: convertCDNRows(echoNothing, []string{"extension", "extension"}, []string{"requests", "requests"},
			[]string{"bandwidth", "bandwidth"}),
	},
	CDNMetricTopIPs: {
		op: "CdnMetricsTopIps", field: "cdnTopIps", limit: true, filter: true,
		selection: "clientIp requests bandwidth blockedRequests country asn organization",
		convert: convertCDNRows(echoPeriod, []string{"clientIp", "client_ip"}, []string{"requests", "requests"},
			[]string{"bandwidth", "bandwidth"}, []string{"blockedRequests", "blocked_requests"},
			[]string{"country", "country_code"}, []string{"asn", "asn"}, []string{"organization", "asn_name"}),
	},
	CDNMetricTopReferers: {
		op: "CdnMetricsTopReferers", field: "cdnTopReferers", limit: true, filter: true,
		selection: "referer requests bandwidth",
		convert: convertCDNRows(echoPeriod, []string{"referer", "referer_host"}, []string{"requests", "requests"},
			[]string{"bandwidth", "bandwidth"}),
	},
	CDNMetricTopCachedURLs: {
		op: "CdnMetricsTopCachedUrls", field: "cdnTopCachedUrls", limit: true, filter: true, omit: []string{"cache_status"},
		selection: "url requests bandwidth totalRequests hitRate",
		convert: convertCDNRows(echoPeriod, []string{"url", "url"}, []string{"requests", "requests"},
			[]string{"bandwidth", "bandwidth"}, []string{"totalRequests", "total_requests"}, []string{"hitRate", "hit_rate"}),
	},
	CDNMetricTopUncachedURLs: {
		op: "CdnMetricsTopUncachedUrls", field: "cdnTopUncachedUrls", limit: true, filter: true, omit: []string{"cache_status"},
		selection: "url requests bandwidth totalRequests hitRate",
		convert: convertCDNRows(echoPeriod, []string{"url", "url"}, []string{"requests", "requests"},
			[]string{"bandwidth", "bandwidth"}, []string{"totalRequests", "total_requests"}, []string{"hitRate", "hit_rate"}),
	},
	CDNMetricLatency: {
		op: "CdnMetricsLatency", field: "cdnLatency", filter: true,
		selection: "total { samples p50 p95 p99 } hit { samples p50 p95 p99 } miss { samples p50 p95 p99 }",
		convert:   convertCDNLatency,
	},
	CDNMetricLatencyTimeseries: {
		op: "CdnMetricsLatencyTimeseries", field: "cdnLatencySeries", interval: true, filter: true,
		selection: "ts samples p50 p95 p99",
		convert:   convertCDNLatencySeries,
	},
	CDNMetricOrigin: {
		op: "CdnMetricsOrigin", field: "cdnOriginSummary",
		selection: "originRequests answered failed status2xx status3xx status4xx status5xx bytesRead p50Ms p95Ms p99Ms totalP95Ms edgeIncluded edgeRequests edgeBytes",
		convert:   convertCDNOrigin,
	},
	CDNMetricOriginServers: {
		op: "CdnMetricsOriginServers", field: "cdnOriginServers", limit: true,
		selection: "server originRequests answered failed status4xx status5xx bytesRead p50Ms p95Ms totalP95Ms lastSeenMs",
		convert:   convertCDNOriginServers,
	},
	CDNMetricOriginTimeseries: {
		op: "CdnMetricsOriginTimeseries", field: "cdnOriginSeries", interval: true,
		selection: "ts originRequests answered failed status5xx p50Ms p95Ms p99Ms",
		convert:   convertCDNOriginSeries,
	},
}

// Metric types of the reports that have no constant among the original ones (they are the REST route names).
const (
	CDNMetricTopIPs            = "top-ips"
	CDNMetricTopReferers       = "top-referers"
	CDNMetricTopCachedURLs     = "top-cached-urls"
	CDNMetricTopUncachedURLs   = "top-uncached-urls"
	CDNMetricStatusSeries      = "status-series"
	CDNMetricLatency           = "latency"
	CDNMetricLatencyTimeseries = "latency-timeseries"
	CDNMetricOrigin            = "origin"
	CDNMetricOriginServers     = "origin-servers"
	CDNMetricOriginTimeseries  = "origin-timeseries"
)

// cdnQuery builds the query and variables of a report for the given parameters.
func cdnQuery(r *cdnReport, zoneUUID string, p *CDNMetricsParams) (string, map[string]interface{}, cdnCall, error) {
	call := cdnCall{zone: zoneUUID, minutes: cdnDefaultMinutes, interval: cdnDefaultInterval}
	vars := map[string]interface{}{"zoneUuid": zoneUUID}
	decl := []string{"$zoneUuid: ID!"}
	args := []string{"zoneUuid: $zoneUuid"}
	if p != nil && p.Minutes > 0 {
		call.minutes = p.Minutes
	}
	vars["minutes"] = call.minutes
	decl = append(decl, "$minutes: Int!")
	args = append(args, "minutes: $minutes")
	if p != nil && r.interval && p.IntervalSeconds > 0 {
		call.interval = p.IntervalSeconds
		vars["intervalSeconds"] = p.IntervalSeconds
		decl = append(decl, "$intervalSeconds: Int!")
		args = append(args, "intervalSeconds: $intervalSeconds")
	}
	if p != nil && r.limit && p.Limit > 0 {
		vars["limit"] = p.Limit
		decl = append(decl, "$limit: Int!")
		args = append(args, "limit: $limit")
	}
	if p != nil && r.filter {
		f, err := cdnFilter(p, r.omit)
		if err != nil {
			return "", nil, call, err
		}
		if len(f) > 0 {
			vars["filter"] = f
			decl = append(decl, "$filter: CdnFilter")
			args = append(args, "filter: $filter")
		}
	}
	q := fmt.Sprintf("query %s(%s) { %s(%s) { %s } }", r.op, strings.Join(decl, ", "), r.field, strings.Join(args, ", "), r.selection)
	return q, vars, call, nil
}

func badParam(format string, a ...interface{}) error {
	return &APIError{StatusCode: http.StatusBadRequest, Message: http.StatusText(http.StatusBadRequest), Detail: fmt.Sprintf(format, a...)}
}

// cdnFilter turns the filters of CDNMetricsParams into the CdnFilter input. Status wins over StatusRange.
// The names in omit are the REST parameter names the report does not take.
func cdnFilter(p *CDNMetricsParams, omit []string) (map[string]interface{}, error) {
	f := map[string]interface{}{}
	skip := func(name string) bool {
		for _, o := range omit {
			if o == name {
				return true
			}
		}
		return false
	}
	if p.Country != "" && !skip("country") {
		var out []string
		for _, c := range strings.Split(p.Country, ",") {
			if c = strings.ToUpper(strings.TrimSpace(c)); c != "" {
				out = append(out, c)
			}
		}
		if len(out) > 0 {
			f["countries"] = out
		}
	}
	intList := func(name, s string) ([]int, error) {
		var out []int
		for _, part := range strings.Split(s, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			n, err := strconv.Atoi(part)
			if err != nil {
				return nil, badParam("%s: %q is not an integer", name, part)
			}
			out = append(out, n)
		}
		return out, nil
	}
	if p.ASN != "" && !skip("asn") {
		asns, err := intList("asn", p.ASN)
		if err != nil {
			return nil, err
		}
		if len(asns) > 0 {
			f["asns"] = asns
		}
	}
	if p.Status != "" && !skip("status") {
		st, err := intList("status", p.Status)
		if err != nil {
			return nil, err
		}
		if len(st) > 0 {
			f["statuses"] = st
		}
	} else if p.StatusRange != "" && !skip("status_range") {
		r := strings.ToLower(strings.TrimSpace(p.StatusRange))
		if len(r) != 3 || r[1:] != "xx" || r[0] < '1' || r[0] > '5' {
			return nil, badParam("status_range: %q is not one of 1xx to 5xx", p.StatusRange)
		}
		lo := int(r[0]-'0') * 100
		f["statusRange"] = map[string]int{"min": lo, "max": lo + 100}
	}
	if p.CacheStatus != "" && !skip("cache_status") {
		f["cacheStatus"] = strings.ToUpper(p.CacheStatus)
	}
	if p.DeviceType != "" {
		f["deviceType"] = strings.ToUpper(p.DeviceType)
	}
	if p.PathPrefix != "" {
		f["pathPrefix"] = p.PathPrefix
	}
	return f, nil
}

// runCDNReport runs one report and returns its REST-shaped JSON.
func (c *Client) runCDNReport(ctx context.Context, metricType, zoneUUID string, p *CDNMetricsParams) (json.RawMessage, error) {
	if metricType == CDNMetricWAF || metricType == CDNMetricWAFEvents {
		return c.runCDNWAF(ctx, metricType, zoneUUID, p)
	}
	r, ok := cdnReports[metricType]
	if !ok {
		return nil, badParam("unknown CDN metric %q", metricType)
	}
	query, vars, call, err := cdnQuery(r, zoneUUID, p)
	if err != nil {
		return nil, err
	}
	var data map[string]json.RawMessage
	if err := c.graphQL(ctx, query, vars, &data); err != nil {
		return nil, err
	}
	field := data[r.field]
	if len(field) == 0 || string(field) == "null" {
		return nil, &APIError{StatusCode: http.StatusNotFound, Message: http.StatusText(http.StatusNotFound), Detail: "CDN zone not found"}
	}
	out, err := r.convert(call, field)
	if err != nil {
		return nil, err
	}
	return json.Marshal(out)
}

// decode helpers: numbers are kept as written (json.Number) so counters stay integers.

type cdnRow = map[string]interface{}

func decodeJSON(raw json.RawMessage, v interface{}) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("failed to unmarshal GraphQL data: %w", err)
	}
	return nil
}

func decodeRows(raw json.RawMessage) ([]cdnRow, error) {
	rows := []cdnRow{}
	if err := decodeJSON(raw, &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []cdnRow{}
	}
	return rows, nil
}

func decodeRow(raw json.RawMessage) (cdnRow, error) {
	row := cdnRow{}
	if err := decodeJSON(raw, &row); err != nil {
		return nil, err
	}
	return row, nil
}

func numInt(v interface{}) int64 {
	switch n := v.(type) {
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i
		}
		if f, err := n.Float64(); err == nil {
			return int64(f)
		}
	case float64:
		return int64(n)
	}
	return 0
}

// round is Python's round(f, places), the rounding of the REST routes: the exact binary value of f rounded to
// places decimals, a tie to even. math.Round(f*100)/100 is not the same: 2.675 (2.67499... in binary) is 2.67 in
// REST and 2.68 there.
func round(f float64, places int) float64 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return f
	}
	r, err := strconv.ParseFloat(strconv.FormatFloat(f, 'f', places, 64), 64)
	if err != nil {
		return f
	}
	return r
}

// roundNum rounds a number of the GraphQL answer to places decimals; anything that is not a number is kept.
func roundNum(v interface{}, places int) interface{} {
	switch n := v.(type) {
	case json.Number:
		if f, err := n.Float64(); err == nil {
			return round(f, places)
		}
	case float64:
		return round(n, places)
	}
	return v
}

// ratePct is a/b in percent rounded to two decimals, 0 with nothing to divide by.
func ratePct(a, b float64) float64 {
	if b <= 0 {
		return 0
	}
	return round(a/b*100, 2)
}

// restBucket is the "YYYY-MM-DD HH:MM:SS" UTC text REST gave for the start of a bucket.
func restBucket(v interface{}) string {
	return time.Unix(numInt(v), 0).UTC().Format("2006-01-02 15:04:05")
}

func restRFC3339(v interface{}) string {
	return time.Unix(numInt(v), 0).UTC().Format(time.RFC3339)
}

// cdnEcho is what the REST answer of a report repeats of the request (the response model of each route).
type cdnEcho int

const (
	// echoNothing: only the figures (file-extensions).
	echoNothing cdnEcho = iota
	// echoPeriod: zone_uuid and period_minutes (the totals and the lists).
	echoPeriod
	// echoInterval: zone_uuid and interval_seconds, no period_minutes (requests, bandwidth, status-series and
	// origin-timeseries).
	echoInterval
	// echoPeriodInterval: zone_uuid, period_minutes and interval_seconds (latency-timeseries).
	echoPeriodInterval
)

// envelope is the echo REST had of the request: the zone, the period and the bucket size, as e says.
func (c cdnCall) envelope(e cdnEcho) map[string]interface{} {
	out := map[string]interface{}{}
	if e == echoNothing {
		return out
	}
	out["zone_uuid"] = c.zone
	if e == echoPeriod || e == echoPeriodInterval {
		out["period_minutes"] = c.minutes
	}
	if e == echoInterval || e == echoPeriodInterval {
		out["interval_seconds"] = c.interval
	}
	return out
}

// convertCDNRows maps the rows of a list or a series: pairs of (GraphQL key, REST key). A "ts" key becomes the
// bucket text. echo says what goes next to "data".
func convertCDNRows(echo cdnEcho, pairs ...[]string) func(cdnCall, json.RawMessage) (map[string]interface{}, error) {
	return func(call cdnCall, raw json.RawMessage) (map[string]interface{}, error) {
		rows, err := decodeRows(raw)
		if err != nil {
			return nil, err
		}
		data := make([]cdnRow, 0, len(rows))
		for _, row := range rows {
			o := cdnRow{}
			for _, p := range pairs {
				if p[0] == "ts" {
					o[p[1]] = restBucket(row["ts"])
				} else {
					o[p[1]] = row[p[0]]
				}
			}
			data = append(data, o)
		}
		out := call.envelope(echo)
		out["data"] = data
		return out, nil
	}
}

func convertCDNTimeSeries(bandwidth bool) func(cdnCall, json.RawMessage) (map[string]interface{}, error) {
	rows := convertCDNRows(echoInterval, []string{"ts", "timestamp"}, []string{"value", "value"})
	return func(call cdnCall, raw json.RawMessage) (map[string]interface{}, error) {
		out, err := rows(call, raw)
		if err == nil && bandwidth {
			out["group_by"] = "time"
		}
		return out, err
	}
}

func convertCDNTopCountries(call cdnCall, raw json.RawMessage) (map[string]interface{}, error) {
	rows, err := decodeRows(raw)
	if err != nil {
		return nil, err
	}
	data := make([]cdnRow, 0, len(rows))
	for _, r := range rows {
		// The REST route answered the code in both keys.
		data = append(data, cdnRow{"country_code": r["country"], "country_name": r["country"], "requests": r["requests"], "bandwidth": r["bandwidth"]})
	}
	out := call.envelope(echoPeriod)
	out["data"] = data
	return out, nil
}

func convertCDNStatusCodes(call cdnCall, raw json.RawMessage) (map[string]interface{}, error) {
	row, err := decodeRow(raw)
	if err != nil {
		return nil, err
	}
	out := call.envelope(echoPeriod)
	for _, k := range []string{"2", "3", "4", "5"} {
		out["status_"+k+"xx"] = row["status"+k+"xx"]
	}
	out["blocked"] = row["blocked"]
	return out, nil
}

func convertCDNSummary(call cdnCall, raw json.RawMessage) (map[string]interface{}, error) {
	row, err := decodeRow(raw)
	if err != nil {
		return nil, err
	}
	out := call.envelope(echoPeriod)
	out["from"] = restRFC3339(row["from"])
	out["to"] = restRFC3339(row["to"])
	for _, p := range [][2]string{
		{"totalRequests", "total_requests"}, {"totalBandwidth", "total_bandwidth"}, {"cacheHitRate", "cache_hit_rate"},
		{"errorRate", "error_rate"}, {"cacheHits", "cache_hits"}, {"cacheMisses", "cache_misses"},
		{"cacheHitBytes", "cache_hit_bytes"}, {"cacheMissBytes", "cache_miss_bytes"},
		{"cacheByteHitRate", "cache_byte_hit_rate"}, {"error4xxRate", "error_4xx_rate"}, {"error5xxRate", "error_5xx_rate"},
	} {
		out[p[1]] = row[p[0]]
	}
	// The SDK does not ask for the period before (compare), and without it the REST route answered null in both.
	out["previous"], out["delta"] = nil, nil
	return out, nil
}

// convertCDNCache folds the (bucket, cache status) rows into one point per bucket with the totals. As the REST route,
// only HIT and MISS count: another status (empty for a blocked or challenged request, CLUSTER, ALWAYS-ONLINE...) is
// neither, and a bucket that has only those is not a point of the answer.
func convertCDNCache(_ cdnCall, raw json.RawMessage) (map[string]interface{}, error) {
	rows, err := decodeRows(raw)
	if err != nil {
		return nil, err
	}
	type point struct{ hits, misses, hitBytes, missBytes int64 }
	byTS := map[int64]*point{}
	var order []int64
	var hits, misses, hitBytes, missBytes int64
	for _, r := range rows {
		status := r["cacheStatus"]
		if status != "HIT" && status != "MISS" {
			continue
		}
		ts := numInt(r["ts"])
		p := byTS[ts]
		if p == nil {
			p = &point{}
			byTS[ts] = p
			order = append(order, ts)
		}
		req, by := numInt(r["requests"]), numInt(r["bytes"])
		switch status {
		case "HIT":
			p.hits += req
			p.hitBytes += by
			hits += req
			hitBytes += by
		case "MISS":
			p.misses += req
			p.missBytes += by
			misses += req
			missBytes += by
		}
	}
	sort.Slice(order, func(i, j int) bool { return order[i] < order[j] })
	data := make([]cdnRow, 0, len(order))
	for _, ts := range order {
		p := byTS[ts]
		data = append(data, cdnRow{
			"timestamp": restBucket(json.Number(strconv.FormatInt(ts, 10))),
			"hits":      p.hits, "misses": p.misses, "hit_bytes": p.hitBytes, "miss_bytes": p.missBytes,
		})
	}
	return map[string]interface{}{
		"hits": hits, "misses": misses, "hit_rate": ratePct(float64(hits), float64(hits+misses)),
		"hit_bytes": hitBytes, "miss_bytes": missBytes,
		"byte_hit_rate": ratePct(float64(hitBytes), float64(hitBytes+missBytes)),
		"data":          data,
	}, nil
}

// latencyStats is a group of time-to-first-byte percentiles as the REST route gave it: in ms rounded to two
// decimals, and null with no sample (GraphQL answers 0 there, and 0 ms would be a lie).
func latencyStats(g cdnRow) cdnRow {
	o := cdnRow{"samples": g["samples"], "p50_ms": nil, "p95_ms": nil, "p99_ms": nil}
	if numInt(g["samples"]) > 0 {
		o["p50_ms"], o["p95_ms"], o["p99_ms"] = roundNum(g["p50"], 2), roundNum(g["p95"], 2), roundNum(g["p99"], 2)
	}
	return o
}

func convertCDNLatency(call cdnCall, raw json.RawMessage) (map[string]interface{}, error) {
	var groups map[string]cdnRow
	if err := decodeJSON(raw, &groups); err != nil {
		return nil, err
	}
	ttfb := map[string]interface{}{}
	for _, k := range []string{"total", "hit", "miss"} {
		ttfb[k] = latencyStats(groups[k])
	}
	out := call.envelope(echoPeriod)
	out["ttfb"] = ttfb
	return out, nil
}

func convertCDNLatencySeries(call cdnCall, raw json.RawMessage) (map[string]interface{}, error) {
	rows, err := decodeRows(raw)
	if err != nil {
		return nil, err
	}
	data := make([]cdnRow, 0, len(rows))
	for _, r := range rows {
		o := latencyStats(r)
		o["timestamp"] = restBucket(r["ts"])
		data = append(data, o)
	}
	out := call.envelope(echoPeriodInterval)
	out["data"] = data
	return out, nil
}

// offload is the share of the edge's figure the origin was spared, in percent with one decimal.
func offload(origin, edge int64) interface{} {
	if edge == 0 {
		return nil
	}
	return round(math.Min(math.Max(100-float64(origin)*100/float64(edge), 0), 100), 1)
}

// originMs is a latency in ms rounded to two decimals; nil when no attempt got an answer, as REST returned it
// (GraphQL answers 0 there, and 0 ms would be a lie).
func originMs(row cdnRow, key string) interface{} {
	if numInt(row["answered"]) == 0 {
		return nil
	}
	return roundNum(row[key], 2)
}

func convertCDNOrigin(call cdnCall, raw json.RawMessage) (map[string]interface{}, error) {
	row, err := decodeRow(raw)
	if err != nil {
		return nil, err
	}
	requests, failed, s5xx := numInt(row["originRequests"]), numInt(row["failed"]), numInt(row["status5xx"])
	errorRate := 0.0
	if requests > 0 {
		errorRate = round(float64(failed+s5xx)*100/float64(requests), 2)
	}
	out := call.envelope(echoPeriod)
	for _, p := range [][2]string{
		{"originRequests", "origin_requests"}, {"answered", "answered"}, {"failed", "failed"}, {"status2xx", "status_2xx"},
		{"status3xx", "status_3xx"}, {"status4xx", "status_4xx"}, {"status5xx", "status_5xx"}, {"bytesRead", "bytes_from_origin"},
	} {
		out[p[1]] = row[p[0]]
	}
	for _, p := range [][2]string{
		{"p50Ms", "response_time_p50_ms"}, {"p95Ms", "response_time_p95_ms"}, {"p99Ms", "response_time_p99_ms"},
		{"totalP95Ms", "total_time_p95_ms"},
	} {
		out[p[1]] = originMs(row, p[0])
	}
	out["error_rate"] = errorRate
	out["edge_requests"], out["edge_bytes_sent"] = nil, nil
	out["offload_requests_pct"], out["offload_bytes_pct"] = nil, nil
	if included, _ := row["edgeIncluded"].(bool); included {
		out["edge_requests"], out["edge_bytes_sent"] = row["edgeRequests"], row["edgeBytes"]
		out["offload_requests_pct"] = offload(requests, numInt(row["edgeRequests"]))
		out["offload_bytes_pct"] = offload(numInt(row["bytesRead"]), numInt(row["edgeBytes"]))
	}
	return out, nil
}

// isoSeconds is a Unix-ms instant as REST wrote it, without milliseconds; nil when there is none.
func isoSeconds(ms int64) interface{} {
	if ms == 0 {
		return nil
	}
	return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05Z")
}

// convertCDNOriginServers adds the share and error rate the REST route computed. The origin name, health and
// priority REST joined from the zone settings are null: GraphQL does not carry them.
func convertCDNOriginServers(call cdnCall, raw json.RawMessage) (map[string]interface{}, error) {
	rows, err := decodeRows(raw)
	if err != nil {
		return nil, err
	}
	var total int64
	for _, r := range rows {
		total += numInt(r["originRequests"])
	}
	data := make([]cdnRow, 0, len(rows))
	for _, r := range rows {
		requests := numInt(r["originRequests"])
		share, errRate := 0.0, 0.0
		if total > 0 {
			share = round(float64(requests)*100/float64(total), 1)
		}
		if requests > 0 {
			errRate = round(float64(numInt(r["failed"])+numInt(r["status5xx"]))*100/float64(requests), 2)
		}
		data = append(data, cdnRow{
			"server": r["server"], "origin_uuid": nil, "origin_name": nil, "enabled": nil, "is_backup": nil,
			"priority": nil, "weight": nil, "health_status": nil, "health_detail": nil, "health_changed_at": nil,
			"origin_requests": r["originRequests"], "share_pct": share, "failed": r["failed"],
			"status_4xx": r["status4xx"], "status_5xx": r["status5xx"], "error_rate": errRate,
			"bytes_from_origin": r["bytesRead"], "response_time_p50_ms": originMs(r, "p50Ms"), "response_time_p95_ms": originMs(r, "p95Ms"),
			"total_time_p95_ms": originMs(r, "totalP95Ms"), "last_seen": isoSeconds(numInt(r["lastSeenMs"])),
		})
	}
	out := call.envelope(echoPeriod)
	out["data"] = data
	return out, nil
}

func convertCDNOriginSeries(call cdnCall, raw json.RawMessage) (map[string]interface{}, error) {
	rows, err := decodeRows(raw)
	if err != nil {
		return nil, err
	}
	data := make([]cdnRow, 0, len(rows))
	for _, r := range rows {
		data = append(data, cdnRow{
			"timestamp": restBucket(r["ts"]), "origin_requests": r["originRequests"], "failed": r["failed"],
			"status_5xx": r["status5xx"], "response_time_p50_ms": originMs(r, "p50Ms"), "response_time_p95_ms": originMs(r, "p95Ms"),
			"response_time_p99_ms": originMs(r, "p99Ms"),
		})
	}
	// The REST route echoed the zone and the bucket size only.
	out := call.envelope(echoInterval)
	out["data"] = data
	return out, nil
}
