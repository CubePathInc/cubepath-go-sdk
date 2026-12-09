package cubepath

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func rateLimitClient(t *testing.T, retryAfter string, calls *int32, status int) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(calls, 1) > 1 && status == 200 {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{}`))
			return
		}
		if retryAfter != "" {
			w.Header().Set("Retry-After", retryAfter)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"You can release at most 3 floating IPs per day"}`))
	}))
	t.Cleanup(srv.Close)
	c, err := NewClient("token", WithBaseURL(srv.URL), WithMaxRetries(2), WithRetryWaitMin(time.Millisecond), WithRetryWaitMax(5*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestRateLimitLongRetryAfterIsNotRetried(t *testing.T) {
	var calls int32
	c := rateLimitClient(t, "86400", &calls, 429)
	resp, err := c.doRequest(context.Background(), http.MethodDelete, "/floating_ips/x", nil)
	if resp != nil {
		resp.Body.Close()
	}
	if err == nil {
		t.Fatal("expected an error")
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1", calls)
	}
	if !IsRateLimited(err) || !strings.Contains(err.Error(), "You can release at most 3 floating IPs per day") || strings.Contains(err.Error(), "max retries") {
		t.Errorf("unexpected error: %v", err)
	}
	var ae *APIError
	if !errors.As(err, &ae) || ae.RetryAfter != 86400*time.Second {
		t.Errorf("RetryAfter not kept: %v", err)
	}
}

func TestRateLimitShortRetryAfterIsHonoured(t *testing.T) {
	var calls int32
	c := rateLimitClient(t, "1", &calls, 200)
	start := time.Now()
	resp, err := c.doRequest(context.Background(), http.MethodGet, "/x", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if calls != 2 || time.Since(start) < time.Second {
		t.Errorf("calls = %d, elapsed = %v", calls, time.Since(start))
	}
}

func TestRateLimitExhaustedKeepsDetail(t *testing.T) {
	var calls int32
	c := rateLimitClient(t, "", &calls, 429)
	resp, err := c.doRequest(context.Background(), http.MethodGet, "/x", nil)
	if resp != nil {
		resp.Body.Close()
	}
	if calls != 3 {
		t.Errorf("calls = %d, want 3", calls)
	}
	if err == nil || !IsRateLimited(err) || !strings.Contains(err.Error(), "429") || !strings.Contains(err.Error(), "per day") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestZoneVerifyResponseDetail(t *testing.T) {
	cases := map[string]string{
		`{"verified":false,"detail":"TXT record not found"}`:            "TXT record not found",
		`{"verified":false,"detail":[{"msg":"bad domain","type":"x"}]}`: "bad domain",
		`{"verified":false,"detail":{"message":"nested"}}`:              "nested",
		`{"verified":false,"message":"legacy"}`:                         "legacy",
		`{"verified":true,"next_check_at":"2026-01-01T00:00:00Z"}`:      "",
	}
	for in, want := range cases {
		var r ZoneVerifyResponse
		if err := json.Unmarshal([]byte(in), &r); err != nil {
			t.Fatal(err)
		}
		if r.Message != want {
			t.Errorf("%s: Message = %q, want %q", in, r.Message, want)
		}
	}
}

func TestDNSZoneVerificationTXT(t *testing.T) {
	var z DNSZone
	if err := json.Unmarshal([]byte(`{"uuid":"z","verification_txt_name":"_cubepath-verify.example.com","verification_txt_value":"abc"}`), &z); err != nil {
		t.Fatal(err)
	}
	if z.VerificationTXTName == nil || *z.VerificationTXTName != "_cubepath-verify.example.com" || *z.VerificationTXTValue != "abc" {
		t.Errorf("unexpected zone: %+v", z)
	}
	var none DNSZone
	_ = json.Unmarshal([]byte(`{"uuid":"z","verification_txt_name":null,"verification_txt_value":null}`), &none)
	if none.VerificationTXTName != nil || none.VerificationTXTValue != nil {
		t.Error("null must stay nil")
	}
}
