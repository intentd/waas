package deliver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/intentd/waas/internal/gitops"
	"github.com/intentd/waas/internal/services"
)

// A build with Paths is kept while none of them changed since the commit
// the image it runs was built from; else it builds, as one without does.
func TestRun_Paths(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		set     func(*Request, *fakes)
		outcome Outcome
	}{
		"unchanged files": {func(*Request, *fakes) {}, Unchanged},
		"changed files":   {func(_ *Request, f *fakes) { f.changed = 1 }, Built},
		"no paths":        {func(r *Request, _ *fakes) { r.Paths = nil }, Built},
		"not a waas tag":  {nil, Built},
	} {
		t.Run(name, func(t *testing.T) {
			r, d, f := setup(t, "build-5-sha-bbbbbbb")
			r.Paths = []string{"api", "libs/shared"}
			if tc.set == nil {
				writeProduction(t, d, "18.7-system-trixie")
			} else {
				tc.set(&r, f)
			}
			res, err := Run(ctx, nil, r, d, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if res.Outcome != tc.outcome {
				t.Fatalf("outcome %s, want %s", res.Outcome, tc.outcome)
			}
			if tc.outcome != Unchanged {
				return
			}
			if len(f.log) != 0 || res.Image.Tag != "build-1-sha-aaaaaaa" || res.How != "unchanged, its paths haven't changed" {
				t.Errorf("did %v, %+v", f.log, res)
			}
			if got := strings.Join(f.compared[0], " "); got != "aaaaaaa "+commit+" api libs/shared" {
				t.Errorf("compared %s", got)
			}
		})
	}
}

// writeProduction sets what production's api runs.
func writeProduction(t *testing.T, d Deps, tag string) {
	t.Helper()
	file := filepath.Join(d.GitOpsDir, "environment", "production", "backend.yaml")
	if err := os.WriteFile(file, []byte("services:\n  api-production:\n    tag: "+tag+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Values that hold the whole image keep it only when it's in this
// registry: one from elsewhere was never built here.
func TestRun_PathsOtherRegistry(t *testing.T) {
	for held, want := range map[string]Outcome{
		reg + "/api-production:build-1-sha-aaaaaaa":          Unchanged,
		"other.example/p/api-production:build-1-sha-aaaaaaa": Built,
	} {
		r, d, _ := setup(t, "build-5-sha-bbbbbbb")
		r.Paths = []string{"api"}
		r.Target.Tag, r.Target.Ref = "", gitops.Path{"services", "api-production", "image"}.String()
		file := filepath.Join(d.GitOpsDir, "environment", "production", "backend.yaml")
		if err := os.WriteFile(file, []byte("services:\n  api-production:\n    image: "+held+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if res, err := Run(context.Background(), nil, r, d, nil, nil); err != nil || res.Outcome != want {
			t.Errorf("%s: %v, %+v", held, err, res)
		}
	}
}

// Promotion compares only the paths.
func TestRun_PathsPromote(t *testing.T) {
	r, d, f := setup(t, "build-5-sha-bbbbbbb")
	r.Paths = []string{"api"}
	r.Promote = &Source{Service: "api-staging", Environment: "staging", Repository: reg + "/api-staging"}
	r.Promote.Target, _ = gitops.DefaultTarget("api-staging", "staging")
	res, err := Run(context.Background(), nil, r, d, nil, nil)
	if err != nil || res.Outcome != Promoted {
		t.Fatalf("%v, %+v", err, res)
	}
	if got := strings.Join(f.compared[0], " "); got != "bbbbbbb "+commit+" api" {
		t.Errorf("compared %s", got)
	}
}

// Preview decides as Run does, and a plan made so is followed.
func TestPreview_Paths(t *testing.T) {
	ctx := context.Background()
	r, d, f := setup(t, "build-5-sha-bbbbbbb")
	r.Paths = []string{"api"}
	c, err := Preview(ctx, r, d)
	if err != nil {
		t.Fatal(err)
	}
	if c.Action != services.Unchanged || c.Current != "build-1-sha-aaaaaaa" || c.Next != "build-1-sha-aaaaaaa" ||
		!strings.Contains(c.Reason, "built from api as they are at ccccccc") {
		t.Errorf("got %+v", c)
	}
	r.Planned = &c.Change
	res, err := Run(ctx, nil, r, d, nil, nil)
	if err != nil || res.Outcome != Unchanged || len(f.log) != 0 {
		t.Errorf("as planned: %v, %+v, did %v", err, res, f.log)
	}

	f.changed = 1
	if c, err := Preview(ctx, r, d); err != nil || c.Action != services.Build || c.Next != tag {
		t.Errorf("changed: %v, %+v", err, c)
	}
}

func TestRequest_Compares(t *testing.T) {
	for r, want := range map[*Request]bool{
		{}:                       false,
		{Paths: []string{"api"}}: true,
		{Promote: &Source{}}:     true,
	} {
		if r.Compares() != want {
			t.Errorf("%+v: %v", *r, !want)
		}
	}
}
