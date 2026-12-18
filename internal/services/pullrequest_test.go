package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An environment's pull_request proposes its services' writes, each
// service's own laid over it field by field; false writes directly again,
// and write: false proposes nothing.
func TestPlan_PullRequest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "services.yaml")
	doc := `
metadata:
  environments:
    - { name: staging, branch: dev }
    - { name: production, branch: main, pull_request: { title: "{environment}: {app} at {image_tag}" } }
services:
  - { name: api }
  - { name: web, pull_request: { description: "From {service}." } }
  - { name: cron, pull_request: false }
  - { name: ui, image: true, write: false }
`
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	prs := func(branch string) map[string]*PullRequest {
		p, err := PlanPush(Request{File: path, Monorepo: true}, branch)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]*PullRequest{}
		for _, e := range p.Services {
			pr, err := e.PullRequest()
			if err != nil {
				t.Fatal(err)
			}
			out[e.Name()] = pr
		}
		return out
	}

	prod := prods(prs("main"))
	want := map[string]string{
		"api":  "{environment}: {app} at {image_tag}|",
		"web":  "{environment}: {app} at {image_tag}|From {service}.",
		"cron": "direct",
		"ui":   "direct",
	}
	for name, w := range want {
		if prod[name] != w {
			t.Errorf("production %s: %q, want %q", name, prod[name], w)
		}
	}
	staging := prods(prs("dev"))
	if staging["api"] != "direct" || staging["web"] != "|From {service}." {
		t.Errorf("staging: %v", staging)
	}
}

// prods is each pull request as title|description, "direct" for none.
func prods(m map[string]*PullRequest) map[string]string {
	out := map[string]string{}
	for k, pr := range m {
		if pr == nil {
			out[k] = "direct"
			continue
		}
		out[k] = pr.Title + "|" + pr.Description
	}
	return out
}

// A repository's pull_request is a layer too, between the environment's
// and the entry's.
func TestPullRequestFor_Repository(t *testing.T) {
	f, err := Parse("s.yaml", []byte(`
repositories:
  vault: { pull_request: { title: "Vault {image_tag}" } }
services:
  - { repository: vault, name: vault, image: true, pull_request: { description: "Read the notes." } }
  - { repository: vault, name: agent, image: true, pull_request: false }
`))
	if err != nil {
		t.Fatal(err)
	}
	env := Environment{Name: "production", PullRequest: &PullRequest{Title: "env", Description: "env"}}
	got := PullRequestFor(env, f.WithDefaults(f.Services[0]))
	if got == nil || got.Title != "Vault {image_tag}" || got.Description != "Read the notes." {
		t.Errorf("vault: %+v", got)
	}
	if got := PullRequestFor(env, f.WithDefaults(f.Services[1])); got != nil {
		t.Errorf("agent sets false: %+v", got)
	}
}

func TestPullRequest_Fill(t *testing.T) {
	got := PullRequest{Description: "{service} in {environment}: {app} {image_tag}"}.Fill("backend", "production", "api-production", "v1")
	if got.Title != "production: Update api-production to v1" || got.Description != "api-production in production: backend v1" {
		t.Errorf("%+v", got)
	}
}

func TestParse_PullRequestProblems(t *testing.T) {
	_, err := Parse("s.yaml", []byte(`
metadata:
  environments: [{ name: staging, branch: dev, pull_request: "yes" }]
services:
  - { name: a, pull_request: true }
  - { name: b, pull_request: { title: "{name} {image_tag}" } }
  - { name: c, write: false, pull_request: {} }
  - { name: d, pull_request: { title: "" } }
  - { name: f, pull_request: {} }
  - { name: g, write: false, pull_request: false }
`))
	for _, want := range []string{
		"metadata.environments[0].pull_request must be false, or an object of title and description",
		"services[0].pull_request must be false, or an object of title and description ({} for the defaults)",
		"services[1].pull_request.title: {name} is not a placeholder ({app}, {environment}, {service}, {image_tag})",
		"services[2]: write: false writes nothing to propose: drop pull_request",
		"services[3].pull_request.title must not be empty: leave it out for the default",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in:\n%v", want, err)
		}
	}
	for _, fine := range []string{"services[4]", "services[5]"} {
		if err != nil && strings.Contains(err.Error(), fine) {
			t.Errorf("%s is fine:\n%v", fine, err)
		}
	}
}

// A field pull_request doesn't take is refused, as any misspelt field is.
func TestParse_PullRequestUnknownField(t *testing.T) {
	_, err := Parse("s.yaml", []byte(`
services:
  - { name: a, pull_request: { titel: x } }
`))
	if err == nil || !strings.Contains(err.Error(), `unknown field "titel"`) {
		t.Errorf("want titel refused: %v", err)
	}
}

// A plan says whether some service proposes, and carries the pull request
// an unchanged one waits in.
func TestPlan_Proposes(t *testing.T) {
	waiting := Entry{"name": "vault", fieldProposal: map[string]any{}}
	waiting.SetChange(Change{Action: Unchanged, Current: "a", Next: "b", PullRequest: "https://forge/pull/1"})
	if c := waiting.Change(); c.PullRequest != "https://forge/pull/1" || c.Next != "b" {
		t.Errorf("change %+v", c)
	}
	if !(&Plan{Services: []Entry{{"name": "x"}, waiting}}).Proposes() || (&Plan{Services: []Entry{{"name": "x"}}}).Proposes() {
		t.Error("Proposes")
	}
}
