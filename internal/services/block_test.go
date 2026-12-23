package services

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const platform = `
metadata:
  environments: [ { name: production, branch: main } ]
repositories:
  shop: { project: { type: dotnet } }
services:
  - { repository: shop, name: api, registry: ghcr.io/acme/shop }
  - { repository: shop, name: web, environments: [production] }
  - { repository: other, name: billing }
`

func resolveBlock(t *testing.T, block string) (*Matrix, error) {
	t.Helper()
	files := map[string]string{"gitops/services/services.yaml": platform}
	if block != "" {
		files["repo/services.yaml"] = block
	}
	dir := writeFiles(t, files)
	r := Request{Catalog: filepath.Join(dir, "gitops/services/services"), Repository: "shop", Monorepo: true,
		Root: filepath.Join(dir, "gitops"), Local: filepath.Join(dir, "repo/services")}
	return Resolve(r)
}

// A repository's block says how its services are built; the platform's entry
// says where they go. Each service is the two together.
func TestBlock_Merges(t *testing.T) {
	m, err := resolveBlock(t, `
services:
  - name: api
    build: { dockerfile: api/Dockerfile, paths: [api] }
    tests: [ { name: unit, run: dotnet test } ]
  - name: web
    needs: [api]
`)
	if err != nil {
		t.Fatal(err)
	}
	api := m.All[0]
	if api.Name() != "api" || api.Registry() != "ghcr.io/acme/shop" {
		t.Errorf("the platform's registry lost: %v", api)
	}
	if o := api.fields(); o.Text("build.dockerfile") == "" && !strings.Contains(string(mustJSON(api)), "api/Dockerfile") {
		t.Errorf("the repository's build lost: %v", api)
	}
	if !strings.Contains(string(mustJSON(m.All[1])), `"needs"`) {
		t.Errorf("web's needs lost: %v", m.All[1])
	}
}

func TestBlock_Refuses(t *testing.T) {
	for name, tc := range map[string]struct{ block, want string }{
		"a platform field":    {"services:\n  - { name: api, registry: docker.io/x }\n", "registry is the platform's"},
		"where it goes":       {"services:\n  - { name: api, environments: [production] }\n", "environments is the platform's"},
		"not registered":      {"services:\n  - { name: ledger }\n", `"ledger" isn't registered for shop`},
		"another repository":  {"services:\n  - { name: billing }\n", `"billing" isn't registered for shop`},
		"the platform's keys": {"metadata: {}\nservices:\n  - { name: api }\n", "metadata is the platform's"},
		"a policy":            {"policy: {}\nservices:\n  - { name: api }\n", "policy is the platform's"},
		"a cycle":             {"services:\n  - { name: api, needs: [web] }\n  - { name: web, needs: [api] }\n", "cycle"},
	} {
		if _, err := resolveBlock(t, tc.block); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}

// No block is fine: the platform's entries deliver as they are.
func TestBlock_Optional(t *testing.T) {
	m, err := resolveBlock(t, "")
	if err != nil || len(m.All) != 2 {
		t.Fatalf("%v %v", err, m)
	}
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func TestParseWindowDates(t *testing.T) {
	f, err := Parse("services.yaml", []byte(`
policy:
  delivery_windows:
    on_violation: deny
    windows:
      - { schedule: "0 11 * * 1-5", duration: 2h, timezone: Europe/London }
      - schedule: "0 14 * * *"
        duration: 2h
        timezone: Europe/London
        message: "emergency rollouts for api service"
        dates: [ { from: "2026-12-22" } ]
services:
  - { name: api }
`))
	if err != nil || len(f.Policy.DeliveryWindows.Windows[1].Dates) != 1 {
		t.Fatalf("%v %+v", err, f)
	}
	_, err = Parse("services.yaml", []byte("policy:\n  delivery_windows:\n    windows:\n      - { schedule: '0 14 * * *', duration: 2h, dates: [ { from: nope } ] }\nservices:\n  - { name: api }\n"))
	if err == nil || !strings.Contains(err.Error(), "dates[0].from") {
		t.Errorf("a bad date: %v", err)
	}
}

// A block's defaults are what every service has in common: build.paths add up
// from the defaults to the service's own, tests merge by name.
func TestBlock_Defaults(t *testing.T) {
	m, err := resolveBlock(t, `
defaults:
  build: { paths: [Dockerfile, libs] }
  tests: [ { name: lint, run: make lint } ]
services:
  - { name: api, build: { paths: [apps/api] }, tests: [ { name: unit, run: dotnet test } ] }
  - { name: web }
`)
	if err != nil {
		t.Fatal(err)
	}
	paths := func(e Entry) []any { return pathsOf(e) }
	if got := paths(m.All[0]); len(got) != 3 || got[0] != "Dockerfile" || got[2] != "apps/api" {
		t.Errorf("api's paths: %v", got)
	}
	if got := paths(m.All[1]); len(got) != 2 || got[1] != "libs" {
		t.Errorf("web, with no block entry of its own, takes the defaults: %v", got)
	}
	if got := TestsOf(m.All[0]); len(got) != 2 {
		t.Errorf("api's tests: %v", got)
	}
}

func TestBlock_DefaultsRefused(t *testing.T) {
	for name, tc := range map[string]struct{ block, want string }{
		"the platform's": {"defaults:\n  registry: docker.io/x\nservices:\n  - { name: api }\n", "registry"},
		"needs":          {"defaults:\n  needs: [api]\nservices:\n  - { name: api }\n", "needs"},
		"a bad path":     {"defaults:\n  build: { paths: 3 }\nservices:\n  - { name: api }\n", "expected a list"},
	} {
		if _, err := resolveBlock(t, tc.block); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}

func TestValidateBlock(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"ok/services.yaml":  "defaults: { build: { paths: [libs] } }\nservices:\n  - { name: api }\n  - { name: web }\n",
		"bad/services.yaml": "services:\n  - { name: api, registry: docker.io/x }\n",
	})
	if _, n, err := ValidateBlock(filepath.Join(dir, "ok/services")); err != nil || n != 2 {
		t.Errorf("a block: %d, %v", n, err)
	}
	if _, _, err := ValidateBlock(filepath.Join(dir, "bad/services")); err == nil || !strings.Contains(err.Error(), "registry is the platform's") {
		t.Errorf("a platform field: %v", err)
	}
}
