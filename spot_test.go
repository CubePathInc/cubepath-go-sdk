package cubepath

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

const spotNoticeJSON = `{"id":"evt_6f1c2a0e8b1d4c639e1f0a5b7d3c9e11","type":"vps.spot.interruption_notice","created_at":"2026-12-10T10:00:00Z","data":{"vps_id":12345,"vps_name":"worker-7","project_id":7,"plan_name":"gp.small.spot","location":"us-mia-1","kubernetes":null,"interruption":{"id":"6f1c2a0e-8b1d-4c63-9e1f-0a5b7d3c9e11","action":"delete","state":"notified","notice_at":"2026-12-10T10:00:00Z","action_at":"2026-12-10T10:02:00Z","hard_stop_at":"2026-12-10T10:02:30Z","completed_at":null}},"delivery":{"id":"dlv_1","attempt":2}}`

func TestSpotPlanAndVPSBlock(t *testing.T) {
	var rec recorded
	c := newTestClient(t, 200, `[{"id":1,"vps":[{"id":12345,"name":"w","plan":{"plan_name":"gp.small.spot","spot":true},"spot":{"interruption":{"id":"u1","action":"delete","notice_at":"a","action_at":"b","hard_stop_at":"c"},"interruption_risk":"normal"}},{"id":2,"plan":{"plan_name":"gp.small"},"spot":null}]}]`, &rec)
	projects, err := c.VPS.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	a, b := projects[0].VPS[0], projects[0].VPS[1]
	if !a.Plan.Spot || a.Spot == nil || a.Spot.Interruption == nil || a.Spot.Interruption.ActionAt != "b" || a.Spot.InterruptionRisk != SpotRiskNormal {
		t.Fatalf("spot vps %+v", a)
	}
	if b.Plan.Spot || b.Spot != nil {
		t.Fatalf("normal vps %+v", b)
	}
}

func TestVPSSpotRoutes(t *testing.T) {
	var rec recorded
	c := newTestClient(t, 200, `{"interruption":null,"interruption_risk":"elevated"}`, &rec)
	out, err := c.VPS.Spot(context.Background(), 12345)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Method != http.MethodGet || rec.Path != "/vps/12345/spot" || out.Interruption != nil || out.InterruptionRisk != SpotRiskElevated {
		t.Fatalf("got %+v %+v", rec, out)
	}

	c = newTestClient(t, 200, `{"interruptions":[{"id":"u1","vps_id":12345,"vps_name":"w","plan_name":"gp.small.spot","location":"us-mia-1","project_id":7,"kubernetes":{"cluster_uuid":"c","pool_uuid":"p"},"action":"delete","state":"completed","notice_at":"a","action_at":"b","hard_stop_at":"c","completed_at":"d"}],"next_before":"x"}`, &rec)
	page, err := c.VPS.SpotInterruptions(context.Background(), 12345, &SpotInterruptionOptions{State: SpotStateCompleted, Limit: 10, Before: "2026-12-10T10:00:00Z", ProjectID: 9, VPSID: 3})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Path != "/vps/12345/spot/interruptions" || rec.Query != "before=2026-12-10T10%3A00%3A00Z&limit=10&state=completed" {
		t.Fatalf("got %+v", rec)
	}
	i := page.Interruptions[0]
	if i.Kubernetes == nil || i.Kubernetes.PoolUUID != "p" || i.CompletedAt == nil || *i.CompletedAt != "d" || page.NextBefore == nil || *page.NextBefore != "x" {
		t.Fatalf("decoded %+v", page)
	}

	if _, err := c.VPS.SpotInterruptions(context.Background(), 5, nil); err != nil || rec.Query != "" {
		t.Fatalf("nil options: %v %+v", err, rec)
	}
}

func TestSpotService(t *testing.T) {
	ctx := context.Background()
	var rec recorded
	c := newTestClient(t, 200, `{"interruptions":[],"next_before":null}`, &rec)
	page, err := c.Spot().ListInterruptions(ctx, &SpotInterruptionOptions{State: SpotStateNotified, ProjectID: 7, VPSID: 3, Since: "2026-12-01T00:00:00Z", Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Path != "/spot/interruptions" || rec.Query != "limit=200&project_id=7&since=2026-12-01T00%3A00%3A00Z&state=notified&vps_id=3" || page.NextBefore != nil {
		t.Fatalf("got %+v", rec)
	}

	c = newTestClient(t, 200, `{"generated_at":"g","window_days":30,"plans":[{"plan_name":"gp.small.spot","location":"us-mia-1","available":true,"interruptions_30d":3,"instance_months_30d":412.5,"interruption_rate_30d":0.0073,"interruption_band":"<5%"}]}`, &rec)
	capa, err := c.Spot().Capacity(ctx, &SpotCapacityOptions{Location: "us-mia-1", PlanName: "gp.small.spot"})
	if err != nil {
		t.Fatal(err)
	}
	p := capa.Plans[0]
	if rec.Path != "/spot/capacity" || rec.Query != "location=us-mia-1&plan_name=gp.small.spot" || capa.WindowDays != 30 ||
		!p.Available || p.Interruptions30d != 3 || p.InstanceMonths30d != 412.5 || p.InterruptionBand != "<5%" {
		t.Fatalf("got %+v %+v", rec, capa)
	}
	if _, err := c.Spot().Capacity(ctx, nil); err != nil || rec.Query != "" {
		t.Fatalf("nil options: %v %+v", err, rec)
	}
}

func TestSpotEventRules(t *testing.T) {
	ctx := context.Background()
	var rec recorded
	rule := `{"uuid":"r1","name":"failover","destination_uuid":"d1","destination_name":"Main","events":["vps.spot.interrupted"],"project_id":null,"enabled":true,"created_at":"x","updated_at":null}`
	c := newTestClient(t, 200, `[`+rule+`]`, &rec)
	list, err := c.Spot().ListEventRules(ctx)
	if err != nil || rec.Method != http.MethodGet || rec.Path != "/spot/event-rules" || len(list) != 1 || list[0].ProjectID != nil || !list[0].Enabled {
		t.Fatalf("list %v %+v %+v", err, rec, list)
	}

	c = newTestClient(t, 201, rule, &rec)
	out, err := c.Spot().CreateEventRule(ctx, &CreateSpotEventRuleRequest{Name: "failover", DestinationUUID: "d1", Events: []string{SpotEventInterrupted}})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Method != http.MethodPost || rec.Path != "/spot/event-rules" || rec.Body["destination_uuid"] != "d1" || out.UUID != "r1" {
		t.Fatalf("create %+v", rec)
	}
	if v, ok := rec.Body["project_id"]; !ok || v != nil {
		t.Fatalf("project_id must be sent as null: %v", rec.Body)
	}
	if _, ok := rec.Body["enabled"]; ok {
		t.Fatalf("enabled must be left out: %v", rec.Body)
	}

	c = newTestClient(t, 200, rule, &rec)
	off := false
	if _, err := c.Spot().UpdateEventRule(ctx, "r1", &UpdateSpotEventRuleRequest{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if rec.Method != http.MethodPut || rec.Path != "/spot/event-rules/r1" || rec.Body["enabled"] != false || len(rec.Body) != 1 {
		t.Fatalf("update %+v", rec)
	}

	c = newTestClient(t, 200, `{"detail":"ok"}`, &rec)
	if err := c.Spot().DeleteEventRule(ctx, "r1"); err != nil || rec.Method != http.MethodDelete || rec.Path != "/spot/event-rules/r1" {
		t.Fatalf("delete %v %+v", err, rec)
	}
}

func TestSpotEventDecodeAndSignature(t *testing.T) {
	var ev SpotEvent
	if err := json.Unmarshal([]byte(spotNoticeJSON), &ev); err != nil {
		t.Fatal(err)
	}
	in := ev.Data.Interruption
	if ev.Type != SpotEventInterruptionNotice || ev.Data.VPSID != 12345 || ev.Data.Kubernetes != nil || in == nil ||
		in.State != SpotStateNotified || in.CompletedAt != nil || in.HardStopAt != "2026-12-10T10:02:30Z" || ev.Delivery == nil || ev.Delivery.Attempt != 2 {
		t.Fatalf("decoded %+v", ev)
	}

	var risk SpotEvent
	if err := json.Unmarshal([]byte(`{"id":"evt_1","type":"vps.spot.interruption_risk","created_at":"t","data":{"vps_id":1,"vps_name":"n","project_id":7,"plan_name":"p","location":"us-mia-1","kubernetes":{"cluster_uuid":"c","pool_uuid":"p"},"risk":{"level":"elevated","since":"s"}}}`), &risk); err != nil {
		t.Fatal(err)
	}
	if risk.Data.Interruption != nil || risk.Data.Risk == nil || risk.Data.Risk.Level != SpotRiskElevated || risk.Data.Kubernetes == nil {
		t.Fatalf("risk %+v", risk)
	}

	// The signature is the one of the Object Storage events.
	secret, ts, body := "whsec_test", "1790000000", []byte(spotNoticeJSON)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	header := "v1=" + hex.EncodeToString(mac.Sum(nil))
	if err := VerifyStorageEventSignature(secret, ts, body, header, -1); err != nil {
		t.Fatal(err)
	}
	if err := VerifyStorageEventSignature(secret, ts, append(body, ' '), header, -1); err == nil {
		t.Fatal("a changed body must not verify")
	}
}

func TestEventDestinationVPSRulesCount(t *testing.T) {
	var rec recorded
	c := newTestClient(t, 200, `[{"uuid":"d1","name":"h","type":"webhook","payload_format":"cubepath","status":"active","rules_count":1,"vps_rules_count":2}]`, &rec)
	out, err := c.ObjectStorage.ListEventDestinations(context.Background())
	if err != nil || len(out) != 1 || out[0].VPSRulesCount != 2 || out[0].RulesCount != 1 {
		t.Fatalf("got %v %+v", err, out)
	}
}

func TestSpotDecodeInterruptedCancelledAndEscape(t *testing.T) {
	const base = `{"id":"evt_2","type":"%s","created_at":"2026-12-10T10:02:10Z","data":{"vps_id":12345,"vps_name":"worker-7","project_id":7,"plan_name":"gp.small.spot","location":"us-mia-1","kubernetes":null,"interruption":{"id":"6f1c2a0e-8b1d-4c63-9e1f-0a5b7d3c9e11","action":"delete","state":"%s","notice_at":"2026-12-10T10:00:00Z","action_at":"2026-12-10T10:02:00Z","hard_stop_at":"2026-12-10T10:02:30Z","completed_at":"2026-12-10T10:02:10Z"}}}`
	for _, tc := range []struct{ typ, state string }{
		{"vps.spot.interrupted", SpotStateCompleted},
		{"vps.spot.interrupted", SpotStateCompletedByCustomer},
		{"vps.spot.interruption_cancelled", SpotStateCancelled},
	} {
		var ev SpotEvent
		if err := json.Unmarshal([]byte(fmt.Sprintf(base, tc.typ, tc.state)), &ev); err != nil {
			t.Fatal(err)
		}
		in := ev.Data.Interruption
		if ev.Type != tc.typ || in == nil || in.State != tc.state || in.CompletedAt == nil || *in.CompletedAt != "2026-12-10T10:02:10Z" {
			t.Fatalf("%s/%s decoded %+v", tc.typ, tc.state, ev)
		}
	}

	var uri string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uri = r.RequestURI
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"detail":"ok"}`)
	}))
	t.Cleanup(srv.Close)
	c, err := NewClient("token", WithBaseURL(srv.URL), WithMaxRetries(0))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Spot().DeleteEventRule(context.Background(), "a/b c"); err != nil || uri != "/spot/event-rules/a%2Fb%20c" {
		t.Fatalf("uri %q err %v", uri, err)
	}
}

func TestSpotProjectIDNullAndKubernetesPlanSpot(t *testing.T) {
	var it SpotInterruption
	if err := json.Unmarshal([]byte(`{"id":"u","vps_id":1,"project_id":null}`), &it); err != nil || it.ProjectID != nil {
		t.Fatalf("null project_id: %v %+v", err, it)
	}
	if err := json.Unmarshal([]byte(`{"id":"u","vps_id":1,"project_id":7}`), &it); err != nil || it.ProjectID == nil || *it.ProjectID != 7 {
		t.Fatalf("project_id: %v %+v", err, it)
	}
	var d SpotEventData
	if err := json.Unmarshal([]byte(`{"vps_id":1,"project_id":null}`), &d); err != nil || d.ProjectID != nil {
		t.Fatalf("event null project_id: %v %+v", err, d)
	}
	var p KubernetesPlan
	if err := json.Unmarshal([]byte(`{"id":1,"name":"gp.small.spot","spot":true}`), &p); err != nil || !p.Spot {
		t.Fatalf("kubernetes plan spot: %v %+v", err, p)
	}
}
