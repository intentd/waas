package services

import (
	"strings"
	"testing"
)

// A service that writes nothing has no gitops in the plan, and promotes
// from nowhere, its promote unset or a repository's.
func TestPlan_Write(t *testing.T) {
	p := promotePlan(t, `
  - { name: ui, image: true, write: false }
  - { name: worker, write: false, promote: false }
  - { name: api }
`, "main")
	byName := map[string]Entry{}
	for _, e := range p.Services {
		byName[e.Name()] = e
	}
	for _, name := range []string{"ui", "worker"} {
		e := byName[name]
		if e.Writes() || e[fieldGitOps] != nil || e.promotes() {
			t.Errorf("%s: writes %v, gitops %v, promotion %v", name, e.Writes(), e[fieldGitOps], e[fieldPromotion])
		}
	}
	api := byName["api"]
	if !api.Writes() || api[fieldGitOps] == nil || !api.promotes() {
		t.Errorf("api: %v", api)
	}
}

func TestParse_WriteFromRepository(t *testing.T) {
	f, err := Parse("s.yaml", []byte(`
repositories:
  images: { write: false, promote: { from: staging } }
metadata:
  environments: [{ name: staging, branch: dev }, { name: production, branch: main }]
services:
  - { repository: images, name: ui, image: true }
`))
	if err != nil {
		t.Fatal(err)
	}
	e := f.WithDefaults(f.Services[0])
	if _, ok := e.Promotion(); e.Writes() || ok {
		t.Errorf("the repository's write: false: writes %v, promotes %v", e.Writes(), ok)
	}
}

// What a service that writes nothing can't have fails when the file is
// read.
func TestParse_WriteProblems(t *testing.T) {
	_, err := Parse("s.yaml", []byte(`
metadata:
  environments: [{ name: staging, branch: dev }, { name: production, branch: main }]
services:
  - { name: a, write: false, values: { key: "x" } }
  - { name: b, write: false, promote: { from: staging } }
  - { name: c, write: false }
  - { name: d, promote: { service: c } }
  - { name: e, write: "no" }
  - { name: f, image: "yes" }
`))
	for _, want := range []string{
		"services[0]: write: false writes nothing: values has nowhere to go",
		"services[1]: write: false writes no tag to promote: drop promote",
		"services[3]: promote.service: c sets write: false, so it has no tag to promote",
		"services[4].write must be true or false",
		"services[5].image must be true or false",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in:\n%v", want, err)
		}
	}
	if err != nil && strings.Contains(err.Error(), "services[2]") {
		t.Errorf("c is fine:\n%v", err)
	}
}
