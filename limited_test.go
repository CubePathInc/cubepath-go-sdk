package cubepath

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func limitedClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := NewClient("tok", WithBaseURL(srv.URL), WithMaxRetries(0))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestLimitedHeaderIsSticky(t *testing.T) {
	calls := 0
	c := limitedClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.Header().Set("X-CubePath-Limited", "projects")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"detail":"nope"}`))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	})
	if c.Limited() {
		t.Fatal("limited before any answer")
	}
	if _, err := c.Projects.List(context.Background()); !IsForbidden(err) {
		t.Fatalf("want a 403 APIError, got %v", err)
	}
	if !c.Limited() {
		t.Fatal("the header of a 403 was not noted")
	}
	if _, err := c.Projects.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !c.Limited() {
		t.Fatal("limited went back to false")
	}
}

func TestNotLimitedWithoutHeader(t *testing.T) {
	c := limitedClient(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`[]`)) })
	if _, err := c.Projects.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c.Limited() {
		t.Fatal("limited without the header")
	}
}

func TestGetNotFoundIsTyped(t *testing.T) {
	for _, limited := range []bool{false, true} {
		c := limitedClient(t, func(w http.ResponseWriter, r *http.Request) {
			if limited {
				w.Header().Set("X-CubePath-Limited", "projects")
			}
			_, _ = w.Write([]byte(`[]`))
		})
		// The first call teaches the client whether the token is limited.
		_, _ = c.Projects.List(context.Background())
		for name, err := range map[string]error{
			"vps":     func() error { _, err := c.VPS.Get(context.Background(), 7); return err }(),
			"project": func() error { _, err := c.Projects.Get(context.Background(), 7); return err }(),
		} {
			if !IsNotFound(err) {
				t.Fatalf("%s limited=%v: want IsNotFound, got %v", name, limited, err)
			}
			if got := strings.Contains(err.Error(), "outside the projects"); got != limited {
				t.Fatalf("%s limited=%v: hint present=%v (%v)", name, limited, got, err)
			}
		}
	}
}

func TestAccountMe(t *testing.T) {
	c := limitedClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/account/me" {
			t.Errorf("path %s", r.URL.Path)
		}
		w.Header().Set("X-CubePath-Limited", "projects")
		_, _ = w.Write([]byte(`{"id":3,"username":"u","email":"u@example.com","role":"collaborator","active_organization_id":9,` +
			`"project_access":{"mode":"selected","projects":[{"id":5,"name":"web","role":"editor"},{"id":6,"name":"db","role":null}],"token_limited":true,"may_spend":false}}`))
	})
	me, err := c.Account.Me(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	pa := me.ProjectAccess
	if pa == nil || pa.Mode != "selected" || !pa.TokenLimited || len(pa.Projects) != 2 || pa.Projects[0].Role != "editor" || pa.Projects[1].Role != "" || pa.MaySpend == nil || *pa.MaySpend {
		t.Fatalf("unexpected project access: %+v", pa)
	}
	if !c.Limited() {
		t.Fatal("Me did not note the header")
	}
}
