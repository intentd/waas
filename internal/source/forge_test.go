package source

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// forgeServer answers a forge's pull request calls: open lists what is
// open from the head; each call is logged, its body decoded.
type forgeServer struct {
	open  string
	calls []string
	sent  map[string]string
	auth  string
}

func (f *forgeServer) handler(t *testing.T, created string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls = append(f.calls, r.Method+" "+r.URL.RequestURI())
		f.auth = r.Header.Get("Authorization") + r.Header.Get("PRIVATE-TOKEN")
		if r.Body != nil && r.Method != http.MethodGet {
			if err := json.NewDecoder(r.Body).Decode(&f.sent); err != nil {
				t.Error(err)
			}
		}
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(f.open))
			return
		}
		_, _ = w.Write([]byte(created))
	})
}

var pr = PullRequest{Repository: "acme/gitops", Head: "waas/production/api-production", Base: "main", Title: "t", Body: "b"}

func TestGitHub_OpensOne(t *testing.T) {
	f := &forgeServer{open: `[]`}
	srv := httptest.NewServer(f.handler(t, `{"html_url":"https://github.com/acme/gitops/pull/7"}`))
	defer srv.Close()
	u, err := GitHub{API: srv.URL, Token: "tok"}.Propose(context.Background(), pr)
	if err != nil || u != "https://github.com/acme/gitops/pull/7" {
		t.Fatalf("%q %v", u, err)
	}
	want := []string{
		"GET /repos/acme/gitops/pulls?base=main&head=acme%3Awaas%2Fproduction%2Fapi-production&state=open",
		"POST /repos/acme/gitops/pulls",
	}
	if strings.Join(f.calls, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls:\n%s", strings.Join(f.calls, "\n"))
	}
	if f.sent["head"] != pr.Head || f.sent["base"] != "main" || f.sent["title"] != "t" || f.sent["body"] != "b" || f.auth != "Bearer tok" {
		t.Errorf("sent %v, auth %q", f.sent, f.auth)
	}
}

// One open from the head already is updated, not doubled.
func TestGitHub_UpdatesTheOpenOne(t *testing.T) {
	f := &forgeServer{open: `[{"number":7,"html_url":"https://github.com/acme/gitops/pull/7"}]`}
	srv := httptest.NewServer(f.handler(t, `{"html_url":"https://github.com/acme/gitops/pull/7"}`))
	defer srv.Close()
	u, err := GitHub{API: srv.URL}.Propose(context.Background(), pr)
	if err != nil || u != "https://github.com/acme/gitops/pull/7" {
		t.Fatalf("%q %v", u, err)
	}
	if f.calls[1] != "PATCH /repos/acme/gitops/pulls/7" || f.sent["head"] != "" || f.sent["title"] != "t" {
		t.Errorf("calls %v, sent %v", f.calls, f.sent)
	}
}

func TestGitLab_OpensAndUpdates(t *testing.T) {
	f := &forgeServer{open: `[]`}
	srv := httptest.NewServer(f.handler(t, `{"web_url":"https://gitlab.com/acme/gitops/-/merge_requests/3"}`))
	defer srv.Close()
	g := GitLab{API: srv.URL, Token: "tok"}
	u, err := g.Propose(context.Background(), pr)
	if err != nil || u != "https://gitlab.com/acme/gitops/-/merge_requests/3" {
		t.Fatalf("%q %v", u, err)
	}
	if f.calls[0] != "GET /projects/acme%2Fgitops/merge_requests?source_branch=waas%2Fproduction%2Fapi-production&state=opened&target_branch=main" ||
		f.calls[1] != "POST /projects/acme%2Fgitops/merge_requests" {
		t.Errorf("calls:\n%s", strings.Join(f.calls, "\n"))
	}
	if f.sent["source_branch"] != pr.Head || f.sent["target_branch"] != "main" || f.sent["description"] != "b" || f.auth != "tok" {
		t.Errorf("sent %v, auth %q", f.sent, f.auth)
	}

	f.open, f.calls = `[{"iid":3}]`, nil
	if _, err := g.Propose(context.Background(), pr); err != nil {
		t.Fatal(err)
	}
	if f.calls[1] != "PUT /projects/acme%2Fgitops/merge_requests/3" {
		t.Errorf("calls %v", f.calls)
	}
}

func TestPropose_RefusedIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message":"Resource not accessible by integration"}`, http.StatusForbidden)
	}))
	defer srv.Close()
	_, err := GitHub{API: srv.URL}.Propose(context.Background(), pr)
	if err == nil || !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "not accessible") {
		t.Errorf("want GitHub's refusal: %v", err)
	}
}

// Find names the open one, changing nothing; none open, "".
func TestFind(t *testing.T) {
	f := &forgeServer{open: `[{"number":7,"iid":7,"html_url":"https://gh/pull/7","web_url":"https://gl/mr/7"}]`}
	srv := httptest.NewServer(f.handler(t, `{}`))
	defer srv.Close()
	for _, p := range []Proposer{GitHub{API: srv.URL}, GitLab{API: srv.URL}} {
		f.calls = nil
		u, err := p.Find(context.Background(), pr)
		if err != nil || (u != "https://gh/pull/7" && u != "https://gl/mr/7") || len(f.calls) != 1 || !strings.HasPrefix(f.calls[0], "GET ") {
			t.Errorf("%T: %q %v, calls %v", p, u, err, f.calls)
		}
	}
	f.open = `[]`
	if u, err := (GitHub{API: srv.URL}).Find(context.Background(), pr); err != nil || u != "" {
		t.Errorf("none open: %q %v", u, err)
	}
}
