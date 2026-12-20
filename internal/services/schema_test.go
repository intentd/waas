package services

import (
	"reflect"
	"testing"
)

// A field the file doesn't declare is refused wherever it is, and every one
// is listed with the line it is on.
func TestParse_RefusesUnknownFields(t *testing.T) {
	doc := `metadata:
  owner: platform
  environments:
    - { name: staging, branch: dev, region: eu }
repositories:
  shop:
    replicas: 2
services:
  - name: web
    dockerFile: Dockerfile
`
	_, err := Parse("s.yaml", []byte(doc))
	inv, ok := err.(*Invalid)
	if !ok {
		t.Fatalf("err = %v, want *Invalid", err)
	}
	want := []string{
		`line 2: unknown field "owner"`,
		`line 4: unknown field "region"`,
		`line 7: unknown field "replicas"`,
		`line 10: unknown field "dockerFile"`,
	}
	if !reflect.DeepEqual(inv.Problems, want) {
		t.Errorf("problems:\n got %q\nwant %q", inv.Problems, want)
	}
}

// extra and the fields for readers are allowed on the metadata, a
// repository and an entry; a repository's extra merges under its entries'
// key by key.
func TestParse_ExtraAndReaderFields(t *testing.T) {
	doc := `metadata:
  description: the shop
  maintainer: platform
  extra: { cost_centre: 42 }
repositories:
  shop:
    notes: built nightly
    extra: { team: web, tier: 1 }
services:
  - repository: shop
    name: web
    requires: [api]
    notes: [public]
    extra: { tier: 2, owner: { name: ada } }
`
	f, err := Parse("s.yaml", []byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	got := f.WithDefaults(f.Services[0])["extra"].(map[string]any)
	if got["team"] != "web" || got["tier"].(interface{ String() string }).String() != "2" || got["owner"] == nil {
		t.Errorf("extra = %#v, want team web, tier 2 and owner", got)
	}
}

func TestParse_NeedsSchema(t *testing.T) {
	doc := `repositories:
  payments: {}
services:
  - repository: payments
    name: api
  - repository: payments
    name: worker
  - name: web
    repository: payments
    needs:
      dependencies:
        api:
          repository: payments
        worker:
          repository: payments
      delay: 30s
      timeout: 5m
`
	f, err := Parse("s.yaml", []byte(doc))
	if err != nil {
		t.Fatalf("valid needs schema: %v", err)
	}

	got, errs := f.Services[2].Needs()
	if errs != nil {
		t.Fatal(err)
	}

	want := &Needs{
		Dependencies: map[string]Dependency{
			"api":    {Repository: "payments"},
			"worker": {Repository: "payments"},
		},
		Delay:   "30s",
		Timeout: "5m",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("needs = %+v, want %+v", got, want)
	}
}

func TestParse_NeedsRefusesUnknownFields(t *testing.T) {
	doc := `repositories:
  payments: {}
services:
  - name: web
    repository: payments
    needs:
      dependencies:
        api:
          repository: payments
          branch: main
      delay: 30s
      timeout: 5m
      retries: 3
`
	_, err := Parse("s.yaml", []byte(doc))
	inv, ok := err.(*Invalid)
	if !ok {
		t.Fatalf("err = %v, want *Invalid", err)
	}

	want := []string{
		`line 10: unknown field "branch"`,
		`line 13: unknown field "retries"`,
	}
	if !reflect.DeepEqual(inv.Problems, want) {
		t.Errorf("problems:\n got %q\nwant %q", inv.Problems, want)
	}
}
