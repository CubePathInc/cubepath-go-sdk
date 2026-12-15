//go:build apicheck

package cubepath

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The release check of the GraphQL reads. A version of the SDK that asks for a field, an argument or an enum value
// the API does not serve yet fails every call of that method (the API refuses the document: BAD_USER_INPUT, a 400 for
// the caller). This check sends every document the SDK can send, with its variables and no credential, to the API at
// CUBEPATH_API_CHECK_URL. The API lets an anonymous request through to the executor, which validates the document and
// the variables before any field runs: a document it accepts is answered with an error on each field (UNAUTHENTICATED,
// with a path), one it refuses with an error without a path (an unknown field, a variable of the wrong type, a limit
// of the document). It needs no token, and without the apicheck tag this file is not built.
//
// The release workflow runs it before it creates the release, and it is the command to run before pushing a tag:
//
//	CUBEPATH_API_CHECK_URL=https://api.cubepath.com go test -tags apicheck -run TestAPIAcceptsTheSDKQueries -count=1 .

// apiCheckZone and the other identifiers are made up: the API refuses the anonymous caller before it reads them.
const (
	apiCheckZone = "00000000-0000-4000-8000-000000000001"
	apiCheckUUID = "00000000-0000-4000-8000-000000000002"
	apiCheckRule = "1a2b3c4d-1111-4222-8333-444455556666"
)

type apiCheckDocument struct {
	call      string
	Query     string                 `json:"query"`
	Variables map[string]interface{} `json:"variables,omitempty"`
}

type apiCheckCall struct {
	name string
	run  func(ctx context.Context, c *Client) error
}

// apiCheckCalls is every method that reads through GraphQL, with the parameters that change its document or the types
// of its variables: no parameters, every filter, every preset.
func apiCheckCalls() []apiCheckCall {
	var calls []apiCheckCall
	add := func(name string, run func(ctx context.Context, c *Client) error) {
		calls = append(calls, apiCheckCall{name, run})
	}

	metrics := make([]string, 0, len(cdnReports)+2)
	for m := range cdnReports {
		metrics = append(metrics, m)
	}
	sort.Strings(metrics)
	metrics = append(metrics, CDNMetricWAF, CDNMetricWAFEvents)
	filters := []struct {
		name   string
		params *CDNMetricsParams
	}{
		{"no parameters", nil},
		{"every filter", &CDNMetricsParams{Minutes: 1440, IntervalSeconds: 300, Limit: 10, MinScore: 5, Country: "ES,US",
			ASN: "64496", StatusRange: "4xx", CacheStatus: "hit", DeviceType: "mobile", PathPrefix: "/static/"}},
		{"status list", &CDNMetricsParams{Minutes: 60, Status: "404,502"}},
	}
	for _, m := range metrics {
		for _, f := range filters {
			p := f.params
			add("CDN.GetMetrics "+m+", "+f.name, func(ctx context.Context, c *Client) error {
				_, err := c.CDN.GetMetrics(ctx, apiCheckZone, m, p)
				return err
			})
		}
	}
	add("CDN.TopJa4", func(ctx context.Context, c *Client) error {
		_, err := c.CDN.TopJa4(ctx, apiCheckZone, &CDNMetricsParams{Minutes: 60, Limit: 10})
		return err
	})

	for _, by := range []string{CDNSecurityByReason, CDNSecurityByRule, CDNSecurityByIP, CDNSecurityByASN, CDNSecurityByCountry,
		CDNSecurityByPath, CDNSecurityByUserAgent, CDNSecurityByPOP, CDNSecurityByJa4} {
		add("CDN.SecurityAnalytics by "+by, func(ctx context.Context, c *Client) error {
			_, err := c.CDN.SecurityAnalytics(ctx, apiCheckZone, by, nil)
			return err
		})
		add("CDN.SecurityAnalytics by "+by+", every filter", func(ctx context.Context, c *Client) error {
			_, err := c.CDN.SecurityAnalytics(ctx, apiCheckZone, by, &CDNSecurityAnalyticsParams{
				Minutes: 1440, Action: CDNSecurityActionBlocked, Reason: "waf", RuleUUID: apiCheckRule, Limit: 100})
			return err
		})
	}
	add("CDN.SecurityTimeline", func(ctx context.Context, c *Client) error {
		_, err := c.CDN.SecurityTimeline(ctx, apiCheckZone, nil)
		return err
	})
	add("CDN.SecurityTimeline, every filter", func(ctx context.Context, c *Client) error {
		_, err := c.CDN.SecurityTimeline(ctx, apiCheckZone, &CDNSecurityTimelineParams{
			Minutes: 43200, BucketSeconds: 3600, Action: CDNSecurityActionMonitored, Reason: "bot_js_score", RuleUUID: apiCheckRule})
		return err
	})

	end := time.Date(2026, 12, 15, 10, 0, 0, 500000000, time.UTC)
	start := end.Add(-10 * time.Minute)
	port, ttl, size, yes := 443, 64, 1500, true
	add("DDoSMitigation.QueryTrafficCapture", func(ctx context.Context, c *Client) error {
		_, err := c.DDoSMitigation.QueryTrafficCapture(ctx, &DDoSTrafficCaptureRequest{StartTime: start, EndTime: end, DestinationIP: "192.0.2.10"})
		return err
	})
	add("DDoSMitigation.QueryTrafficCapture, every filter", func(ctx context.Context, c *Client) error {
		_, err := c.DDoSMitigation.QueryTrafficCapture(ctx, &DDoSTrafficCaptureRequest{
			StartTime: start, EndTime: end, DestinationIP: "192.0.2.0/24",
			IncludeSrcIPs: []string{"198.51.100.1"}, ExcludeSrcIPs: []string{"198.51.100.2"},
			IncludeSrcPorts: []int{53}, ExcludeSrcPorts: []int{123}, IncludeDstPorts: []int{443}, ExcludeDstPorts: []int{22},
			MinSrcPort: &port, MaxSrcPort: &port, MinDstPort: &port, MaxDstPort: &port,
			IncludeProtocols: []string{"tcp", "udp"}, ExcludeProtocols: []string{"icmp"},
			IncludeActions: []string{"drop"}, ExcludeActions: []string{"pass"},
			IncludeTCPFlags: []string{"syn"}, ExcludeTCPFlags: []string{"ack"},
			MinPacketLen: &size, MaxPacketLen: &size, MinTTL: &ttl, MaxTTL: &ttl, HasPayload: &yes, Limit: 100,
		})
		return err
	})
	for _, interval := range []string{"10s", "30s", "1m", "5m", "15m", "1h"} {
		add("DDoSMitigation.GetTrafficStats "+interval, func(ctx context.Context, c *Client) error {
			_, err := c.DDoSMitigation.GetTrafficStats(ctx, &DDoSTrafficStatsRequest{
				StartTime: start, EndTime: end, DestinationIPs: []string{"192.0.2.10"}, Interval: interval})
			return err
		})
	}

	for _, r := range []string{"1h", "3h", "6h", "12h", "24h", "3d", "7d", "30d"} {
		add("Kubernetes.GetMetrics "+r, func(ctx context.Context, c *Client) error {
			_, err := c.Kubernetes.GetMetrics(ctx, apiCheckUUID, r)
			return err
		})
		add("ManagedDatabases.GetMetrics "+r, func(ctx context.Context, c *Client) error {
			_, err := c.ManagedDatabases.GetMetrics(ctx, apiCheckUUID, &ManagedDatabaseMetricsOptions{TimeRange: r, Metrics: []string{"cpu"}})
			return err
		})
	}
	add("Kubernetes.GetNodeMetrics", func(ctx context.Context, c *Client) error {
		_, err := c.Kubernetes.GetNodeMetrics(ctx, apiCheckUUID, "worker-1", "1h")
		return err
	})
	add("ManagedDatabases.GetMetrics, no options", func(ctx context.Context, c *Client) error {
		_, err := c.ManagedDatabases.GetMetrics(ctx, apiCheckUUID, nil)
		return err
	})

	add("ObjectStorage.GetUsage", func(ctx context.Context, c *Client) error {
		_, err := c.ObjectStorage.GetUsage(ctx, nil)
		return err
	})
	add("ObjectStorage.GetUsage, every option", func(ctx context.Context, c *Client) error {
		_, err := c.ObjectStorage.GetUsage(ctx, &ObjectStorageUsageOptions{Period: "2026-11", ProjectID: 1, Tier: "standard", Tags: []string{"env", "team=web"}})
		return err
	})
	add("ObjectStorage.ListEventDeliveries", func(ctx context.Context, c *Client) error {
		_, err := c.ObjectStorage.ListEventDeliveries(ctx, apiCheckUUID, nil)
		return err
	})
	add("ObjectStorage.ListEventDeliveries, every option", func(ctx context.Context, c *Client) error {
		_, err := c.ObjectStorage.ListEventDeliveries(ctx, apiCheckUUID, &ObjectStorageEventDeliveryOptions{Status: "failed", Limit: 10, Before: 1765792800000})
		return err
	})
	for _, r := range []string{"", "H1", "H3", "H6", "H12", "H24", "D3", "D7", "D30"} {
		add("ObjectStorage.GetBucketMetrics "+r, func(ctx context.Context, c *Client) error {
			_, err := c.ObjectStorage.GetBucketMetrics(ctx, apiCheckUUID, r)
			return err
		})
		if r == "" {
			continue
		}
		add("NATGateway.GetMetricsRange "+r, func(ctx context.Context, c *Client) error {
			_, err := c.NATGateway.GetMetricsRange(ctx, apiCheckUUID, r)
			return err
		})
	}
	add("NATGateway.GetBandwidthUsage", func(ctx context.Context, c *Client) error {
		_, err := c.NATGateway.GetBandwidthUsage(ctx, apiCheckUUID)
		return err
	})
	add("Baremetal.BMCSensors", func(ctx context.Context, c *Client) error {
		_, err := c.Baremetal.BMCSensors(ctx, apiCheckUUID)
		return err
	})
	return calls
}

// apiCheckDocuments runs every call against a recorder and returns the documents they sent, each once. The recorder
// answers no data, so a call stops after its first request: only that request matters.
func apiCheckDocuments(t *testing.T) []apiCheckDocument {
	t.Helper()
	var (
		mu       sync.Mutex
		recorded []apiCheckDocument
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/graphql" {
			_, _ = io.WriteString(w, `[]`)
			return
		}
		var d apiCheckDocument
		if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
			t.Errorf("GraphQL body: %v", err)
		}
		mu.Lock()
		recorded = append(recorded, d)
		mu.Unlock()
		_, _ = io.WriteString(w, `{"data":null}`)
	}))
	defer srv.Close()
	c, err := NewClient("recorder", WithBaseURL(srv.URL), WithMaxRetries(0))
	if err != nil {
		t.Fatal(err)
	}
	var docs []apiCheckDocument
	seen := map[string]bool{}
	for _, call := range apiCheckCalls() {
		mu.Lock()
		recorded = nil
		mu.Unlock()
		_ = call.run(context.Background(), c) // the answer is empty: the call fails after its request, which is fine
		mu.Lock()
		sent := recorded
		mu.Unlock()
		if len(sent) == 0 {
			t.Errorf("%s sent no GraphQL request", call.name)
		}
		for _, d := range sent {
			key, _ := json.Marshal(d)
			if seen[string(key)] {
				continue
			}
			seen[string(key)] = true
			d.call = call.name
			docs = append(docs, d)
		}
	}
	return docs
}

func TestAPIAcceptsTheSDKQueries(t *testing.T) {
	base := strings.TrimRight(os.Getenv("CUBEPATH_API_CHECK_URL"), "/")
	if base == "" {
		t.Skip("CUBEPATH_API_CHECK_URL is not set")
	}
	docs := apiCheckDocuments(t)
	httpClient := &http.Client{Timeout: 30 * time.Second}
	for _, d := range docs {
		answer, err := apiCheckSend(httpClient, base+"/graphql", d)
		if err != nil {
			t.Errorf("%s: %v", d.call, err)
			continue
		}
		for _, e := range answer.Errors {
			if len(e.Path) == 0 {
				t.Errorf("%s: the API refuses the document: %s (%s)\n  query: %s\n  variables: %v",
					d.call, e.Message, e.Extensions.Code, d.Query, d.Variables)
			}
		}
	}
	t.Logf("%d documents checked against %s", len(docs), base)
}

type apiCheckAnswer struct {
	Errors []struct {
		Message    string        `json:"message"`
		Path       []interface{} `json:"path"`
		Extensions struct {
			Code string `json:"code"`
		} `json:"extensions"`
	} `json:"errors"`
}

// apiCheckSend posts one document with no credential (X-Requested-With is the CSRF header of a request without one)
// and waits out a 429 of the limiter of anonymous callers.
func apiCheckSend(httpClient *http.Client, url string, d apiCheckDocument) (*apiCheckAnswer, error) {
	body, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		req.Header.Set("X-CubePath-Client", clientName)
		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		raw, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusTooManyRequests && attempt < 3 {
			wait, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
			if wait <= 0 || wait > 60 {
				wait = 60
			}
			time.Sleep(time.Duration(wait) * time.Second)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, raw)
		}
		var answer apiCheckAnswer
		if err := json.Unmarshal(raw, &answer); err != nil {
			return nil, fmt.Errorf("the answer is not GraphQL JSON: %v: %s", err, raw)
		}
		return &answer, nil
	}
}
