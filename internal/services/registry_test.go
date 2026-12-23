package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A service's registry is its own, else its repository's, else its
// environment's; the plan carries it, and the promotion source's.
func TestRegistryLayers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shop.yaml")
	file := `
metadata:
  environments:
    - { name: staging, branch: dev, domain: s, registry: ghcr.io/acme/staging }
    - { name: production, branch: main, domain: p, registry: ghcr.io/acme/prod }
repositories:
  shop: { registry: ghcr.io/acme/shop }
services:
  - { repository: shop, name: api }
  - { repository: shop, name: web, registry: ghcr.io/acme/web }
  - { repository: lib, name: tool }
`
	if err := os.WriteFile(path, []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := PlanPush(Request{File: path, Repository: "shop", Monorepo: true}, "main")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range p.Services {
		got[e.Name()] = e.Registry()
		if from, _ := e.PromotesFrom(); from != nil {
			got[e.Name()+" from"] = from.Registry
		}
	}
	for name, want := range map[string]string{
		"api": "ghcr.io/acme/shop", "web": "ghcr.io/acme/web",
		"api from": "ghcr.io/acme/shop", "web from": "ghcr.io/acme/web",
	} {
		if got[name] != want {
			t.Errorf("%s: registry %q, want %q (all: %v)", name, got[name], want, got)
		}
	}

	// With none of its own, a service takes its environment's.
	bare := strings.Replace(file, "  shop: { registry: ghcr.io/acme/shop }\n", "  shop: {}\n", 1)
	if err := os.WriteFile(path, []byte(bare), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err = PlanPush(Request{File: path, Repository: "shop", Monorepo: true}, "main")
	if err != nil {
		t.Fatal(err)
	}
	if r := p.Services[0].Registry(); r != "ghcr.io/acme/prod" {
		t.Errorf("api in production: %q, want its environment's", r)
	}
}

func TestRegistryRefused(t *testing.T) {
	_, err := Parse("services.yaml", []byte("services:\n  - { name: api, registry: \"https://ghcr.io\" }\n"))
	if err == nil || !strings.Contains(err.Error(), "such as ghcr.io/acme") {
		t.Errorf("a registry with a scheme: %v", err)
	}
}
