package cubepath

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// The figures of these tests come from the live comparison of 2026-12-15 between GetMetrics and the REST routes
// it replaces, on a test zone (its uuid is replaced here). The GraphQL answer is what the SDK read; the expected
// output is the REST answer minus domain, from and to, which GraphQL does not carry (the summary has its window).

const parityZone = "3f0c9b1e-5a6d-4c7e-9f21-0a1b2c3d4e5f"

func parityMetrics(t *testing.T, gql, metric string, p *CDNMetricsParams) json.RawMessage {
	t.Helper()
	_, c := newFakeAPI(t, constGraphQL(gql))
	raw, err := c.CDN.GetMetrics(context.Background(), parityZone, metric, p)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// REST rounds the time-to-first-byte percentiles to two decimals; GraphQL gives three.
func TestCDNLatencyPercentilesAreRoundedLikeREST(t *testing.T) {
	raw := parityMetrics(t, `{"data":{"cdnLatency":{`+
		`"total":{"samples":76,"p50":26.512,"p95":129.804,"p99":167},`+
		`"hit":{"samples":14,"p50":0.483,"p95":0.628,"p99":0.628},`+
		`"miss":{"samples":62,"p50":46.585,"p95":129.804,"p99":167}}}}`, CDNMetricLatency, &CDNMetricsParams{Minutes: 1440})
	assertJSONEqual(t, "latency", raw, `{"zone_uuid":"`+parityZone+`","period_minutes":1440,"ttfb":{`+
		`"total":{"samples":76,"p50_ms":26.51,"p95_ms":129.8,"p99_ms":167.0},`+
		`"hit":{"samples":14,"p50_ms":0.48,"p95_ms":0.63,"p99_ms":0.63},`+
		`"miss":{"samples":62,"p50_ms":46.59,"p95_ms":129.8,"p99_ms":167.0}}}`)

	// A tie on the decimal text is rounded as REST (Python round) does it: on the binary value, a true tie to even.
	raw = parityMetrics(t, `{"data":{"cdnLatency":{`+
		`"total":{"samples":3,"p50":2.675,"p95":1.115,"p99":0.125},`+
		`"hit":{"samples":0,"p50":0,"p95":0,"p99":0},`+
		`"miss":{"samples":3,"p50":0.375,"p95":1.005,"p99":0.005}}}}`, CDNMetricLatency, nil)
	assertJSONEqual(t, "latency ties", raw, `{"zone_uuid":"`+parityZone+`","period_minutes":60,"ttfb":{`+
		`"total":{"samples":3,"p50_ms":2.67,"p95_ms":1.11,"p99_ms":0.12},`+
		`"hit":{"samples":0,"p50_ms":null,"p95_ms":null,"p99_ms":null},`+
		`"miss":{"samples":3,"p50_ms":0.38,"p95_ms":1.0,"p99_ms":0.01}}}`)
}

// The points of latency-timeseries are rounded the same way, and a bucket with no sample has null percentiles.
func TestCDNLatencyTimeseriesIsRoundedLikeREST(t *testing.T) {
	raw := parityMetrics(t, `{"data":{"cdnLatencySeries":[`+
		`{"ts":1797242400,"samples":76,"p50":26.512,"p95":129.804,"p99":167}]}}`,
		CDNMetricLatencyTimeseries, &CDNMetricsParams{Minutes: 1440, IntervalSeconds: 3600})
	assertJSONEqual(t, "latency-timeseries", raw, `{"zone_uuid":"`+parityZone+`","period_minutes":1440,"interval_seconds":3600,"data":[`+
		`{"samples":76,"p50_ms":26.51,"p95_ms":129.8,"p99_ms":167.0,"timestamp":"2026-12-14 10:00:00"}]}`)

	raw = parityMetrics(t, `{"data":{"cdnLatencySeries":[{"ts":1797246000,"samples":0,"p50":0,"p95":0,"p99":0}]}}`,
		CDNMetricLatencyTimeseries, &CDNMetricsParams{Minutes: 1440, IntervalSeconds: 3600})
	assertJSONEqual(t, "latency-timeseries without samples", raw, `{"zone_uuid":"`+parityZone+`","period_minutes":1440,"interval_seconds":3600,"data":[`+
		`{"samples":0,"p50_ms":null,"p95_ms":null,"p99_ms":null,"timestamp":"2026-12-14 11:00:00"}]}`)
}

// requests, bandwidth and status-series answer no period_minutes: the response model of the REST route drops it.
func TestCDNSeriesHaveNoPeriodMinutes(t *testing.T) {
	params := &CDNMetricsParams{Minutes: 10080, IntervalSeconds: 3600}
	for _, tc := range []struct {
		metric, gql, want string
	}{
		{
			CDNMetricRequests,
			`{"data":{"cdnRequests":[{"ts":1796817600,"value":0.014444444444444444},{"ts":1796911200,"value":0.004722222222222222},{"ts":1796925600,"value":0.007222222222222222}]}}`,
			`{"zone_uuid":"` + parityZone + `","interval_seconds":3600,"data":[` +
				`{"timestamp":"2026-12-09 12:00:00","value":0.014444444444444444},` +
				`{"timestamp":"2026-12-10 14:00:00","value":0.004722222222222222},` +
				`{"timestamp":"2026-12-10 18:00:00","value":0.007222222222222222}]}`,
		},
		{
			CDNMetricBandwidth,
			`{"data":{"cdnBandwidth":[{"ts":1796817600,"value":83.57083333333334},{"ts":1796911200,"value":21.33138888888889},{"ts":1796925600,"value":22.118333333333332}]}}`,
			`{"zone_uuid":"` + parityZone + `","interval_seconds":3600,"group_by":"time","data":[` +
				`{"timestamp":"2026-12-09 12:00:00","value":83.57083333333334},` +
				`{"timestamp":"2026-12-10 14:00:00","value":21.33138888888889},` +
				`{"timestamp":"2026-12-10 18:00:00","value":22.118333333333332}]}`,
		},
		{
			CDNMetricStatusSeries,
			`{"data":{"cdnStatusSeries":[` +
				`{"ts":1796817600,"status2xx":14,"status3xx":7,"status4xx":1,"status5xx":2,"blocked":28},` +
				`{"ts":1796911200,"status2xx":10,"status3xx":2,"status4xx":0,"status5xx":0,"blocked":5},` +
				`{"ts":1796925600,"status2xx":17,"status3xx":1,"status4xx":1,"status5xx":2,"blocked":5}]}}`,
			`{"zone_uuid":"` + parityZone + `","interval_seconds":3600,"data":[` +
				`{"timestamp":"2026-12-09 12:00:00","status_2xx":14,"status_3xx":7,"status_4xx":1,"status_5xx":2,"blocked":28},` +
				`{"timestamp":"2026-12-10 14:00:00","status_2xx":10,"status_3xx":2,"status_4xx":0,"status_5xx":0,"blocked":5},` +
				`{"timestamp":"2026-12-10 18:00:00","status_2xx":17,"status_3xx":1,"status_4xx":1,"status_5xx":2,"blocked":5}]}`,
		},
	} {
		t.Run(tc.metric, func(t *testing.T) {
			assertJSONEqual(t, tc.metric, parityMetrics(t, tc.gql, tc.metric, params), tc.want)
		})
	}
}

// The summary has previous and delta, null: the SDK does not ask for the period before, and REST answered null
// without compare.
func TestCDNSummaryHasNullPreviousAndDelta(t *testing.T) {
	raw := parityMetrics(t, `{"data":{"cdnSummary":{"totalRequests":11901,"totalBandwidth":11635502,"cacheHitRate":27.96,`+
		`"errorRate":36.99,"cacheHits":3277,"cacheMisses":8444,"cacheHitBytes":1802350,"cacheMissBytes":8414757,`+
		`"cacheByteHitRate":17.64,"error4xxRate":0.28,"error5xxRate":36.7,"from":1796721548,"to":1797326318}}}`,
		CDNMetricSummary, &CDNMetricsParams{Minutes: 10080})
	assertJSONEqual(t, "summary", raw, `{"from":"2026-12-08T09:19:08Z","to":"2026-12-15T09:18:38Z",`+
		`"zone_uuid":"`+parityZone+`","period_minutes":10080,"total_requests":11901,"total_bandwidth":11635502,`+
		`"cache_hit_rate":27.96,"error_rate":36.99,"cache_hits":3277,"cache_misses":8444,"cache_hit_bytes":1802350,`+
		`"cache_miss_bytes":8414757,"cache_byte_hit_rate":17.64,"error_4xx_rate":0.28,"error_5xx_rate":36.7,`+
		`"previous":null,"delta":null}`)
}

// cache counts HIT and MISS only, as REST did: a request with another cache status (empty for a blocked or challenged
// request, CLUSTER, ALWAYS-ONLINE) is neither, and a bucket that has only those is not a point of the answer.
func TestCDNCacheHasNoPointForABucketWithoutHitOrMiss(t *testing.T) {
	params := &CDNMetricsParams{Minutes: 10080, IntervalSeconds: 3600}

	// The second zone of the smoke: cdnCache had one row, of three requests with no cache status, and REST had no point.
	raw := parityMetrics(t, `{"data":{"cdnCache":[{"ts":1796911200,"cacheStatus":"","requests":3,"bytes":33732}]}}`,
		CDNMetricCache, params)
	assertJSONEqual(t, "cache without HIT or MISS", raw,
		`{"hits":0,"misses":0,"hit_rate":0.0,"hit_bytes":0,"miss_bytes":0,"byte_hit_rate":0.0,"data":[]}`)

	// The first zone with status_range 4xx: REST had these six points and the SDK four more, all zero, for the buckets
	// of 2026-12-10 14:00, 2026-12-11 11:00, 2026-12-11 22:00 and 2026-12-14 10:00. The MISS rows are the REST points;
	// the rows of the other statuses are rebuilt (the smoke kept the REST and SDK answers of this case, not cdnCache's).
	raw = parityMetrics(t, `{"data":{"cdnCache":[`+
		`{"ts":1796817600,"cacheStatus":"MISS","requests":1,"bytes":535},`+
		`{"ts":1796911200,"cacheStatus":"","requests":2,"bytes":1070},`+
		`{"ts":1796925600,"cacheStatus":"MISS","requests":1,"bytes":535},`+
		`{"ts":1796929200,"cacheStatus":"MISS","requests":13,"bytes":6955},`+
		`{"ts":1796929200,"cacheStatus":"","requests":4,"bytes":2140},`+
		`{"ts":1796936400,"cacheStatus":"MISS","requests":12,"bytes":6428},`+
		`{"ts":1796943600,"cacheStatus":"MISS","requests":1,"bytes":535},`+
		`{"ts":1796983200,"cacheStatus":"MISS","requests":5,"bytes":2675},`+
		`{"ts":1796986800,"cacheStatus":"CLUSTER","requests":1,"bytes":535},`+
		`{"ts":1797026400,"cacheStatus":"ALWAYS-ONLINE","requests":1,"bytes":535},`+
		`{"ts":1797242400,"cacheStatus":"","requests":1,"bytes":535}]}}`,
		CDNMetricCache, &CDNMetricsParams{Minutes: 10080, IntervalSeconds: 3600, StatusRange: "4xx"})
	assertJSONEqual(t, "cache 4xx", raw, `{"hits":0,"misses":33,"hit_rate":0.0,"hit_bytes":0,"miss_bytes":17663,"byte_hit_rate":0.0,"data":[`+
		`{"timestamp":"2026-12-09 12:00:00","hits":0,"misses":1,"hit_bytes":0,"miss_bytes":535},`+
		`{"timestamp":"2026-12-10 18:00:00","hits":0,"misses":1,"hit_bytes":0,"miss_bytes":535},`+
		`{"timestamp":"2026-12-10 19:00:00","hits":0,"misses":13,"hit_bytes":0,"miss_bytes":6955},`+
		`{"timestamp":"2026-12-10 21:00:00","hits":0,"misses":12,"hit_bytes":0,"miss_bytes":6428},`+
		`{"timestamp":"2026-12-10 23:00:00","hits":0,"misses":1,"hit_bytes":0,"miss_bytes":535},`+
		`{"timestamp":"2026-12-11 10:00:00","hits":0,"misses":5,"hit_bytes":0,"miss_bytes":2675}]}`)
}

// round is the round(f, places) of Python the REST routes use, not math.Round(f*10^places)/10^places.
func TestRoundIsTheRoundOfREST(t *testing.T) {
	for _, tc := range []struct {
		f      float64
		places int
		want   float64
	}{
		{2.675, 2, 2.67}, {1.115, 2, 1.11}, {0.125, 2, 0.12}, {0.375, 2, 0.38}, {1.005, 2, 1.0}, {0.005, 2, 0.01},
		{46.585, 2, 46.59}, {0.483, 2, 0.48}, {129.804, 2, 129.8}, {167, 2, 167}, {66.66666666666667, 1, 66.7},
		{0.25, 1, 0.2}, {-2.675, 2, -2.67}, {0, 2, 0},
	} {
		if got := round(tc.f, tc.places); got != tc.want {
			t.Errorf("round(%v, %d) = %v, want %v", tc.f, tc.places, got, tc.want)
		}
	}
}

// SecurityAnalytics by rule, by reason and by asn against every row of the live REST answers of 2026-12-15 (a 7-day
// window of the smoke zone, whose uuid is replaced here). What this checks is the SDK side: the fake GraphQL answer is
// built from the REST rows, with displayLabel the REST label and label what the label of GraphQL holds (the key by rule
// and by reason, the organization by asn), so the SDK passes only if it gives displayLabel, not label, as Label, keeps
// the counters and sends one GraphQL request (no rule list). That the server resolves these same labels (bf_js is
// "Bot protection: browser signals", allow_methods stays the key, the readable name of bot_js_score, bot_no_score and
// bot_ja4_mismatch) is the test of cubepath-graphql that reads the same capture: TestDisplayLabelGivesTheLabelsRESTGaveLive
// (internal/cdnread/security_labels_test.go, testdata/rule_labels/live.json).
func TestCDNSecurityAnalyticsLabelsAreTheLabelsOfREST(t *testing.T) {
	for _, tc := range []struct {
		by   string
		rest string // the data of the REST answer, as captured
	}{
		{
			CDNSecurityByRule,
			`[{"key":"bf_js","label":"Bot protection: browser signals","events":6171,"blocked":38,"challenged":0,"monitored":6133,"rate_limited":0},` +
				`{"key":"bf_tool","label":"Bot protection: known scripting tool","events":408,"blocked":26,"challenged":12,"monitored":370,"rate_limited":0},` +
				`{"key":"bf_nojs","label":"Bot protection: no browser signals","events":312,"blocked":0,"challenged":2,"monitored":310,"rate_limited":0},` +
				`{"key":"bf_chr","label":"Bot protection: browser without client hints","events":81,"blocked":9,"challenged":2,"monitored":70,"rate_limited":0},` +
				`{"key":"bf_nav","label":"Bot protection: browser without Accept-Language","events":20,"blocked":20,"challenged":0,"monitored":0,"rate_limited":0},` +
				`{"key":"bf_ja4","label":"Bot protection: browser fingerprint mismatch","events":8,"blocked":0,"challenged":5,"monitored":3,"rate_limited":0},` +
				`{"key":"bf_fake","label":"Bot protection: fake search crawler","events":7,"blocked":3,"challenged":2,"monitored":2,"rate_limited":0},` +
				`{"key":"allow_methods","label":"allow_methods","events":3,"blocked":3,"challenged":0,"monitored":0,"rate_limited":0}]`,
		},
		{
			CDNSecurityByReason,
			`[{"key":"bot_js_score","label":"Browser signals scored low","events":6171,"blocked":38,"challenged":0,"monitored":6133,"rate_limited":0},` +
				`{"key":"bot_tool_ua","label":"bot_tool_ua","events":396,"blocked":26,"challenged":0,"monitored":370,"rate_limited":0},` +
				`{"key":"bot_no_score","label":"No browser signals after several pages","events":310,"blocked":0,"challenged":0,"monitored":310,"rate_limited":0},` +
				`{"key":"bot_no_client_hints","label":"bot_no_client_hints","events":79,"blocked":9,"challenged":0,"monitored":70,"rate_limited":0},` +
				`{"key":"js_challenge","label":"js_challenge","events":23,"blocked":0,"challenged":23,"monitored":0,"rate_limited":0},` +
				`{"key":"bot_no_accept_language","label":"bot_no_accept_language","events":20,"blocked":20,"challenged":0,"monitored":0,"rate_limited":0},` +
				`{"key":"bot_fake_crawler","label":"bot_fake_crawler","events":5,"blocked":3,"challenged":0,"monitored":2,"rate_limited":0},` +
				`{"key":"bot_ja4_mismatch","label":"Browser fingerprint does not match its User-Agent","events":3,"blocked":0,"challenged":0,"monitored":3,"rate_limited":0},` +
				`{"key":"invalid_method","label":"invalid_method","events":3,"blocked":3,"challenged":0,"monitored":0,"rate_limited":0}]`,
		},
		{
			CDNSecurityByASN,
			`[{"key":"26141","label":"CubePath","events":7010,"blocked":99,"challenged":23,"monitored":6888,"rate_limited":0}]`,
		},
	} {
		var restRows []map[string]interface{}
		if err := json.Unmarshal([]byte(tc.rest), &restRows); err != nil {
			t.Fatal(err)
		}
		gqlRows := make([]map[string]interface{}, 0, len(restRows))
		for _, r := range restRows {
			label := r["key"] // what cdnSecurityTop gives as label by rule and by reason
			if tc.by == CDNSecurityByASN {
				label = r["label"] // the organization
			}
			gqlRows = append(gqlRows, map[string]interface{}{
				"key": r["key"], "label": label, "displayLabel": r["label"], "events": r["events"], "blocked": r["blocked"],
				"challenged": r["challenged"], "monitored": r["monitored"], "rateLimited": r["rate_limited"],
			})
		}
		gql, _ := json.Marshal(map[string]interface{}{"data": map[string]interface{}{"cdnSecurityTop": gqlRows}})
		api, c := newFakeAPI(t, constGraphQL(string(gql)))
		got, err := c.CDN.SecurityAnalytics(context.Background(), parityZone, tc.by, &CDNSecurityAnalyticsParams{Minutes: 10080, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		assertJSONEqual(t, "security-analytics "+tc.by, got, `{"zone_uuid":"`+parityZone+`","domain":"","period_minutes":10080,`+
			`"by":"`+tc.by+`","retention_days":30,"visitor_data_visible":false,"data":`+tc.rest+`}`)
		if len(api.requests) != 1 || api.requests[0].Path != "/graphql" {
			t.Errorf("%s: want one GraphQL request, got %+v", tc.by, api.requests)
		}
	}
}

// SecurityAnalytics has no Domain, where REST gave the domain of the zone: GraphQL does not return it. The README and
// the comment of CDNSecurityTopResponse say so, as they do for GetMetrics and TopJa4.
func TestSecurityAnalyticsWithoutDomainIsDocumented(t *testing.T) {
	_, c := newFakeAPI(t, constGraphQL(`{"data":{"cdnSecurityTop":[{"key":"26141","label":"CubePath","displayLabel":"CubePath",`+
		`"events":1,"blocked":1,"challenged":0,"monitored":0,"rateLimited":0}]}}`))
	got, err := c.CDN.SecurityAnalytics(context.Background(), parityZone, CDNSecurityByASN, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Domain != "" {
		t.Fatalf("Domain %q: GraphQL does not give it, so the docs below are wrong", got.Domain)
	}

	b, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	documented := false
	for _, sentence := range strings.Split(string(b), ". ") {
		if strings.Contains(sentence, "no `Domain`") && strings.Contains(sentence, "`CDN.TopJa4`") &&
			strings.Contains(sentence, "`CDN.SecurityAnalytics`") {
			documented = true
		}
	}
	if !documented {
		t.Error("README.md does not say that CDN.SecurityAnalytics, like CDN.TopJa4, has no Domain")
	}

	f, err := parser.ParseFile(token.NewFileSet(), "cdn.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	var doc string
	ast.Inspect(f, func(n ast.Node) bool {
		if g, ok := n.(*ast.GenDecl); ok && len(g.Specs) == 1 {
			if s, ok := g.Specs[0].(*ast.TypeSpec); ok && s.Name.Name == "CDNSecurityTopResponse" {
				doc = g.Doc.Text()
			}
		}
		return true
	})
	if !strings.Contains(doc, "Domain is empty") {
		t.Errorf("the comment of CDNSecurityTopResponse does not say that Domain is empty: %q", doc)
	}
}

// The REST routes of cache, top-cached-urls and top-uncached-urls refused with a 400 (cdn_cache_limit:analytics_days) a
// window that reached back further than the cache analytics days of the zone (CacheLimits.AnalyticsDays, check_cache_window
// in cubepath-api). The GraphQL fields that replace them do not check it, and GetMetrics does not read the zone to check it
// itself: the whole window comes back in one GraphQL request. The README and the comment of GetMetrics say so.
func TestCDNCacheAnalyticsDaysIsNotAppliedAndIsDocumented(t *testing.T) {
	for metric, field := range map[string]string{
		CDNMetricCache:           "cdnCache",
		CDNMetricTopCachedURLs:   "cdnTopCachedUrls",
		CDNMetricTopUncachedURLs: "cdnTopUncachedUrls",
	} {
		api, c := newFakeAPI(t, constGraphQL(`{"data":{"`+field+`":[]}}`))
		if _, err := c.CDN.GetMetrics(context.Background(), parityZone, metric, &CDNMetricsParams{Minutes: 30 * 1440}); err != nil {
			t.Fatalf("%s: %v", metric, err)
		}
		if len(api.requests) != 1 || api.requests[0].Path != "/graphql" {
			t.Fatalf("%s: want one GraphQL request and no zone read, got %+v; the docs below are wrong", metric, api.requests)
		}
	}

	b, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	documented := false
	for _, sentence := range strings.Split(string(b), ". ") {
		if strings.Contains(sentence, "`cache`") && strings.Contains(sentence, "`top-cached-urls`") &&
			strings.Contains(sentence, "`top-uncached-urls`") && strings.Contains(sentence, "`CacheLimits.AnalyticsDays`") &&
			strings.Contains(sentence, "`cdn_cache_limit:analytics_days`") {
			documented = true
		}
	}
	if !documented {
		t.Error("README.md does not say that GetMetrics cache, top-cached-urls and top-uncached-urls do not apply the cache analytics days of the zone")
	}

	f, err := parser.ParseFile(token.NewFileSet(), "cdn.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	var doc string
	ast.Inspect(f, func(n ast.Node) bool {
		if m, ok := n.(*ast.Field); ok && len(m.Names) == 1 && m.Names[0].Name == "GetMetrics" {
			doc = m.Doc.Text()
		}
		return true
	})
	if !strings.Contains(doc, "AnalyticsDays") {
		t.Errorf("the comment of CDNService.GetMetrics does not say that the cache reports do not apply AnalyticsDays: %q", doc)
	}
}
