package cubepath

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// Contract tests: the methods that moved from REST to GraphQL give, for the inputs of the recorded REST calls,
// the same output as the REST answer recorded in testdata/restshape (copied from the cubepath-graphql repo, see
// testdata/restshape/README.md). The GraphQL server is a fake that answers the recorded GraphQL answer after
// checking the query and the variables against the recorded ones.

type restFixture struct {
	id          string
	restQuery   map[string]interface{}
	restBody    map[string]interface{}
	restPath    string
	rest        []byte
	gqlQuery    string
	gqlVars     map[string]interface{}
	gqlResponse []byte
}

func loadFixture(t *testing.T, id string) *restFixture {
	t.Helper()
	dir := filepath.Join("testdata", "restshape", id)
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("fixture %s: %v", id, err)
		}
		return b
	}
	f := &restFixture{id: id, rest: read("rest.response.json"), gqlQuery: string(read("graphql.query.graphql")), gqlResponse: read("graphql.response.json")}
	var req struct {
		Path  string                 `json:"path"`
		Query map[string]interface{} `json:"query"`
		Body  map[string]interface{} `json:"body"`
	}
	if err := json.Unmarshal(read("rest.request.json"), &req); err != nil {
		t.Fatal(err)
	}
	f.restPath, f.restQuery, f.restBody = req.Path, req.Query, req.Body
	if err := json.Unmarshal(read("graphql.variables.json"), &f.gqlVars); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *restFixture) qInt(key string) int {
	if v, ok := f.restQuery[key].(float64); ok {
		return int(v)
	}
	return 0
}

func (f *restFixture) qString(key string) string {
	s, _ := f.restQuery[key].(string)
	return s
}

func (f *restFixture) zone() string {
	parts := strings.Split(f.restPath, "/")
	return parts[3]
}

var wordRe = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

// fakeAPI is a server with the GraphQL endpoint and any other route a test registers. It records every request.
type fakeAPI struct {
	t        *testing.T
	mu       sync.Mutex
	requests []fakeRequest
	graphql  func(query string, vars map[string]interface{}) string
	other    map[string]string
}

type fakeRequest struct {
	Method, Path string
	Header       http.Header
	Query        string
	Vars         map[string]interface{}
}

func newFakeAPI(t *testing.T, graphql func(query string, vars map[string]interface{}) string) (*fakeAPI, *Client) {
	t.Helper()
	api := &fakeAPI{t: t, graphql: graphql, other: map[string]string{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		rec := fakeRequest{Method: r.Method, Path: r.URL.Path, Header: r.Header.Clone()}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/graphql" {
			var in struct {
				Query     string                 `json:"query"`
				Variables map[string]interface{} `json:"variables"`
			}
			if err := json.Unmarshal(body, &in); err != nil {
				t.Errorf("graphql body is not JSON: %s", body)
			}
			rec.Query, rec.Vars = in.Query, in.Variables
			api.record(rec)
			_, _ = io.WriteString(w, api.graphql(in.Query, in.Variables))
			return
		}
		api.record(rec)
		if resp, ok := api.other[r.Method+" "+r.URL.Path]; ok {
			_, _ = io.WriteString(w, resp)
			return
		}
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	c, err := NewClient("tok", WithBaseURL(srv.URL), WithMaxRetries(0))
	if err != nil {
		t.Fatal(err)
	}
	return api, c
}

func (a *fakeAPI) record(r fakeRequest) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.requests = append(a.requests, r)
}

func (a *fakeAPI) graphqlRequests() []fakeRequest {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []fakeRequest
	for _, r := range a.requests {
		if r.Path == "/graphql" {
			out = append(out, r)
		}
	}
	return out
}

func dropNulls(m map[string]interface{}) map[string]interface{} {
	out := map[string]interface{}{}
	for k, v := range m {
		if v != nil {
			out[k] = v
		}
	}
	return out
}

// graphqlCase runs call against a fake GraphQL server that answers the recorded answer (patched by mutate when
// set) and checks the request: one POST /graphql with the headers of the SDK, a query that selects no field
// the recorded query does not (plus extra), and the recorded variables (minus ignoreVars).
func graphqlCase(t *testing.T, f *restFixture, extra []string, ignoreVars []string, mutate func(map[string]interface{}), call func(c *Client) (interface{}, error)) interface{} {
	t.Helper()
	response := string(f.gqlResponse)
	if mutate != nil {
		var doc map[string]interface{}
		if err := json.Unmarshal(f.gqlResponse, &doc); err != nil {
			t.Fatal(err)
		}
		mutate(doc)
		b, _ := json.Marshal(doc)
		response = string(b)
	}
	api, c := newFakeAPI(t, func(string, map[string]interface{}) string { return response })
	api.other["GET /object-storage/buckets"] = `[{"uuid":"a1b2c3d4-0000-4000-8000-00000000b001","name":"assets-prod"}]`
	got, err := call(c)
	if err != nil {
		t.Fatalf("%s: %v", f.id, err)
	}
	reqs := api.graphqlRequests()
	if len(reqs) != 1 || reqs[0].Method != http.MethodPost {
		t.Fatalf("%s: want one POST /graphql, got %+v", f.id, api.requests)
	}
	r := reqs[0]
	if r.Header.Get("X-CubePath-Client") != "cubepath-go-sdk/"+Version || r.Header.Get("Authorization") != "Bearer tok" ||
		!strings.HasPrefix(r.Header.Get("User-Agent"), "cubepath-sdk-go/") {
		t.Errorf("%s: headers %v", f.id, r.Header)
	}
	allowed := map[string]bool{}
	for _, w := range wordRe.FindAllString(f.gqlQuery, -1) {
		allowed[w] = true
	}
	for _, w := range extra {
		allowed[w] = true
	}
	for _, w := range wordRe.FindAllString(r.Query, -1) {
		if !allowed[w] {
			t.Errorf("%s: the query selects %q, which the recorded query does not: %s", f.id, w, r.Query)
		}
	}
	want, have := dropNulls(f.gqlVars), dropNulls(r.Vars)
	for _, k := range ignoreVars {
		delete(want, k)
	}
	if !reflect.DeepEqual(want, have) {
		t.Errorf("%s: variables %v, want %v", f.id, have, want)
	}
	return got
}

func assertJSONEqual(t *testing.T, id string, got, want interface{}) {
	t.Helper()
	norm := func(v interface{}) interface{} {
		var b []byte
		switch x := v.(type) {
		case []byte:
			b = x
		case json.RawMessage:
			b = x
		case string:
			b = []byte(x)
		default:
			b, _ = json.Marshal(v)
		}
		var out interface{}
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatalf("%s: not JSON: %v", id, err)
		}
		return out
	}
	g, w := norm(got), norm(want)
	if !reflect.DeepEqual(g, w) {
		gb, _ := json.MarshalIndent(g, "", " ")
		wb, _ := json.MarshalIndent(w, "", " ")
		t.Errorf("%s: output differs from the REST answer\n got: %s\nwant: %s", id, gb, wb)
	}
}

// restWithout is the REST answer minus the top-level keys GraphQL does not carry.
func restWithout(t *testing.T, raw []byte, keys ...string) map[string]interface{} {
	t.Helper()
	var m map[string]interface{}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		delete(m, k)
	}
	return m
}

// TestContractCDNMetrics: GetMetrics gives the keys and values of the REST report. The zone domain and the
// window from and to are not in GraphQL (only the summary has its window), so they are left out of the
// comparison; the country_name of top-countries is the country code (what the route answered; the recorded
// answer shows a name for illustration).
func TestContractCDNMetrics(t *testing.T) {
	for id, metric := range map[string]string{
		"cdn-metrics-requests":           CDNMetricRequests,
		"cdn-metrics-bandwidth-time":     CDNMetricBandwidth,
		"cdn-metrics-cache":              CDNMetricCache,
		"cdn-metrics-status-codes":       CDNMetricStatusCodes,
		"cdn-metrics-status-series":      CDNMetricStatusSeries,
		"cdn-metrics-top-urls":           CDNMetricTopURLs,
		"cdn-metrics-top-countries":      CDNMetricTopCountries,
		"cdn-metrics-top-asn":            CDNMetricTopASN,
		"cdn-metrics-top-user-agents":    CDNMetricTopUserAgents,
		"cdn-metrics-top-ips":            CDNMetricTopIPs,
		"cdn-metrics-top-referers":       CDNMetricTopReferers,
		"cdn-metrics-top-cached-urls":    CDNMetricTopCachedURLs,
		"cdn-metrics-top-uncached-urls":  CDNMetricTopUncachedURLs,
		"cdn-metrics-blocked":            CDNMetricBlocked,
		"cdn-metrics-pops":               CDNMetricPOPs,
		"cdn-metrics-file-extensions":    CDNMetricFileExtensions,
		"cdn-metrics-summary":            CDNMetricSummary,
		"cdn-metrics-latency":            CDNMetricLatency,
		"cdn-metrics-latency-timeseries": CDNMetricLatencyTimeseries,
		"cdn-metrics-origin":             CDNMetricOrigin,
		"cdn-metrics-origin-servers":     CDNMetricOriginServers,
		"cdn-metrics-origin-timeseries":  CDNMetricOriginTimeseries,
		"cdn-metrics-top-ja4":            CDNMetricTopJa4,
	} {
		t.Run(id, func(t *testing.T) {
			f := loadFixture(t, id)
			params := &CDNMetricsParams{Minutes: f.qInt("minutes"), IntervalSeconds: f.qInt("interval_seconds"), Limit: f.qInt("limit")}
			var ignoreVars []string
			if id == "cdn-metrics-summary" {
				ignoreVars = []string{"compare"} // the SDK does not ask for the previous period
			}
			got := graphqlCase(t, f, nil, ignoreVars, nil, func(c *Client) (interface{}, error) {
				return c.CDN.GetMetrics(context.Background(), f.zone(), metric, params)
			})
			want := restWithout(t, f.rest, "domain", "from", "to")
			if id == "cdn-metrics-summary" {
				// from and to are the window the server read.
				want["from"], want["to"] = restFromTo(t, f.rest)
				// The recorded call asks for compare=previous_period, which the SDK does not send: without it REST
				// answers null in both.
				want["previous"], want["delta"] = nil, nil
			}
			if id == "cdn-metrics-top-countries" {
				for _, row := range want["data"].([]interface{}) {
					r := row.(map[string]interface{})
					r["country_name"] = r["country_code"]
				}
			}
			assertJSONEqual(t, id, got, want)
		})
	}
}

func restFromTo(t *testing.T, raw []byte) (interface{}, interface{}) {
	var m map[string]interface{}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m["from"], m["to"]
}

func TestContractTopJa4(t *testing.T) {
	f := loadFixture(t, "cdn-metrics-top-ja4")
	got := graphqlCase(t, f, nil, nil, nil, func(c *Client) (interface{}, error) {
		return c.CDN.TopJa4(context.Background(), f.zone(), &CDNMetricsParams{Minutes: f.qInt("minutes"), Limit: f.qInt("limit")})
	}).(*CDNTopJa4Response)
	var want CDNTopJa4Response
	if err := json.Unmarshal(f.rest, &want); err != nil {
		t.Fatal(err)
	}
	want.Domain = "" // not in GraphQL
	assertJSONEqual(t, f.id, got, want)
}

// The label of each row is the displayLabel the server resolved (by rule the name of the rule, of a rule of the zone or
// of a protection of the platform): the ranking is one GraphQL request and no read of the rules (graphqlCase fails on
// any other request).
func TestContractSecurityAnalytics(t *testing.T) {
	for _, id := range []string{"cdn-security-analytics", "cdn-security-analytics-rule"} {
		t.Run(id, func(t *testing.T) {
			f := loadFixture(t, id)
			got := graphqlCase(t, f, nil, nil, nil, func(c *Client) (interface{}, error) {
				return c.CDN.SecurityAnalytics(context.Background(), f.zone(), f.qString("by"), &CDNSecurityAnalyticsParams{Minutes: f.qInt("minutes"), Limit: f.qInt("limit")})
			}).(*CDNSecurityTopResponse)
			var want CDNSecurityTopResponse
			if err := json.Unmarshal(f.rest, &want); err != nil {
				t.Fatal(err)
			}
			// Not in GraphQL: the domain, and whether the caller holds cdn_visitors:view (false unless the ranking is
			// by a visitor dimension, which only answers with it).
			want.Domain, want.VisitorDataVisible = "", false
			assertJSONEqual(t, f.id, got, want)
		})
	}
}

func TestContractSecurityTimeline(t *testing.T) {
	f := loadFixture(t, "cdn-security-timeline")
	got := graphqlCase(t, f, nil, nil, nil, func(c *Client) (interface{}, error) {
		return c.CDN.SecurityTimeline(context.Background(), f.zone(), &CDNSecurityTimelineParams{Minutes: f.qInt("minutes"), BucketSeconds: f.qInt("bucket")})
	})
	assertJSONEqual(t, f.id, got, f.rest)
}

func TestContractDDoSTrafficCapture(t *testing.T) {
	f := loadFixture(t, "ddos-traffic-capture")
	start, _ := time.Parse(time.RFC3339, f.restBody["start_time"].(string))
	end, _ := time.Parse(time.RFC3339, f.restBody["end_time"].(string))
	got := graphqlCase(t, f, nil, nil, nil, func(c *Client) (interface{}, error) {
		return c.DDoSMitigation.QueryTrafficCapture(context.Background(), &DDoSTrafficCaptureRequest{
			StartTime: start, EndTime: end, DestinationIP: f.restBody["destination_ip"].(string),
			IncludeProtocols: []string{"UDP", "TCP"}, Limit: int(f.restBody["limit"].(float64)),
		})
	})
	var want DDoSTrafficCapture
	if err := json.Unmarshal(f.rest, &want); err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, f.id, got, want)
}

func TestContractDDoSTrafficStats(t *testing.T) {
	f := loadFixture(t, "ddos-traffic-stats")
	start, _ := time.Parse(time.RFC3339, f.restBody["start_time"].(string))
	end, _ := time.Parse(time.RFC3339, f.restBody["end_time"].(string))
	got := graphqlCase(t, f, nil, nil, nil, func(c *Client) (interface{}, error) {
		return c.DDoSMitigation.GetTrafficStats(context.Background(), &DDoSTrafficStatsRequest{
			StartTime: start, EndTime: end, DestinationIPs: []string{"192.0.2.50"}, Interval: f.restBody["interval"].(string),
		})
	})
	var want DDoSTrafficStats
	if err := json.Unmarshal(f.rest, &want); err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, f.id, got, want)
}

func TestContractKubernetesMetrics(t *testing.T) {
	f := loadFixture(t, "kubernetes-metrics")
	got := graphqlCase(t, f, nil, nil, nil, func(c *Client) (interface{}, error) {
		return c.Kubernetes.GetMetrics(context.Background(), f.vars("uuid"), "1h")
	})
	assertJSONEqual(t, f.id, got, f.rest)
}

func (f *restFixture) vars(key string) string {
	s, _ := f.gqlVars[key].(string)
	return s
}

// The node fixture's query does not ask for allocatable.cpuM, which the SDK needs to turn the cpu_usage ratio
// back into millicores: the fake answer adds the 2000 m the fixture note names.
func TestContractKubernetesNodeMetrics(t *testing.T) {
	f := loadFixture(t, "kubernetes-node-metrics")
	addAllocatable := func(doc map[string]interface{}) {
		nodes := doc["data"].(map[string]interface{})["kubernetesCluster"].(map[string]interface{})["nodes"].([]interface{})
		nodes[0].(map[string]interface{})["allocatable"] = map[string]interface{}{"cpuM": 2000}
	}
	got := graphqlCase(t, f, []string{"allocatable", "cpuM"}, nil, addAllocatable, func(c *Client) (interface{}, error) {
		return c.Kubernetes.GetNodeMetrics(context.Background(), f.vars("uuid"), "worker-1", "1h")
	})
	assertJSONEqual(t, f.id, got, f.rest)
}

func TestContractManagedDatabaseMetrics(t *testing.T) {
	f := loadFixture(t, "managed-database-metrics")
	got := graphqlCase(t, f, nil, nil, nil, func(c *Client) (interface{}, error) {
		return c.ManagedDatabases.GetMetrics(context.Background(), f.vars("uuid"),
			&ManagedDatabaseMetricsOptions{Metrics: strings.Split(f.qString("metrics"), ","), TimeRange: f.qString("time_range")})
	})
	assertJSONEqual(t, f.id, got, f.rest)
}

func TestContractObjectStorageDeliveries(t *testing.T) {
	f := loadFixture(t, "object-storage-event-deliveries")
	got := graphqlCase(t, f, nil, nil, nil, func(c *Client) (interface{}, error) {
		return c.ObjectStorage.ListEventDeliveries(context.Background(), f.vars("destinationUuid"), &ObjectStorageEventDeliveryOptions{Limit: f.qInt("limit")})
	})
	assertJSONEqual(t, f.id, got, f.rest)
}

func TestContractObjectStorageUsage(t *testing.T) {
	f := loadFixture(t, "object-storage-usage")
	got := graphqlCase(t, f, nil, nil, nil, func(c *Client) (interface{}, error) {
		return c.ObjectStorage.GetUsage(context.Background(), &ObjectStorageUsageOptions{Period: f.qString("period")})
	})
	var want ObjectStorageUsage
	if err := json.Unmarshal(f.rest, &want); err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, f.id, got, want)
}
