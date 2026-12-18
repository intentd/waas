package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// promotePlan plans branch for a file of three environments, dev, staging
// and production, and the services given.
func promotePlan(t *testing.T, services, branch string) *Plan {
	t.Helper()
	path := filepath.Join(t.TempDir(), "services.yaml")
	doc := `
metadata:
  environments:
    - { name: dev, branch: dev, domain: d }
    - { name: staging, branch: release, domain: s }
    - { name: production, branch: main, domain: p }
services:
` + services
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := PlanPush(Request{File: path, Monorepo: true}, branch)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// fromOf is each service's environment and delivery name promoted from.
func fromOf(p *Plan) map[string]string {
	out := map[string]string{}
	for _, e := range p.Services {
		from, _ := e.PromotesFrom()
		if from == nil {
			out[e.Name()] = " "
			continue
		}
		out[e.Name()] = from.Environment + " " + from.DeliveryName
	}
	return out
}

func TestPlan_Promote(t *testing.T) {
	services := `
  - { name: api }
  - { name: web, promote: false }
  - { name: jobs, promote: { from: dev } }
  - { name: api-v2, promote: { from: staging, service: api } }
`
	// Unset: the environment before. from: that one, the environments
	// after it. service: another name there.
	got := fromOf(promotePlan(t, services, "main"))
	want := map[string]string{"api": "staging api-s", "web": " ", "jobs": "dev jobs-d", "api-v2": "staging api-s"}
	for name, w := range want {
		if got[name] != w {
			t.Errorf("production, %s: promotes from %q, want %q", name, got[name], w)
		}
	}

	// from itself, and the environments before it, build.
	got = fromOf(promotePlan(t, services, "release"))
	if got["api-v2"] != " " || got["jobs"] != "dev jobs-d" || got["api"] != "dev api-d" {
		t.Errorf("staging: %v", got)
	}
	got = fromOf(promotePlan(t, services, "dev"))
	for name, from := range got {
		if from != " " {
			t.Errorf("dev, the first, promotes %s from %q", name, from)
		}
	}
	if p := promotePlan(t, "  - { name: web, promote: false }\n", "main"); p.Promotes() {
		t.Error("nothing promotes, yet Promotes")
	}
}

// What a file says wrong about build and promote fails when it's read.
func TestParse_BuildAndPromoteProblems(t *testing.T) {
	_, err := Parse("s.yaml", []byte(`
metadata:
  environments: [{ name: staging, branch: dev }, { name: production, branch: main }]
repositories:
  shop: { promote: true }
services:
  - { name: b, promote: { from: qa } }
  - { name: c, promote: { from: staging, service: "" } }
  - { name: d, promote: "yes" }
  - { name: e, build: { dockerfile: 1 } }
  - { name: f, build: { secrets: [{ id: x }, { env: Y }, { id: z, env: Z, src: f }] } }
  - { name: g, image: true, build: { secrets: [{ id: x, env: X }] } }
`))
	for _, want := range []string{
		"services[0].promote.from: qa is not an environment",
		"services[1].promote.service must name a service",
		"services[2].promote must be false, or an object",
		"services[3].build.dockerfile must be text",
		"services[4].build.secrets[0] is one of env (an environment variable) and src (a file)",
		"services[4].build.secrets[1] needs its id",
		"services[4].build.secrets[2] is one of env",
		"services[5]: image: true delivers its Dockerfile's one FROM: build takes only dockerfile and args",
		"repositories.shop.promote must be false, or an object",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in:\n%v", want, err)
		}
	}
	_, err = Parse("s.yaml", []byte("services:\n  - { name: a, build: { args: [A] } }\n"))
	if err == nil || !strings.Contains(err.Error(), "line 2: expected an object, got a list") {
		t.Errorf("build.args a list: %v", err)
	}
}

// A plan compares commits when a service promotes, or has build.paths:
// dev, the first environment, promotes nothing.
func TestPlan_Compares(t *testing.T) {
	if p := promotePlan(t, "  - { name: web }\n", "dev"); p.Compares() {
		t.Error("dev, no paths: compares")
	}
	if p := promotePlan(t, "  - { name: web, build: { paths: [web] } }\n", "dev"); !p.Compares() {
		t.Error("dev, with paths: doesn't compare")
	}
	if p := promotePlan(t, "  - { name: web }\n", "main"); !p.Compares() {
		t.Error("main promotes: doesn't compare")
	}
}

// build.paths: files or directories inside the repository, at least one,
// cleaned; not for an import, nor for a service that writes nothing.
func TestParse_BuildPaths(t *testing.T) {
	f, err := Parse("s.yaml", []byte(`
repositories:
  shop: { build: { dockerfile: Dockerfile, paths: [libs/shared, package.json] } }
services:
  - { name: api, build: { paths: [api/, ./libs/shared, go.mod, api, "!api/**/*_test.go"] } }
  - { repository: shop, name: web }
  - { repository: shop, name: admin, build: { target: admin, paths: [apps/admin, libs/shared/] } }
`))
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{
		"api libs/shared go.mod !api/**/*_test.go", // its own, each once
		"libs/shared package.json",                 // its repository's
		"libs/shared package.json apps/admin",      // the repository's, then its own
	} {
		if got := strings.Join(f.WithDefaults(f.Services[i]).Build().Paths, " "); got != want {
			t.Errorf("services[%d]: %s, want %s", i, got, want)
		}
	}
	// An import and a service that writes nothing ignore their repository's.
	f, err = Parse("s.yaml", []byte(`
repositories:
  shop: { build: { paths: [libs] } }
services:
  - { repository: shop, name: keycloak, image: true, build: { dockerfile: keycloak/Dockerfile } }
  - { repository: shop, name: worker, write: false }
  - { repository: shop, name: web }
`))
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"", "", "libs"} {
		if got := strings.Join(f.WithDefaults(f.Services[i]).ComparedPaths(), " "); got != want {
			t.Errorf("services[%d] compares %q, want %q", i, got, want)
		}
	}
	f, _ = Parse("s.yaml", []byte(`
repositories:
  shop: { build: { paths: [libs/shared, package.json] } }
services:
  - { repository: shop, name: web }
  - { repository: shop, name: admin, build: { paths: [apps/admin] } }
`))
	// Adding admin's leaves the repository's, and so web's, as they were.
	if got := strings.Join(f.WithDefaults(f.Services[1]).Build().Paths, " "); got != "libs/shared package.json apps/admin" {
		t.Errorf("admin: %s", got)
	}
	if got := strings.Join(f.WithDefaults(f.Services[0]).Build().Paths, " "); got != "libs/shared package.json" {
		t.Errorf("web after admin: %s", got)
	}

	_, err = Parse("s.yaml", []byte(`
services:
  - { name: a, build: { paths: [] } }
  - { name: b, build: { paths: [/etc, ../x, a/../../y, "", "!", "a/[b"] } }
  - { name: c, build: { paths: [1] } }
  - { name: d, image: true, build: { paths: [d] } }
  - { name: e, write: false, build: { paths: [e] } }
`))
	for _, want := range []string{
		"services[0].build.paths names no path: drop it, and every run builds",
		`services[1].build.paths[0]: "/etc" must be a path inside the repository`,
		`services[1].build.paths[1]: "../x" must be a path inside the repository`,
		`services[1].build.paths[2]: "a/../../y" must be a path inside the repository`,
		`services[1].build.paths[3]: "" must be a path inside the repository`,
		`services[1].build.paths[4]: "!" must be a path inside the repository`,
		`services[1].build.paths[5]: "a/[b" is not a valid glob`,
		"services[2].build.paths[0] must be text",
		"services[3]: image: true delivers its Dockerfile's one FROM: build takes only dockerfile and args",
		"services[4]: write: false writes no image to compare its paths with: drop build.paths",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in:\n%v", want, err)
		}
	}
}

func TestParse_PromoteMaxAge(t *testing.T) {
	_, err := Parse("s.yaml", []byte(`
metadata:
  environments: [{ name: staging, branch: dev }, { name: production, branch: main }]
services:
  - { name: a, promote: { from: staging, max_age: 72h } }
  - { name: b, promote: { from: staging, max_age: 30m } }
`))
	if err != nil {
		t.Fatal(err)
	}

	_, err = Parse("s.yaml", []byte(`
metadata:
  environments: [{ name: staging, branch: dev }, { name: production, branch: main }]
services:
  - { name: a, promote: { from: staging, max_age: invalid } }
`))
	if err == nil || !strings.Contains(err.Error(), "services[0].promote.max_age") {
		t.Errorf("invalid max_age: %v", err)
	}
}
