package deliver

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/intentd/waas/internal/ci"
	"github.com/intentd/waas/internal/config"
	dl "github.com/intentd/waas/internal/deliver"
	"github.com/intentd/waas/internal/notify"
)

const plan = `{
  "deliver": true, "name": "production", "branch": "main", "domain": "shop", "build_configuration": "Release", "tag": "build-9-sha-0bf6e22",
  "promote_from": {"name": "staging", "branch": "dev", "domain": "shop-staging"},
  "services": [
    {"name": "web", "project": {"type": "nx", "version": "20.x", "image": "mirror/node:20"}, "build": {"dockerfile": "web.Dockerfile", "target": "serve", "args": {"A": "1"}, "secrets": [{"id": "npm", "env": "NPM_TOKEN"}]},
     "delivery_name": "web-shop",
     "action": "build", "current": "build-8-sha-1111111", "next": "build-9-sha-0bf6e22",
     "gitops": {"path": "environment/production", "key": ".services.web-shop"},
     "promotion": {"environment": "staging", "delivery_name": "web-shop-staging", "gitops": {"path": "environment/staging"}}},
    {"name": "api", "project": {"type": "dotnet"}, "directory": "src/Api", "promote": false,
     "delivery_name": "api-shop",
     "tests": [{"name": "unit", "phase": "pre_build", "run": "make test"}]}
  ],
  "signing": {"keyless": {"enabled": true, "identity": "^https://github.com/acme/", "issuer": "https://issuer"}},
  "config": {"dashboards": {"gitops": {"url": "https://cd.example/{app}"}}, "gitops": {"attempts": 5}}
}`

// writePlan writes doc as a plan file.
func writePlan(t *testing.T, doc string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(file, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

// planRequest is the request of the plan file's service name, the plan's
// GitOps waas.yaml joining the defaults.
func planRequest(t *testing.T, file, name string) (dl.Request, *config.Config) {
	t.Helper()
	p, e, err := readPlan(file, name)
	if err != nil {
		t.Fatal(err)
	}
	s := config.Layers{Set: &config.Config{Registry: "reg.example/p"}, GitOps: p.Config}.Merged()
	r, err := request(gh(filepath.Join(t.TempDir(), "out")), p, e, name, s)
	if err != nil {
		t.Fatal(err)
	}
	return r, s
}

func TestRequest(t *testing.T) {
	file := writePlan(t, plan)
	r, s := planRequest(t, file, "web")
	if r.Service != "web-shop" || r.Environment != "production" || r.Project.Type() != "nx" ||
		r.Project.Toolchain().Image != "mirror/node:20" || r.Image.Dockerfile != "web.Dockerfile" || r.Image.Target != "serve" ||
		r.Image.Context != "." || r.Target.Key != ".services.web-shop" || r.Repository != "reg.example/p/web-shop" {
		t.Errorf("request %+v", r)
	}
	if !reflect.DeepEqual(r.Image.BuildArgs, [][2]string{{"A", "1"}}) || !reflect.DeepEqual(r.Image.Secrets, []string{"id=npm,env=NPM_TOKEN"}) {
		t.Errorf("build args %v, secrets %v", r.Image.BuildArgs, r.Image.Secrets)
	}
	if c := r.Project.Commands(); len(c) != 2 || c[1].Args[3] != "web" {
		t.Errorf("nx project %v", c)
	}
	if p := r.Promote; p == nil || p.Service != "web-shop-staging" || p.Environment != "staging" || p.Target.Path != "environment/staging" {
		t.Errorf("promote %+v", p)
	}
	// An online plan's decision, and the tag it decided with.
	if r.Planned == nil || r.Planned.Action != "build" || r.Tag != "build-9-sha-0bf6e22" {
		t.Errorf("planned %+v, tag %s", r.Planned, r.Tag)
	}
	// The GitOps repository's waas.yaml, as the plan read it.
	if s.GitOps.Attempts != 5 || r.Attempts != 5 || s.Dashboards.GitOps.URL != "https://cd.example/{app}" {
		t.Errorf("settings %+v", s.GitOps)
	}

	r, _ = planRequest(t, file, "api")
	if len(r.Tests) != 1 || r.Tests[0].Name != "unit" {
		t.Errorf("tests %+v", r.Tests)
	}
	if r.Project.Type() != "dotnet" {
		t.Errorf("project %s", r.Project.Type())
	}
	if r.Promote != nil {
		t.Errorf(`"promote": false still promotes from %+v`, r.Promote)
	}
	if r.Planned != nil {
		t.Errorf("an entry the plan didn't decide is planned: %+v", r.Planned)
	}
	if _, _, err := readPlan(file, "nope"); err == nil {
		t.Error("an unknown entry: no error")
	}
	if _, _, err := deliver(t, "--plan", file); err == nil {
		t.Error("--plan without --service: no error")
	}
	// deliver.promote false in waas.yaml: never promotes.
	p, e, _ := readPlan(file, "web")
	no := false
	s = config.Layers{Set: &config.Config{Registry: "r", Deliver: &config.Deliver{Promote: &no}}}.Merged()
	if r, err := request(&ci.Plain{}, p, e, "web", s); err != nil || r.Promote != nil {
		t.Errorf("deliver.promote false: %+v, %v", r.Promote, err)
	}
}

// TestDeliver_FromPlan delivers a plan's entry: its values key and environment
// come from the plan, and the re-run stops unchanged.
func TestDeliver_FromPlan(t *testing.T) {
	origin := gitopsOrigin(t, "build-12-sha-0bf6e22")
	file := writePlan(t, `{"deliver": true, "name": "staging", "branch": "dev", "domain": "staging", "services": [{"name": "api", "delivery_name": "api-staging", "project": {"type": "generic"}}]}`)
	cmd := newCmd(gh(filepath.Join(t.TempDir(), "out")))
	result := filepath.Join(t.TempDir(), "r.json")
	cmd.SetArgs([]string{"--plan", file, "--service", "api", "--set", "registry=reg.example/p", "--set", "gitops.repo=" + origin, "--result", result})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	r, err := notify.ReadOne(result)
	if err != nil || r.Service != "api-staging" || r.Environment != "staging" || r.Outcome != "unchanged" {
		t.Fatalf("%+v %v", r, err)
	}
}

// An imported service imports its Dockerfile's image, checked with its
// verify.
func TestRequest_Import(t *testing.T) {
	file := writePlan(t, `{"deliver": true, "name": "staging", "branch": "dev", "domain": "s", "services": [
	  {"name": "keycloak", "image": true, "build": {"dockerfile": "keycloak/Dockerfile"}, "delivery_name": "keycloak-s",
	   "verify": {"keyless": {"identity": "^https://github.com/keycloak/", "issuer": "https://issuer"}}}]}`)
	dir := filepath.Dir(file)
	if err := os.MkdirAll(filepath.Join(dir, "keycloak"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "keycloak", "Dockerfile"), []byte("FROM quay.io/keycloak/keycloak:26.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	r, _ := planRequest(t, file, "keycloak")
	if r.Import == nil || r.Tag != "26.0" {
		t.Fatalf("import %+v, tag %s", r.Import, r.Tag)
	}
	if r.Import.Verifier == nil {
		t.Error("verify: no verifier")
	}
}

// A plan's proposal makes the request a pull request's; without one, the
// write is pushed.
func TestRequest_PullRequest(t *testing.T) {
	doc := strings.Replace(plan, `"delivery_name": "web-shop",`,
		`"delivery_name": "web-shop", "proposal": {"title": "{app} {image_tag}"},`, 1)
	r, _ := planRequest(t, writePlan(t, doc), "web")
	if r.PullRequest == nil || r.PullRequest.Title != "{app} {image_tag}" {
		t.Errorf("pull request %+v", r.PullRequest)
	}
	if r, _ := planRequest(t, writePlan(t, plan), "web"); r.PullRequest != nil {
		t.Errorf("no proposal: %+v", r.PullRequest)
	}
}
