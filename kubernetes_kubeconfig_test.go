package cubepath

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

func TestKubernetesRegenerateKubeconfig(t *testing.T) {
	var rec recorded
	c := newTestClient(t, 202, `{"detail":"Kubeconfig regeneration started","mode":"regenerate","base_generation":3}`, &rec)
	out, err := c.Kubernetes.RegenerateKubeconfig(context.Background(), "k1")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Method != http.MethodPost || rec.Path != "/kubernetes/k1/kubeconfig/regenerate" || rec.Body != nil {
		t.Fatalf("got %+v", rec)
	}
	if out.Mode != "regenerate" || out.BaseGeneration != 3 || out.Detail != "Kubeconfig regeneration started" {
		t.Fatalf("decoded %+v", out)
	}
}

func TestKubernetesRegenerateKubeconfigCooldownNotRetried(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Retry-After", "540")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"cooldown"}`))
	}))
	t.Cleanup(srv.Close)
	c, err := NewClient("token", WithBaseURL(srv.URL), WithMaxRetries(3))
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Kubernetes.RegenerateKubeconfig(context.Background(), "k1")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || !apiErr.IsRateLimited() || apiErr.RetryAfter != 540*time.Second {
		t.Fatalf("err = %#v", err)
	}
	if n := atomic.LoadInt32(&hits); n != 1 {
		t.Fatalf("sent %d times", n)
	}
}

func TestKubernetesClusterCredential(t *testing.T) {
	var rec recorded
	c := newTestClient(t, 200, `{"uuid":"k1","credential":{"generation":4,"issued_at":"2026-12-05T10:00:00Z","expires_at":null,"regenerating":false,"revoke_pending":true,"legacy_valid_until":null}}`, &rec)
	cl, err := c.Kubernetes.Get(context.Background(), "k1")
	if err != nil {
		t.Fatal(err)
	}
	cr := cl.Credential
	if cr == nil || cr.Generation != 4 || cr.IssuedAt == nil || *cr.IssuedAt != "2026-12-05T10:00:00Z" || cr.ExpiresAt != nil || !cr.RevokePending || cr.Regenerating {
		t.Fatalf("credential %+v", cr)
	}
}

func waitServer(t *testing.T, bodies []string) *Client {
	t.Helper()
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := int(atomic.AddInt32(&n, 1)) - 1
		if i >= len(bodies) {
			i = len(bodies) - 1
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(bodies[i]))
	}))
	t.Cleanup(srv.Close)
	c, err := NewClient("token", WithBaseURL(srv.URL), WithMaxRetries(0))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestKubernetesWaitKubeconfigRegenerated(t *testing.T) {
	c := waitServer(t, []string{
		`{"uuid":"k1","credential":{"generation":3,"regenerating":true}}`,
		`{"uuid":"k1","credential":{"generation":4,"regenerating":false}}`,
	})
	cl, err := c.Kubernetes.WaitKubeconfigRegenerated(context.Background(), "k1", 3, time.Millisecond)
	if err != nil || cl.Credential.Generation != 4 {
		t.Fatalf("cl=%+v err=%v", cl, err)
	}
}

func TestKubernetesWaitKubeconfigRegeneratedFailed(t *testing.T) {
	c := waitServer(t, []string{`{"uuid":"k1","credential":{"generation":3,"regenerating":false}}`})
	if _, err := c.Kubernetes.WaitKubeconfigRegenerated(context.Background(), "k1", 3, time.Millisecond); err == nil {
		t.Fatal("expected failure")
	}
}

func TestKubernetesWaitKubeconfigRegeneratedContext(t *testing.T) {
	c := waitServer(t, []string{`{"uuid":"k1","credential":{"generation":3,"regenerating":true}}`})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := c.Kubernetes.WaitKubeconfigRegenerated(ctx, "k1", 3, 5*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}

// A wait the rate limiter refuses because it would pass the deadline is context.DeadlineExceeded too.
func TestRateLimiterDeadlineIsDeadlineExceeded(t *testing.T) {
	c := waitServer(t, []string{`{"uuid":"k1"}`})
	c.rateLimiter = rate.NewLimiter(rate.Every(time.Hour), 1)
	if _, err := c.Kubernetes.Get(context.Background(), "k1"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := c.Kubernetes.Get(ctx, "k1"); !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Fatalf("err = %v, ctx err = %v", err, ctx.Err())
	}
}
