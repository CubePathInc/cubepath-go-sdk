package cubepath

import (
	"context"
	"encoding/json"
	"testing"
)

func TestGetZoneDecodesCacheBotAndSecurity(t *testing.T) {
	var rec recorded
	c := newTestClient(t, 200, `{"uuid":"z1","cache_limits":{"max_object_bytes":104857600,"min_rule_ttl_seconds":null,"cache_rules":{"max":10},"cache_key":{"level":"lists","max_query_params":50,"max_vary_headers":3},"stale":{"max_grace_seconds":60,"max_stale_if_error_seconds":null},"purge":{"per_hour":100,"heavy_per_hour":5},"quota_bytes":null,"analytics_days":7},"bot_protection":{"mode":"log","ai_crawlers":"block","available":true,"log_available":false},"security":{"level":"medium","level_effective":"under_attack","available":true,"lists":{"low":["cp-firehol1"],"medium":["cp-tor","cp-offenders"]}}}`, &rec)
	z, err := c.CDN.GetZone(context.Background(), "z1")
	if err != nil {
		t.Fatal(err)
	}
	cl := z.CacheLimits
	if cl == nil || cl.MaxObjectBytes == nil || *cl.MaxObjectBytes != 104857600 || cl.MinRuleTTLSeconds != nil ||
		cl.CacheRules.Max == nil || *cl.CacheRules.Max != 10 || cl.CacheRules.Used != nil ||
		cl.CacheKey.Level != "lists" || cl.CacheKey.MaxVaryHeaders != 3 ||
		*cl.Stale.MaxGraceSeconds != 60 || cl.Stale.MaxStaleIfErrorSeconds != nil ||
		*cl.Purge.PerHour != 100 || *cl.Purge.HeavyPerHour != 5 || cl.QuotaBytes != nil || *cl.AnalyticsDays != 7 {
		t.Errorf("unexpected cache limits: %+v", cl)
	}
	if b := z.BotProtection; b == nil || b.Mode != "log" || b.AICrawlers != "block" || !b.Available || b.LogAvailable {
		t.Errorf("unexpected bot protection: %+v", b)
	}
	if s := z.Security; s == nil || s.Level != "medium" || s.LevelEffective != "under_attack" || !s.Available || len(s.Lists["medium"]) != 2 {
		t.Errorf("unexpected security: %+v", s)
	}
}

func TestGetCacheLimitsUsage(t *testing.T) {
	var rec recorded
	c := newTestClient(t, 200, `{"max_object_bytes":null,"cache_rules":{"max":5,"used":2},"purge":{"per_hour":10,"heavy_per_hour":null,"used_last_hour":3,"heavy_used_last_hour":1},"quota_bytes_used":null}`, &rec)
	l, err := c.CDN.GetCacheLimits(context.Background(), "z1")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Path != "/cdn/zones/z1/cache-limits" || rec.Method != "GET" {
		t.Errorf("unexpected request %s %s", rec.Method, rec.Path)
	}
	if *l.CacheRules.Used != 2 || *l.Purge.UsedLastHour != 3 || *l.Purge.HeavyUsedLastHour != 1 || l.QuotaBytesUsed != nil || l.MaxObjectBytes != nil {
		t.Errorf("unexpected limits: %+v", l)
	}
}

func TestUpdateZoneOmitsSecurityFieldsWhenUnset(t *testing.T) {
	var rec recorded
	c := newTestClient(t, 200, `{"uuid":"z1"}`, &rec)
	name := "n"
	if _, err := c.CDN.UpdateZone(context.Background(), "z1", &UpdateCDNZoneRequest{Name: &name}); err != nil {
		t.Fatal(err)
	}
	if len(rec.Body) != 1 {
		t.Errorf("unexpected body: %v", rec.Body)
	}
}

func TestRuleActionConstantsMatchAPI(t *testing.T) {
	cfg, _ := json.Marshal(map[string]string{"action": CDNFirewallActionChallenge})
	if string(cfg) != `{"action":"challenge"}` {
		t.Errorf("unexpected config %s", cfg)
	}
	if CDNBypassSkipBotProtection != "bot_protection" || CDNBypassSkipReputation != "reputation" || CDNMetricTopJa4 != "top-ja4" {
		t.Error("constants drifted from the API values")
	}
}
