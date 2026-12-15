package cubepath

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func constGraphQL(resp string) func(string, map[string]interface{}) string {
	return func(string, map[string]interface{}) string { return resp }
}

func TestClientHeaderOnRESTAndGraphQL(t *testing.T) {
	api, c := newFakeAPI(t, constGraphQL(`{"data":{"cdnBlocked":[]}}`))
	api.other["GET /projects/"] = `{"projects":[]}`
	c2, _ := NewClient("tok", WithBaseURL(c.baseURL), WithUserAgent("my-tool/1"), WithMaxRetries(0))
	for _, cl := range []*Client{c, c2} {
		if _, err := cl.CDN.GetMetrics(context.Background(), "z1", CDNMetricBlocked, nil); err != nil {
			t.Fatal(err)
		}
		_, _ = cl.Projects.List(context.Background())
	}
	if len(api.requests) != 4 {
		t.Fatalf("%d requests", len(api.requests))
	}
	for _, r := range api.requests {
		if got := r.Header.Get("X-CubePath-Client"); got != "cubepath-go-sdk/"+Version {
			t.Errorf("%s %s: X-CubePath-Client %q", r.Method, r.Path, got)
		}
	}
	if ua := api.requests[2].Header.Get("User-Agent"); ua != "my-tool/1" {
		t.Errorf("a custom User-Agent is kept, got %q", ua)
	}
}

func TestGraphQLErrorsMapToAPIErrors(t *testing.T) {
	for _, tc := range []struct {
		code, reason string
		extra        string
		status       int
		check        func(error) bool
	}{
		{"NOT_FOUND", "zone_not_found", "", 404, IsNotFound},
		{"BAD_USER_INPUT", "range", `,"maxMinutes":1440`, 400, IsBadRequest},
		{"QUERY_TOO_COMPLEX", "response_size", "", 400, IsBadRequest},
		{"RATE_LIMITED", "budget", `,"retryAfterMs":2500`, 429, IsRateLimited},
		{"FORBIDDEN", "visitor_permission", "", 403, nil},
		{"UNAUTHENTICATED", "", "", 401, nil},
		{"METRICS_UNAVAILABLE", "", "", 503, nil},
		{"INTERNAL_ERROR", "", "", 500, nil},
	} {
		t.Run(tc.code+"/"+tc.reason, func(t *testing.T) {
			resp := `{"data":null,"errors":[{"message":"nope","extensions":{"code":"` + tc.code + `","reason":"` + tc.reason + `"` + tc.extra + `}}]}`
			api, c := newFakeAPI(t, constGraphQL(resp))
			_, err := c.CDN.GetMetrics(context.Background(), "z1", CDNMetricRequests, nil)
			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("want an *APIError, got %v", err)
			}
			if apiErr.StatusCode != tc.status || apiErr.Code != tc.code || apiErr.Reason != tc.reason || !strings.Contains(apiErr.Detail, "nope") {
				t.Errorf("got %+v", apiErr)
			}
			if tc.check != nil && !tc.check(err) {
				t.Error("the Is* helper does not match")
			}
			if tc.code == "RATE_LIMITED" && apiErr.RetryAfter != 2500*time.Millisecond {
				t.Errorf("RetryAfter %v", apiErr.RetryAfter)
			}
			// No silent REST fallback: the only request is the GraphQL one.
			if len(api.requests) != 1 || api.requests[0].Path != "/graphql" {
				t.Errorf("requests %+v", api.requests)
			}
		})
	}
}

// A RATE_LIMITED error comes in an HTTP 200, and it is retried as an HTTP 429 is: after its retryAfterMs (the backoff
// without it), up to the max retries, and returned at once when the wait is over 30 seconds.
func TestGraphQLRateLimitedIsRetriedLikeA429(t *testing.T) {
	limited := func(extra string) string {
		return `{"data":null,"errors":[{"message":"Too many requests; try again shortly.","extensions":{"code":"RATE_LIMITED","reason":"budget"` + extra + `}}]}`
	}
	const answered = `{"data":{"cdnBlocked":[{"ts":1797242400,"requests":7}]}}`
	client := func(t *testing.T, maxRetries int, answers ...string) (*fakeAPI, *Client) {
		return newSequenceFakeAPI(t, time.Millisecond, maxRetries, answers...)
	}
	call := func(ctx context.Context, c *Client) (json.RawMessage, error) {
		return c.CDN.GetMetrics(ctx, "z1", CDNMetricBlocked, nil)
	}

	t.Run("retryAfterMs is waited", func(t *testing.T) {
		api, c := client(t, 3, limited(`,"retryAfterMs":300`), answered)
		start := time.Now()
		raw, err := call(context.Background(), c)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), `"requests":7`) {
			t.Errorf("answer %s", raw)
		}
		if n := len(api.graphqlRequests()); n != 2 {
			t.Errorf("%d GraphQL requests, want 2", n)
		}
		if el := time.Since(start); el < 300*time.Millisecond {
			t.Errorf("retried after %v, before the retryAfterMs of 300 ms", el)
		}
	})

	t.Run("without retryAfterMs the backoff", func(t *testing.T) {
		api, c := client(t, 3, limited(""), limited(""), answered)
		if _, err := call(context.Background(), c); err != nil {
			t.Fatal(err)
		}
		if n := len(api.graphqlRequests()); n != 3 {
			t.Errorf("%d GraphQL requests, want 3", n)
		}
	})

	t.Run("no retries left", func(t *testing.T) {
		api, c := client(t, 2, limited(`,"retryAfterMs":1`))
		_, err := call(context.Background(), c)
		var apiErr *APIError
		if !errors.As(err, &apiErr) || !IsRateLimited(err) || apiErr.Code != "RATE_LIMITED" || apiErr.Reason != "budget" ||
			apiErr.RetryAfter != time.Millisecond || strings.Contains(err.Error(), "max retries") {
			t.Errorf("got %v", err)
		}
		if n := len(api.graphqlRequests()); n != 3 {
			t.Errorf("%d GraphQL requests, want 3 (the first and 2 retries)", n)
		}
	})

	t.Run("a wait over 30 s is not retried", func(t *testing.T) {
		api, c := client(t, 3, limited(`,"retryAfterMs":60000`), answered)
		_, err := call(context.Background(), c)
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusTooManyRequests || apiErr.RetryAfter != time.Minute {
			t.Errorf("got %v", err)
		}
		if n := len(api.graphqlRequests()); n != 1 {
			t.Errorf("%d GraphQL requests, want 1", n)
		}
	})

	t.Run("the context ends the wait", func(t *testing.T) {
		api, c := client(t, 3, limited(`,"retryAfterMs":10000`), answered)
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		start := time.Now()
		_, err := call(ctx, c)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("got %v, want context.DeadlineExceeded", err)
		}
		if el := time.Since(start); el > 5*time.Second {
			t.Errorf("waited %v past the deadline", el)
		}
		if n := len(api.graphqlRequests()); n != 1 {
			t.Errorf("%d GraphQL requests, want 1", n)
		}
	})

	// Another error is not retried.
	t.Run("not found", func(t *testing.T) {
		api, c := client(t, 3, `{"data":null,"errors":[{"message":"nope","extensions":{"code":"NOT_FOUND"}}]}`, answered)
		if _, err := call(context.Background(), c); !IsNotFound(err) {
			t.Errorf("got %v", err)
		}
		if n := len(api.graphqlRequests()); n != 1 {
			t.Errorf("%d GraphQL requests, want 1", n)
		}
	})
}

// newSequenceFakeAPI is a fake API whose GraphQL answers are answers in order (the last one again once they run out),
// with a client that retries maxRetries times and waits from waitMin to 5 times it between tries.
func newSequenceFakeAPI(t *testing.T, waitMin time.Duration, maxRetries int, answers ...string) (*fakeAPI, *Client) {
	t.Helper()
	var mu sync.Mutex
	n := 0
	api, fake := newFakeAPI(t, func(string, map[string]interface{}) string {
		mu.Lock()
		defer mu.Unlock()
		i := n
		if i >= len(answers) {
			i = len(answers) - 1
		}
		n++
		return answers[i]
	})
	c, err := NewClient("tok", WithBaseURL(fake.baseURL), WithMaxRetries(maxRetries),
		WithRetryWaitMin(waitMin), WithRetryWaitMax(5*waitMin))
	if err != nil {
		t.Fatal(err)
	}
	return api, c
}

// INTERNAL_ERROR (500) and METRICS_UNAVAILABLE (503) come in an HTTP 200, and they are retried as doRequest retries an
// HTTP 500 or 503: after the backoff, up to the max retries, and then returned as the *APIError. The REST routes these
// reads replace answered the same failure with a 5xx (a failed read of the CDN analytics was a 500), and the SDK retried
// it. No other GraphQL error is retried.
func TestGraphQLServerErrorsAreRetriedLikeA5xx(t *testing.T) {
	failed := func(code string) string {
		return `{"data":null,"errors":[{"message":"CDN analytics are unavailable","extensions":{"code":"` + code + `","reason":"door"}}]}`
	}
	const answered = `{"data":{"cdnBlocked":[{"ts":1797242400,"requests":7}]}}`
	call := func(ctx context.Context, c *Client) (json.RawMessage, error) {
		return c.CDN.GetMetrics(ctx, "z1", CDNMetricBlocked, nil)
	}

	for _, tc := range []struct {
		code   string
		status int
	}{
		{"INTERNAL_ERROR", http.StatusInternalServerError},
		{"METRICS_UNAVAILABLE", http.StatusServiceUnavailable},
	} {
		t.Run(tc.code+"/answered on a retry", func(t *testing.T) {
			api, c := newSequenceFakeAPI(t, time.Millisecond, 3, failed(tc.code), failed(tc.code), answered)
			raw, err := call(context.Background(), c)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), `"requests":7`) {
				t.Errorf("answer %s", raw)
			}
			if n := len(api.graphqlRequests()); n != 3 {
				t.Errorf("%d GraphQL requests, want 3", n)
			}
		})

		t.Run(tc.code+"/no retries left", func(t *testing.T) {
			api, c := newSequenceFakeAPI(t, time.Millisecond, 2, failed(tc.code))
			_, err := call(context.Background(), c)
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.StatusCode != tc.status || !apiErr.IsServerError() || apiErr.Code != tc.code ||
				apiErr.Reason != "door" || apiErr.RetryAfter != 0 || strings.Contains(err.Error(), "max retries") {
				t.Errorf("got %v", err)
			}
			if n := len(api.graphqlRequests()); n != 3 {
				t.Errorf("%d GraphQL requests, want 3 (the first and 2 retries)", n)
			}
			for _, r := range api.requests {
				if r.Path != "/graphql" {
					t.Errorf("no REST fallback: %s %s", r.Method, r.Path)
				}
			}
		})

		t.Run(tc.code+"/without retries", func(t *testing.T) {
			api, c := newSequenceFakeAPI(t, time.Millisecond, 0, failed(tc.code), answered)
			if _, err := call(context.Background(), c); !errors.As(err, new(*APIError)) {
				t.Errorf("got %v", err)
			}
			if n := len(api.graphqlRequests()); n != 1 {
				t.Errorf("%d GraphQL requests, want 1", n)
			}
		})

		t.Run(tc.code+"/the context ends the backoff", func(t *testing.T) {
			api, c := newSequenceFakeAPI(t, 10*time.Second, 3, failed(tc.code), answered)
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			start := time.Now()
			_, err := call(ctx, c)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("got %v, want context.DeadlineExceeded", err)
			}
			if el := time.Since(start); el > 5*time.Second {
				t.Errorf("waited %v past the deadline", el)
			}
			if n := len(api.graphqlRequests()); n != 1 {
				t.Errorf("%d GraphQL requests, want 1", n)
			}
		})
	}

	// The errors of the request itself, as a 4xx of REST, are returned on the first answer.
	for _, code := range []string{"BAD_USER_INPUT", "QUERY_TOO_COMPLEX", "UNAUTHENTICATED", "FORBIDDEN", "NOT_FOUND", "SOMETHING_NEW", ""} {
		t.Run("not retried/"+code, func(t *testing.T) {
			api, c := newSequenceFakeAPI(t, time.Millisecond, 3, failed(code), answered)
			if _, err := call(context.Background(), c); !errors.As(err, new(*APIError)) {
				t.Errorf("got %v", err)
			}
			if n := len(api.graphqlRequests()); n != 1 {
				t.Errorf("%d GraphQL requests, want 1", n)
			}
		})
	}
}

func TestCDNMetricsDefaultsAndArguments(t *testing.T) {
	api, c := newFakeAPI(t, constGraphQL(`{"data":{"cdnTopUrls":[]}}`))
	raw, err := c.CDN.GetMetrics(context.Background(), "z1", CDNMetricTopURLs, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := api.graphqlRequests()[0]
	if !reflect.DeepEqual(r.Vars, map[string]interface{}{"zoneUuid": "z1", "minutes": 60.0}) {
		t.Errorf("default variables %v", r.Vars)
	}
	if strings.Contains(r.Query, "limit") || strings.Contains(r.Query, "filter") || strings.Contains(r.Query, "intervalSeconds") {
		t.Errorf("no optional argument unless set: %s", r.Query)
	}
	assertJSONEqual(t, "defaults", raw, `{"zone_uuid":"z1","period_minutes":60,"data":[]}`)

	// An interval on a report with no interval is not sent, as REST ignored it.
	if _, err := c.CDN.GetMetrics(context.Background(), "z1", CDNMetricTopURLs, &CDNMetricsParams{IntervalSeconds: 600, GroupBy: "region"}); err != nil {
		t.Fatal(err)
	}
	if v := api.graphqlRequests()[1].Vars; v["intervalSeconds"] != nil || len(v) != 2 {
		t.Errorf("variables %v", v)
	}
}

func TestCDNMetricsFilters(t *testing.T) {
	api, c := newFakeAPI(t, constGraphQL(`{"data":{"cdnTopUrls":[]}}`))
	_, err := c.CDN.GetMetrics(context.Background(), "z1", CDNMetricTopURLs, &CDNMetricsParams{
		Country: "es, us", ASN: "64496,64497", Status: "404,500", StatusRange: "2xx", CacheStatus: "hit", DeviceType: "bot", PathPrefix: "/api",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]interface{}{
		"countries": []interface{}{"ES", "US"}, "asns": []interface{}{64496.0, 64497.0}, "statuses": []interface{}{404.0, 500.0},
		"cacheStatus": "HIT", "deviceType": "BOT", "pathPrefix": "/api",
	}
	if got := api.graphqlRequests()[0].Vars["filter"]; !reflect.DeepEqual(got, want) {
		t.Errorf("filter %v, want %v", got, want)
	}
	if _, err := c.CDN.GetMetrics(context.Background(), "z1", CDNMetricTopURLs, &CDNMetricsParams{StatusRange: "5xx"}); err != nil {
		t.Fatal(err)
	}
	if got := api.graphqlRequests()[1].Vars["filter"]; !reflect.DeepEqual(got, map[string]interface{}{"statusRange": map[string]interface{}{"min": 500.0, "max": 600.0}}) {
		t.Errorf("status range %v", got)
	}
	// A filter the report does not take is not sent (the origin reports take none).
	if _, err := c.CDN.GetMetrics(context.Background(), "z1", CDNMetricOrigin, &CDNMetricsParams{Country: "ES"}); err == nil {
		// the fake answers {"data":{"cdnTopUrls":[]}}: the origin field is missing, so a 404
		t.Fatal("expected the missing field to be a 404")
	}
	if v := api.graphqlRequests()[2].Vars; v["filter"] != nil {
		t.Errorf("origin got a filter: %v", v)
	}
}

func TestCDNMetricsInvalidInputNeverReachesTheAPI(t *testing.T) {
	api, c := newFakeAPI(t, constGraphQL(`{"data":{}}`))
	for name, call := range map[string]func() error{
		"unknown metric": func() error { _, err := c.CDN.GetMetrics(context.Background(), "z1", "nope", nil); return err },
		"status range": func() error {
			_, err := c.CDN.GetMetrics(context.Background(), "z1", CDNMetricTopURLs, &CDNMetricsParams{StatusRange: "9xx"})
			return err
		},
		"asn": func() error {
			_, err := c.CDN.GetMetrics(context.Background(), "z1", CDNMetricTopURLs, &CDNMetricsParams{ASN: "abc"})
			return err
		},
		"k8s range": func() error { _, err := c.Kubernetes.GetMetrics(context.Background(), "k", "2h"); return err },
		"ddos interval": func() error {
			_, err := c.DDoSMitigation.GetTrafficStats(context.Background(), &DDoSTrafficStatsRequest{Interval: "2m"})
			return err
		},
	} {
		if err := call(); !IsBadRequest(err) {
			t.Errorf("%s: want a 400 APIError, got %v", name, err)
		}
	}
	if len(api.requests) != 0 {
		t.Errorf("%d requests sent", len(api.requests))
	}
}

func TestCDNMetricsZoneNotFound(t *testing.T) {
	_, c := newFakeAPI(t, constGraphQL(`{"data":{"cdnSummary":null}}`))
	if _, err := c.CDN.GetMetrics(context.Background(), "z1", CDNMetricSummary, nil); !IsNotFound(err) {
		t.Errorf("want a 404, got %v", err)
	}
}

func TestCDNOriginWithoutEdgeAndLatencyWithoutSamples(t *testing.T) {
	_, c := newFakeAPI(t, constGraphQL(`{"data":{"cdnOriginSummary":{"originRequests":0,"answered":0,"failed":0,"status2xx":0,"status3xx":0,"status4xx":0,"status5xx":0,"bytesRead":0,"p50Ms":0,"p95Ms":0,"p99Ms":0,"totalP95Ms":0,"edgeIncluded":false,"edgeRequests":0,"edgeBytes":0}}}`))
	raw, err := c.CDN.GetMetrics(context.Background(), "z1", CDNMetricOrigin, &CDNMetricsParams{Minutes: 2000})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]interface{}
	_ = json.Unmarshal(raw, &m)
	for _, k := range []string{"edge_requests", "edge_bytes_sent", "offload_requests_pct", "offload_bytes_pct"} {
		if v, ok := m[k]; !ok || v != nil {
			t.Errorf("%s = %v, want null", k, v)
		}
	}
	if m["error_rate"] != 0.0 || m["period_minutes"] != 2000.0 {
		t.Errorf("got %v", m)
	}

	_, c = newFakeAPI(t, constGraphQL(`{"data":{"cdnLatency":{"total":{"samples":0,"p50":0,"p95":0,"p99":0},"hit":{"samples":0,"p50":0,"p95":0,"p99":0},"miss":{"samples":3,"p50":1,"p95":2,"p99":3}}}}`))
	raw, err = c.CDN.GetMetrics(context.Background(), "z1", CDNMetricLatency, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, "latency", raw, `{"zone_uuid":"z1","period_minutes":60,"ttfb":{"total":{"samples":0,"p50_ms":null,"p95_ms":null,"p99_ms":null},"hit":{"samples":0,"p50_ms":null,"p95_ms":null,"p99_ms":null},"miss":{"samples":3,"p50_ms":1,"p95_ms":2,"p99_ms":3}}}`)
}

func TestSecurityFilterAndTimelineDefaults(t *testing.T) {
	api, c := newFakeAPI(t, constGraphQL(`{"data":{"cdnSecurityTimeline":[]}}`))
	ruleUUID := "1a2b3c4d-1111-4222-8333-444455556666"
	if _, err := c.CDN.SecurityTimeline(context.Background(), "z1", &CDNSecurityTimelineParams{Minutes: 20000, Action: CDNSecurityActionBlocked, Reason: "waf", RuleUUID: ruleUUID}); err != nil {
		t.Fatal(err)
	}
	v := api.graphqlRequests()[0].Vars
	if v["bucketSeconds"] != 800.0 { // 20000 minutes over at most 1500 points
		t.Errorf("bucketSeconds %v", v["bucketSeconds"])
	}
	want := map[string]interface{}{
		"actions": []interface{}{"blocked"}, "reason": "waf",
		"ruleNames": []interface{}{"r1a2b3c4d", "r1a2b3c4d111142228333444455556666", "r1a2b3c4d_blk", "r1a2b3c4d111142228333444455556666_blk"},
	}
	if !reflect.DeepEqual(v["filter"], want) {
		t.Errorf("filter %v", v["filter"])
	}
	if _, err := c.CDN.SecurityTimeline(context.Background(), "z1", nil); err != nil {
		t.Fatal(err)
	}
	if v := api.graphqlRequests()[1].Vars; v["bucketSeconds"] != 300.0 || v["minutes"] != 60.0 || v["filter"] != nil {
		t.Errorf("defaults %v", v)
	}
}

// The ranges of the REST routes: GraphQL takes a limit up to 200 and buckets from 10 seconds with no upper bound, REST
// answered 400 outside limit 1 to 100 and bucket 60 to 86400 (with these messages). The SDK refuses the same values
// without a request and sends the bounds themselves.
func TestSecurityLimitAndBucketKeepTheRangesOfREST(t *testing.T) {
	ctx := context.Background()
	api, c := newFakeAPI(t, constGraphQL(`{"data":{"cdnSecurityTop":[],"cdnSecurityTimeline":[]}}`))
	for _, tc := range []struct {
		name, detail string
		call         func() error
	}{
		{"limit 101", "limit must be between 1 and 100", func() error {
			_, err := c.CDN.SecurityAnalytics(ctx, "z1", CDNSecurityByReason, &CDNSecurityAnalyticsParams{Limit: 101})
			return err
		}},
		{"limit 200", "limit must be between 1 and 100", func() error {
			_, err := c.CDN.SecurityAnalytics(ctx, "z1", CDNSecurityByRule, &CDNSecurityAnalyticsParams{Limit: 200})
			return err
		}},
		{"bucket 10", "bucket must be between 60 and 86400 seconds", func() error {
			_, err := c.CDN.SecurityTimeline(ctx, "z1", &CDNSecurityTimelineParams{BucketSeconds: 10})
			return err
		}},
		{"bucket 59", "bucket must be between 60 and 86400 seconds", func() error {
			_, err := c.CDN.SecurityTimeline(ctx, "z1", &CDNSecurityTimelineParams{BucketSeconds: 59})
			return err
		}},
		{"bucket 86401", "bucket must be between 60 and 86400 seconds", func() error {
			_, err := c.CDN.SecurityTimeline(ctx, "z1", &CDNSecurityTimelineParams{Minutes: 43200, BucketSeconds: 86401})
			return err
		}},
	} {
		err := tc.call()
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusBadRequest || apiErr.Detail != tc.detail {
			t.Errorf("%s: want a 400 %q, got %v", tc.name, tc.detail, err)
		}
	}
	if len(api.requests) != 0 {
		t.Fatalf("%d requests sent for values REST refused", len(api.requests))
	}

	if _, err := c.CDN.SecurityAnalytics(ctx, "z1", CDNSecurityByReason, &CDNSecurityAnalyticsParams{Limit: 100}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CDN.SecurityTimeline(ctx, "z1", &CDNSecurityTimelineParams{BucketSeconds: 60}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CDN.SecurityTimeline(ctx, "z1", &CDNSecurityTimelineParams{Minutes: 43200, BucketSeconds: 86400}); err != nil {
		t.Fatal(err)
	}
	reqs := api.graphqlRequests()
	if len(reqs) != 3 || reqs[0].Vars["limit"] != 100.0 || reqs[1].Vars["bucketSeconds"] != 60.0 || reqs[2].Vars["bucketSeconds"] != 86400.0 {
		t.Errorf("the bounds of REST are sent as given: %+v", reqs)
	}
}

// The label is the displayLabel of the server for every dimension: the SDK keeps no table of names, does not parse the
// rule matchers and reads no rule list. The ranking by rule is the operation CdnSecurityAnalyticsByRule.
func TestSecurityAnalyticsLabels(t *testing.T) {
	rows := `{"data":{"cdnSecurityTop":[` +
		`{"key":"r1a2b3c4d_blk","displayLabel":"Block bad bots","events":4,"blocked":4,"challenged":0,"monitored":0,"rateLimited":0},` +
		`{"key":"attack_live","displayLabel":"Under attack","events":2,"blocked":0,"challenged":2,"monitored":0,"rateLimited":0},` +
		`{"key":"r0b0c0d0e_blk","displayLabel":"r0b0c0d0e_blk","events":1,"blocked":1,"challenged":0,"monitored":0,"rateLimited":0}]}}`
	api, c := newFakeAPI(t, constGraphQL(rows))
	r, err := c.CDN.SecurityAnalytics(context.Background(), "z1", CDNSecurityByRule, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.Data[0].Label != "Block bad bots" || r.Data[1].Label != "Under attack" || r.Data[2].Label != "r0b0c0d0e_blk" {
		t.Errorf("labels %+v", r.Data)
	}
	if len(api.requests) != 1 {
		t.Errorf("want only the GraphQL request, got %+v", api.requests)
	}
	q := api.graphqlRequests()[0]
	if v := q.Vars; v["by"] != "RULE" || v["limit"] != 20.0 || v["minutes"] != 60.0 {
		t.Errorf("variables %v", v)
	}
	if !strings.HasPrefix(q.Query, "query CdnSecurityAnalyticsByRule(") || !strings.Contains(q.Query, "{ key displayLabel events ") {
		t.Errorf("query %s", q.Query)
	}

	api, c = newFakeAPI(t, constGraphQL(`{"data":{"cdnSecurityTop":[{"key":"bot_js_score","displayLabel":"Browser signals scored low","events":1,"blocked":0,"challenged":1,"monitored":0,"rateLimited":0}]}}`))
	r, err = c.CDN.SecurityAnalytics(context.Background(), "z1", CDNSecurityByReason, nil)
	if err != nil || r.Data[0].Label != "Browser signals scored low" || len(api.requests) != 1 {
		t.Errorf("reason label: %v %+v", err, r)
	}
	if q := api.graphqlRequests()[0].Query; !strings.HasPrefix(q, "query CdnSecurityAnalytics(") {
		t.Errorf("query %s", q)
	}

	_, c = newFakeAPI(t, constGraphQL(`{"data":{"cdnSecurityTop":[{"key":"26141","displayLabel":"CubePath","events":1,"blocked":1,"challenged":0,"monitored":0,"rateLimited":0}]}}`))
	if r, err = c.CDN.SecurityAnalytics(context.Background(), "z1", CDNSecurityByASN, nil); err != nil || r.Data[0].Key != "26141" || r.Data[0].Label != "CubePath" {
		t.Errorf("asn label: %v %+v", err, r)
	}
}

func TestDeliveriesUnavailableIsA503AndStatusIsUpperCased(t *testing.T) {
	api, c := newFakeAPI(t, constGraphQL(`{"data":{"objectStorageEventDeliveries":{"available":false,"deliveries":[]}}}`))
	_, err := c.ObjectStorage.ListEventDeliveries(context.Background(), "d1", &ObjectStorageEventDeliveryOptions{Status: "failed", Before: 123})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusServiceUnavailable || !apiErr.IsServerError() {
		t.Fatalf("got %v", err)
	}
	v := api.graphqlRequests()[0].Vars
	if v["status"] != "FAILED" || v["before"] != 123.0 || v["limit"] != 50.0 || v["destinationUuid"] != "d1" {
		t.Errorf("variables %v", v)
	}
}

func TestDeliveriesNextBeforeOnlyOnAFullPage(t *testing.T) {
	one := `{"tsMs":1000,"eventId":"e","deliveryId":"d","eventType":"t","bucketUuid":"b-gone","ruleUuid":"r","objectKey":"k","attempt":1,"status":"DEAD","httpStatus":0,"latencyMs":3,"error":"x"}`
	api, c := newFakeAPI(t, constGraphQL(`{"data":{"objectStorageEventDeliveries":{"available":true,"deliveries":[`+one+`]}}}`))
	api.other["GET /object-storage/buckets"] = `[]`
	page, err := c.ObjectStorage.ListEventDeliveries(context.Background(), "d1", &ObjectStorageEventDeliveryOptions{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	d := page.Deliveries[0]
	if page.NextBefore != nil || d.Status != "dead" || d.BucketName != nil || d.TS != "1970-01-01T00:00:01.000" {
		t.Errorf("got %+v %+v", page, d)
	}
}

func TestKubernetesRangesAndNodeLookup(t *testing.T) {
	api, c := newFakeAPI(t, constGraphQL(`{"data":{"kubernetesCluster":{"nodes":[{"name":"a","allocatable":null,"metrics":{"start":1,"end":2,"step":3,"series":[{"name":"cpu_usage","unit":"RATIO","points":[{"ts":1,"value":0.5}]},{"name":"ready","unit":"RATIO","points":[{"ts":1,"value":1}]}]},"vps":null}]}}}`))
	m, err := c.Kubernetes.GetNodeMetrics(context.Background(), "k1", "a", "24h")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Metrics["cpu_m"]; ok || len(m.Metrics["ready"]) != 1 {
		t.Errorf("without the allocatable CPU there is no cpu_m: %+v", m.Metrics)
	}
	if v := api.graphqlRequests()[0].Vars; v["range"] != "H24" {
		t.Errorf("range %v", v["range"])
	}
	if _, err := c.Kubernetes.GetNodeMetrics(context.Background(), "k1", "missing", ""); !IsNotFound(err) {
		t.Errorf("want a 404 for an unknown node, got %v", err)
	}
	if v := api.graphqlRequests()[1].Vars; v["range"] != "H1" {
		t.Errorf("default range %v", v["range"])
	}
}

func TestManagedDatabaseMetricsVariablesAndErrors(t *testing.T) {
	api, c := newFakeAPI(t, constGraphQL(`{"data":{"managedDatabase":{"metrics":{"start":1,"end":2,"step":30,"series":[{"name":"up","unit":"RATIO","points":[]},{"name":"cpu","unit":"RATIO","points":[{"ts":1,"value":0.5}]}]}}}}`))
	m, err := c.ManagedDatabases.GetMetrics(context.Background(), "m1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if v := api.graphqlRequests()[0].Vars; v["range"] != "H1" || v["uuid"] != "m1" || v["metrics"] != nil {
		t.Errorf("defaults: %v", v)
	}
	if m.Step != 30 || len(m.Metrics["up"]) != 0 || m.Metrics["up"] == nil || m.Metrics["cpu"][0] != [2]float64{1, 0.5} {
		t.Errorf("got %+v", m)
	}
	if _, err := c.ManagedDatabases.GetMetrics(context.Background(), "m1", &ManagedDatabaseMetricsOptions{TimeRange: "7d", Metrics: []string{"cpu"}}); err != nil {
		t.Fatal(err)
	}
	if v := api.graphqlRequests()[1].Vars; v["range"] != "D7" || !reflect.DeepEqual(v["metrics"], []interface{}{"cpu"}) {
		t.Errorf("arguments: %v", v)
	}
	// A range that GraphQL has no enum for never reaches the API.
	if _, err := c.ManagedDatabases.GetMetrics(context.Background(), "m1", &ManagedDatabaseMetricsOptions{TimeRange: "2h"}); err == nil || len(api.graphqlRequests()) != 2 {
		t.Errorf("a range that does not exist must fail locally: %v", err)
	}
	for _, r := range api.requests {
		if strings.Contains(r.Path, "/managed-databases") {
			t.Errorf("no REST fallback: %s", r.Path)
		}
	}
}

func TestManagedDatabaseMetricsNotFoundAndErrors(t *testing.T) {
	_, c := newFakeAPI(t, constGraphQL(`{"data":{"managedDatabase":null}}`))
	if _, err := c.ManagedDatabases.GetMetrics(context.Background(), "m1", nil); !IsNotFound(err) {
		t.Errorf("want a 404, got %v", err)
	}
	_, c = newFakeAPI(t, constGraphQL(`{"data":null,"errors":[{"message":"Metric 'x' is not supported.","extensions":{"code":"BAD_USER_INPUT"}}]}`))
	_, err := c.ManagedDatabases.GetMetrics(context.Background(), "m1", &ManagedDatabaseMetricsOptions{Metrics: []string{"x"}})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 400 || apiErr.Code != "BAD_USER_INPUT" || !IsBadRequest(err) {
		t.Errorf("got %v", err)
	}
	_, c = newFakeAPI(t, constGraphQL(`{"data":null,"errors":[{"message":"down","extensions":{"code":"METRICS_UNAVAILABLE"}}]}`))
	if _, err := c.ManagedDatabases.GetMetrics(context.Background(), "m1", nil); !errors.As(err, &apiErr) || apiErr.StatusCode != 503 {
		t.Errorf("got %v", err)
	}
}

func TestDDoSCaptureEmptyCountryAndPayloadAreNull(t *testing.T) {
	api, c := newFakeAPI(t, constGraphQL(`{"data":{"ddosTrafficCapture":[{"tsUs":1,"node":null,"srcIp":"198.51.100.1","dstIp":"192.0.2.1","srcCountry":"","srcPort":1,"dstPort":2,"protocol":"UDP","mitigationName":null,"isDrop":false,"packetLen":10,"ttl":5,"sampleRate":null,"tcpFlags":null,"icmpType":null,"icmpCode":null,"payloadLen":null,"payload":""}]}}`))
	two := 2
	capture, err := c.DDoSMitigation.QueryTrafficCapture(context.Background(), &DDoSTrafficCaptureRequest{
		StartTime: time.Unix(0, 0), EndTime: time.Unix(60, 0), DestinationIP: "192.0.2.1", IncludeActions: []string{"drop"}, MinTTL: &two,
	})
	if err != nil {
		t.Fatal(err)
	}
	l := capture.Logs[0]
	if l.SrcCountry != nil || l.Payload != nil || l.Action != "PASS" || l.Timestamp != "1970-01-01T00:00:00.000001+00:00" || capture.TotalLogs != 1 {
		t.Errorf("got %+v", capture)
	}
	f := api.graphqlRequests()[0].Vars["filter"].(map[string]interface{})
	if f["limit"] != nil || f["minTtl"] != 2.0 || !reflect.DeepEqual(f["includeActions"], []interface{}{"DROP"}) || f["startTime"] != 0.0 || f["endTime"] != 60.0 {
		t.Errorf("filter %v", f)
	}
}

func TestObjectStorageUsageVariables(t *testing.T) {
	api, c := newFakeAPI(t, constGraphQL(`{"data":{"objectStorageUsage":{"period":"2026-09","since":0,"until":60,"metricsAvailable":false,"totalCost":1.5,"projectedCost":1.5,"availableMonths":["2026-09"],"tiers":[{"tier":{"uuid":"t","slug":"s","name":"S","media":"ssd"},"storageGibHours":null,"storageGibMonth":null,"egressBytes":null,"cdnBytes":null,"classARequests":null,"classBRequests":null,"classBCdnRequests":null,"replicationEgressBytes":null,"cost":1.5,"projectedCost":1.5,"freeTier":{"storageGbMonth":{"included":5,"used":null},"egressGb":{"included":5,"used":null},"requests":{"included":5,"used":null}}}],"buckets":[]}}}`))
	u, err := c.ObjectStorage.GetUsage(context.Background(), &ObjectStorageUsageOptions{Period: "2026-09", ProjectID: 12, Tier: "standard", Tags: []string{"env=prod", "team"}})
	if err != nil {
		t.Fatal(err)
	}
	v := api.graphqlRequests()[0].Vars
	if v["period"] != "2026-09" || v["projectId"] != "12" || v["tier"] != "standard" || !reflect.DeepEqual(v["tag"], []interface{}{"env=prod", "team"}) {
		t.Errorf("variables %v", v)
	}
	if u.MetricsAvailable || u.Tiers[0].StorageGiBMonth != nil || u.Tiers[0].FreeTier["egress_gb"].Included != 5 || u.Tiers[0].FreeTier["egress_gb"].Used != nil || len(u.Buckets) != 0 {
		t.Errorf("decoded %+v", u)
	}
}

// The report that is a breakdown of one filter does not take that filter, as the REST routes did (C01).
func TestCDNMetricsOwnBreakdownFilterIsDropped(t *testing.T) {
	all := &CDNMetricsParams{Country: "es", Status: "200", StatusRange: "2xx", ASN: "1", CacheStatus: "hit", PathPrefix: "/a"}
	keys := func(r *cdnReport) map[string]bool {
		_, vars, _, err := cdnQuery(r, "z", all)
		if err != nil {
			t.Fatal(err)
		}
		f, _ := vars["filter"].(map[string]interface{})
		got := map[string]bool{}
		for k := range f {
			got[k] = true
		}
		return got
	}
	cases := map[string][]string{
		CDNMetricStatusCodes:     {"statuses", "statusRange"},
		CDNMetricStatusSeries:    {"statuses", "statusRange"},
		CDNMetricTopCountries:    {"countries"},
		CDNMetricTopASN:          {"asns"},
		CDNMetricTopCachedURLs:   {"cacheStatus"},
		CDNMetricTopUncachedURLs: {"cacheStatus"},
		CDNMetricBlocked:         {"statuses", "statusRange", "cacheStatus"},
	}
	for metric, dropped := range cases {
		got := keys(cdnReports[metric])
		for _, k := range dropped {
			if got[k] {
				t.Errorf("%s still sends %s", metric, k)
			}
		}
		if !got["pathPrefix"] {
			t.Errorf("%s lost the filters it does take: %v", metric, got)
		}
	}
	// The summary takes every filter.
	if got := keys(cdnReports[CDNMetricSummary]); !got["countries"] || !got["asns"] || !got["statuses"] || !got["cacheStatus"] {
		t.Errorf("summary filter %v", got)
	}
	// Dropping status does not let the status range through.
	if got := keys(cdnReports[CDNMetricStatusCodes]); got["statusRange"] || got["statuses"] || !got["countries"] || !got["asns"] || !got["cacheStatus"] {
		t.Errorf("status-codes filter %v", got)
	}
}

// With no answered attempt the latencies are null, the share has one decimal and last_seen has no milliseconds (C04).
func TestCDNOriginReportsFollowTheRESTShape(t *testing.T) {
	_, c := newFakeAPI(t, constGraphQL(`{"data":{"cdnOriginSummary":{"originRequests":4,"answered":0,"failed":4,"status2xx":0,"status3xx":0,"status4xx":0,"status5xx":0,"bytesRead":0,"p50Ms":0,"p95Ms":0,"p99Ms":0,"totalP95Ms":0,"edgeIncluded":false,"edgeRequests":0,"edgeBytes":0}}}`))
	raw, err := c.CDN.GetMetrics(context.Background(), "z1", CDNMetricOrigin, nil)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]interface{}
	_ = json.Unmarshal(raw, &m)
	for _, k := range []string{"response_time_p50_ms", "response_time_p95_ms", "response_time_p99_ms", "total_time_p95_ms"} {
		if v, ok := m[k]; !ok || v != nil {
			t.Errorf("origin %s = %v, want null", k, v)
		}
	}

	servers := `{"data":{"cdnOriginServers":[` +
		`{"server":"a","originRequests":2,"answered":0,"failed":2,"status4xx":0,"status5xx":0,"bytesRead":0,"p50Ms":0,"p95Ms":0,"totalP95Ms":0,"lastSeenMs":0},` +
		`{"server":"b","originRequests":1,"answered":1,"failed":0,"status4xx":0,"status5xx":0,"bytesRead":9,"p50Ms":12.345,"p95Ms":20,"totalP95Ms":30,"lastSeenMs":1764581990123}]}}`
	_, c = newFakeAPI(t, constGraphQL(servers))
	raw, err = c.CDN.GetMetrics(context.Background(), "z1", CDNMetricOriginServers, nil)
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Data []map[string]interface{} `json:"data"`
	}
	_ = json.Unmarshal(raw, &s)
	a, b := s.Data[0], s.Data[1]
	if a["response_time_p50_ms"] != nil || a["response_time_p95_ms"] != nil || a["total_time_p95_ms"] != nil || a["last_seen"] != nil {
		t.Errorf("silent server: %v", a)
	}
	if a["share_pct"] != 66.7 || b["share_pct"] != 33.3 {
		t.Errorf("share_pct %v %v, want 66.7 and 33.3", a["share_pct"], b["share_pct"])
	}
	if b["last_seen"] != "2025-12-01T09:39:50Z" || b["response_time_p50_ms"] != 12.35 {
		t.Errorf("answered server: %v", b)
	}

	series := `{"data":{"cdnOriginSeries":[{"ts":"2026-12-01 09:00:00","originRequests":1,"answered":0,"failed":1,"status5xx":0,"p50Ms":0,"p95Ms":0,"p99Ms":0}]}}`
	_, c = newFakeAPI(t, constGraphQL(series))
	raw, err = c.CDN.GetMetrics(context.Background(), "z1", CDNMetricOriginTimeseries, nil)
	if err != nil {
		t.Fatal(err)
	}
	var ts struct {
		Data []map[string]interface{} `json:"data"`
	}
	_ = json.Unmarshal(raw, &ts)
	for _, k := range []string{"response_time_p50_ms", "response_time_p95_ms", "response_time_p99_ms"} {
		if v, ok := ts.Data[0][k]; !ok || v != nil {
			t.Errorf("series %s = %v, want null", k, v)
		}
	}
}

// The window is read to the exact microsecond: the end second is rounded up in the query and the packets outside
// the window are dropped (C16).
func TestDDoSWindowEndsAtTheExactInstant(t *testing.T) {
	start := time.Unix(100, 500_000_000)
	end := time.Unix(160, 250_000_000)
	pkt := func(us int64) string {
		return `{"tsUs":` + strconv.FormatInt(us, 10) + `,"node":null,"srcIp":"198.51.100.1","dstIp":"192.0.2.1","srcCountry":"","srcPort":1,"dstPort":2,"protocol":"UDP","mitigationName":null,"isDrop":false,"packetLen":10,"ttl":5,"sampleRate":null,"tcpFlags":null,"icmpType":null,"icmpCode":null,"payloadLen":null,"payload":null}`
	}
	// before the start, at the start, inside, at the end, past the end.
	resp := `{"data":{"ddosTrafficCapture":[` + strings.Join([]string{
		pkt(100_499_999), pkt(100_500_000), pkt(130_000_000), pkt(160_250_000), pkt(160_250_001)}, ",") + `]}}`
	api, c := newFakeAPI(t, constGraphQL(resp))
	capture, err := c.DDoSMitigation.QueryTrafficCapture(context.Background(), &DDoSTrafficCaptureRequest{StartTime: start, EndTime: end, DestinationIP: "192.0.2.1"})
	if err != nil {
		t.Fatal(err)
	}
	f := api.graphqlRequests()[0].Vars["filter"].(map[string]interface{})
	if f["startTime"] != 100.0 || f["endTime"] != 161.0 {
		t.Errorf("window %v %v, want 100 and 161", f["startTime"], f["endTime"])
	}
	if capture.TotalLogs != 3 || len(capture.Logs) != 3 {
		t.Errorf("kept %d packets, want the 3 inside the window", len(capture.Logs))
	}

	api2, c2 := newFakeAPI(t, constGraphQL(`{"data":{"ddosTrafficStats":{"intervalSeconds":60,"scrubber":[]}}}`))
	if _, err := c2.DDoSMitigation.GetTrafficStats(context.Background(), &DDoSTrafficStatsRequest{StartTime: start, EndTime: end}); err != nil {
		t.Fatal(err)
	}
	g := api2.graphqlRequests()[0].Vars["filter"].(map[string]interface{})
	if g["startTime"] != 100.0 || g["endTime"] != 161.0 {
		t.Errorf("stats window %v %v, want 100 and 161", g["startTime"], g["endTime"])
	}
}

// F11-R-05: waf and waf/events were served by the PHP SDK only; the four SDKs now have the same surface.
func TestCDNWAFReportsUseTheCdnWafFields(t *testing.T) {
	waf := `{"data":{"summary":{"evaluated":950000,"flagged":630,"wouldBlock":210,"blocked":45,"skipped":2000,"ruleset":"managed@2026.11","notes":["log mode"]},` +
		`"rules":[{"ruleId":"942100","category":"sqli","description":"SQL injection","hits":410}],` +
		`"paths":[{"path":"/search","hits":380}],"countries":[{"country":"US","hits":300}]}}`
	events := `{"data":{"cdnWafEvents":[{"timestampMs":1796118072345,"host":"www.shop.example","method":"GET","path":"/search","status":200,` +
		`"country":"US","asn":64497,"clientIp":null,"score":8,"wouldBlock":true,"ruleIds":["942100"],"ruleset":"managed@2026.11","requestId":"r1","pop":"AMS"}]}}`
	api, c := newFakeAPI(t, func(q string, _ map[string]interface{}) string {
		if strings.Contains(q, "cdnWafEvents") {
			return events
		}
		return waf
	})
	raw, err := c.CDN.GetMetrics(context.Background(), "z1", CDNMetricWAF, &CDNMetricsParams{Minutes: 30})
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]interface{}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out["ruleset"] != "managed@2026.11" || out["period_minutes"] != 30.0 || out["evaluated"] != 950000.0 || out["would_block"] != 210.0 {
		t.Errorf("waf summary %v", out)
	}
	rules := out["top_rules"].([]interface{})[0].(map[string]interface{})
	if rules["rule_id"] != "942100" || rules["category"] != "sqli" {
		t.Errorf("top_rules %v", rules)
	}
	if out["top_countries"].([]interface{})[0].(map[string]interface{})["country"] != "US" {
		t.Errorf("top_countries %v", out["top_countries"])
	}
	if got := api.graphqlRequests()[0].Vars; !reflect.DeepEqual(got, map[string]interface{}{"zoneUuid": "z1", "minutes": 30.0}) {
		t.Errorf("waf variables %v", got)
	}

	raw, err = c.CDN.GetMetrics(context.Background(), "z1", CDNMetricWAFEvents, &CDNMetricsParams{Minutes: 30, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	out = nil
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	ev := out["events"].([]interface{})[0].(map[string]interface{})
	if ev["timestamp"] != "2026-12-01T09:41:12.345Z" || ev["client_ip"] != nil || ev["pop"] != "AMS" {
		t.Errorf("event %v", ev)
	}
	if out["visitor_data_visible"] != false {
		t.Errorf("visitor_data_visible %v", out["visitor_data_visible"])
	}
	if got := api.graphqlRequests()[1].Vars; !reflect.DeepEqual(got, map[string]interface{}{"zoneUuid": "z1", "minutes": 30.0, "limit": 2.0, "minScore": 0.0}) {
		t.Errorf("events variables %v", got)
	}
}
