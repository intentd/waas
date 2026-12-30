package metrics

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/intentd/waas/internal/ci"
	"github.com/intentd/waas/internal/dashboard"
)

var delivery = Delivery{Service: "api-staging", Environment: "staging", Status: "success", Duration: 95, ImageTag: "build-12-sha-0bf6e22"}

// gh is GitHub Actions running acme/api's run 77, with env over it.
func gh(env map[string]string) ci.GitHub {
	return ci.GitHub{Getenv: func(k string) string {
		if v, ok := env[k]; ok {
			return v
		}
		return map[string]string{"GITHUB_SHA": "0bf6e22aaaa", "GITHUB_ACTOR": "dev", "GITHUB_RUN_ID": "77",
			"GITHUB_REPOSITORY": "acme/api", "GITHUB_SERVER_URL": "https://github.com"}[k]
	}}
}

// A record carries the delivery, and the run's commit, author and links.
func TestSettings_Record(t *testing.T) {
	var got map[string]any
	var key string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
	}))
	defer srv.Close()
	_, recorded, err := Settings{URL: srv.URL, Key: "k"}.Record(context.Background(), gh(nil), delivery)
	if err != nil || !recorded {
		t.Fatal(recorded, err)
	}
	if key != "Bearer k" || got["commit_hash"] != "0bf6e22" || got["commit_author"] != "dev" || got["run_id"] != "77" ||
		got["run_url"] != "https://github.com/acme/api/actions/runs/77" || got["duration_seconds"] != float64(95) ||
		got["service"] != "api-staging" || got["triggered_by"] != "dev" {
		t.Fatalf("key %q, sent %v", key, got)
	}

	if _, recorded, err := (Settings{}).Record(context.Background(), gh(nil), delivery); err != nil || recorded {
		t.Errorf("no endpoint records nothing: %v, %v", recorded, err)
	}
}

// Without a key, the CI's OIDC token is sent, for waas; IDToken, when
// set, is sent as is.
func TestSettings_Record_OIDC(t *testing.T) {
	var authz string
	api := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		authz = r.Header.Get("Authorization")
	}))
	defer api.Close()
	var audience string
	tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		audience = r.URL.Query().Get("audience")
		_, _ = w.Write([]byte(`{"value":"from-github"}`))
	}))
	defer tokens.Close()
	c := gh(map[string]string{"ACTIONS_ID_TOKEN_REQUEST_URL": tokens.URL + "/?x=1", "ACTIONS_ID_TOKEN_REQUEST_TOKEN": "req"})
	record := func(s Settings) {
		t.Helper()
		s.URL = api.URL
		if _, _, err := s.Record(context.Background(), c, delivery); err != nil {
			t.Fatal(err)
		}
	}
	record(Settings{})
	if authz != "Bearer from-github" || audience != "waas" {
		t.Fatalf("Authorization %q, audience %q", authz, audience)
	}
	record(Settings{IDToken: "from-gitlab"})
	if authz != "Bearer from-gitlab" {
		t.Fatalf("Authorization %q", authz)
	}
	record(Settings{IDToken: "from-gitlab", Key: "k"})
	if authz != "Bearer k" {
		t.Fatalf("a key is sent instead of a token: Authorization %q", authz)
	}
}

// URL is POSTed to as it is.
func TestSettings_Record_Endpoint(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
	}))
	defer srv.Close()
	if _, _, err := (Settings{URL: srv.URL + "/hooks/deliveries", Key: "k"}).Record(context.Background(), gh(nil), delivery); err != nil || path != "/hooks/deliveries" {
		t.Fatalf("path %q: %v", path, err)
	}
}

// The link is the URL the endpoint answers with, labelled with its name;
// ServiceLink, filled in, wins.
func TestSettings_Record_Link(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"url":"https://d.example/api-staging"}`))
	}))
	defer srv.Close()
	ctx := context.Background()
	want := dashboard.Link{Label: "Deliveries", Text: "api-staging in staging", URL: "https://d.example/api-staging"}
	if link, _, err := (Settings{URL: srv.URL, Key: "k"}).Record(ctx, gh(nil), delivery); err != nil || link != want {
		t.Errorf("the answer's link: %+v, %v", link, err)
	}
	s := Settings{URL: srv.URL, Name: "Grafana", Key: "k", ServiceLink: "https://g.example/{service}/{commit}"}
	if link, _, err := s.Record(ctx, gh(nil), delivery); err != nil || link.URL != "https://g.example/api-staging/0bf6e22" || link.Label != "Grafana deliveries" {
		t.Errorf("the template: %+v, %v", link, err)
	}
}
