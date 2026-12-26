package services

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const inlineFile = `
name: Acme
environments:
  - { name: staging, branch: dev }
  - { name: production, branch: main }
repositories:
  shop: { project: { type: dotnet } }
services:
  - { repository: shop, name: api }
  - { repository: shop, name: web, needs: [api] }
policy:
  base_images: { on_violation: deny, allow: [ { image: nginx } ] }
`

// Each of environments, repositories, services and policy can be kept in a
// file of its own: the file means what it would inline.
func TestInclude_Sections(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"inline.yaml": inlineFile,
		"split/services.yaml": `
name: Acme
environments: { include: environments.yaml }
repositories:
  include: repositories.json
services: { include: shop/services.yaml }
policy: { include: policy.yaml }
`,
		"split/environments.yaml":  "environments:\n  - { name: staging, branch: dev }\n  - { name: production, branch: main }\n",
		"split/repositories.json":  `{"repositories": {"shop": {"project": {"type": "dotnet"}}}}`,
		"split/policy.yaml":        "policy:\n  base_images: { on_violation: deny, allow: [ { image: nginx } ] }\n",
		"split/shop/services.yaml": "services:\n  - { repository: shop, name: api }\n  - { repository: shop, name: web, needs: [api] }\n",
	})
	inline, err := Load(filepath.Join(dir, "inline.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	split, err := Load(filepath.Join(dir, "split/services.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(inline.Environments, split.Environments) ||
		!reflect.DeepEqual(inline.Services, split.Services) ||
		!reflect.DeepEqual(inline.Repositories, split.Repositories) ||
		!reflect.DeepEqual(inline.Policy, split.Policy) || inline.Policy == nil {
		t.Errorf("included and inline differ:\n%+v\n%+v", inline, split)
	}
}

func TestInclude_Refused(t *testing.T) {
	for name, tc := range map[string]struct {
		files map[string]string
		want  string
	}{
		"missing file": {
			map[string]string{"s.yaml": "services: { include: nope.yaml }\n"},
			"services.include: ",
		},
		"outside the directory": {
			map[string]string{"d/s.yaml": "services: { include: ../other.yaml }\n", "other.yaml": "services: []\n"},
			`"../other.yaml" leaves this file's directory`,
		},
		"absolute": {
			map[string]string{"s.yaml": "services: { include: /etc/services.yaml }\n"},
			"is absolute",
		},
		"another section": {
			map[string]string{"s.yaml": "services: { include: x.yaml }\n", "x.yaml": "environments: []\nservices:\n  - { name: a }\n"},
			"x.yaml: has environments: an included file has only services",
		},
		"nothing in it": {
			map[string]string{"s.yaml": "services: { include: x.yaml }\n", "x.yaml": "{}\n"},
			"x.yaml: has no services",
		},
		"including again": {
			map[string]string{"s.yaml": "services: { include: x.yaml }\n", "x.yaml": "services: { include: y.yaml }\n"},
			"x.yaml: services can't include another file",
		},
		"a mistake, with its own line": {
			map[string]string{"s.yaml": "services: { include: x.yaml }\n", "x.yaml": "services:\n  - name: a\n    regsitry: x\n"},
			`x.yaml: line 3: unknown field "regsitry"`,
		},
		"a mistake in the policy": {
			map[string]string{"s.yaml": "policy: { include: p.yaml }\nservices: []\n", "p.yaml": "policy:\n  base_images:\n    alow: []\n"},
			`p.yaml: line 3: unknown field "alow"`,
		},
		"mixed with entries": {
			map[string]string{"s.yaml": "services:\n  include: x.yaml\n  extra: 1\n", "x.yaml": "services: []\n"},
			"line 2",
		},
	} {
		dir := writeFiles(t, tc.files)
		file := "s.yaml"
		if _, ok := tc.files["d/s.yaml"]; ok {
			file = "d/s.yaml"
		}
		if _, err := Load(filepath.Join(dir, file)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}

// The path of an included file is from the including file, wherever it is
// read from.
func TestInclude_Relative(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"gitops/services/services.yaml": "services: { include: shop.yaml }\n",
		"gitops/services/shop.yaml":     "services:\n  - { repository: shop, name: api }\n",
	})
	t.Chdir(dir)
	f, err := Load("gitops/services/services.yaml")
	if err != nil || len(f.Services) != 1 {
		t.Fatalf("%v %v", err, f)
	}
	if _, err := os.Stat(filepath.Join(dir, "shop.yaml")); err == nil {
		t.Fatal("test setup wrong")
	}
}

// A list of files is joined in order: lists end to end, maps merged. One file
// is the same as a list of one.
func TestInclude_List(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"s.yaml": `
environments:
  include: [staging.yaml, production.yaml]
repositories:
  include: [shop.yaml, billing.yaml]
services:
  include: [shop-services.yaml, billing-services.yaml]
policy:
  include: [images.yaml, windows.yaml]
`,
		"staging.yaml":          "environments:\n  - { name: staging, branch: dev }\n",
		"production.yaml":       "environments:\n  - { name: production, branch: main }\n",
		"shop.yaml":             "repositories:\n  shop: { project: { type: dotnet } }\n",
		"billing.yaml":          "repositories:\n  billing: {}\n",
		"shop-services.yaml":    "services:\n  - { repository: shop, name: api }\n",
		"billing-services.yaml": "services:\n  - { repository: billing, name: ledger }\n",
		"images.yaml":           "policy:\n  base_images: { on_violation: deny, allow: [ { image: nginx } ] }\n",
		"windows.yaml":          "policy:\n  delivery_windows:\n    windows: [ { schedule: '0 11 * * 1-5', duration: 2h } ]\n",
	})
	f, err := Load(filepath.Join(dir, "s.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if got := []string{f.Environments[0].Name, f.Environments[1].Name}; got[0] != "staging" || got[1] != "production" {
		t.Errorf("environments, in the order given: %v", got)
	}
	if len(f.Repositories) != 2 || f.Services[0].Name() != "api" || f.Services[1].Name() != "ledger" {
		t.Errorf("repositories %v, services %v", f.Repositories, f.Services)
	}
	if f.Policy == nil || f.Policy.BaseImages == nil || f.Policy.DeliveryWindows == nil {
		t.Errorf("both of the policy's files: %+v", f.Policy)
	}
}

func TestInclude_ListRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		files map[string]string
		want  string
	}{
		"a repository in two files": {
			map[string]string{"s.yaml": "repositories: { include: [a.yaml, b.yaml] }\nservices: []\n",
				"a.yaml": "repositories:\n  shop: {}\n", "b.yaml": "repositories:\n  shop: {}\n"},
			"b.yaml: shop is also in a.yaml",
		},
		"a rule in two files": {
			map[string]string{"s.yaml": "policy: { include: [a.yaml, b.yaml] }\nservices: []\n",
				"a.yaml": "policy:\n  base_images: { allow: [ { image: nginx } ] }\n", "b.yaml": "policy:\n  base_images: { allow: [ { image: redis } ] }\n"},
			"b.yaml: base_images is also in a.yaml",
		},
		"the same file twice": {
			map[string]string{"s.yaml": "services: { include: [a.yaml, ./a.yaml] }\n", "a.yaml": "services: []\n"},
			"./a.yaml is included twice",
		},
		"no files": {
			map[string]string{"s.yaml": "services: { include: [] }\n"},
			"services.include: a path is needed",
		},
		"a mistake in the second": {
			map[string]string{"s.yaml": "services: { include: [a.yaml, b.yaml] }\n",
				"a.yaml": "services: []\n", "b.yaml": "services:\n  - { name: x, regsitry: y }\n"},
			`b.yaml: line 2: unknown field "regsitry"`,
		},
		"a service in two files": {
			map[string]string{"s.yaml": "services: { include: [a.yaml, b.yaml] }\n",
				"a.yaml": "services:\n  - { repository: shop, name: api }\n", "b.yaml": "services:\n  - { repository: shop, name: api }\n"},
			"api is already listed for shop",
		},
	} {
		dir := writeFiles(t, tc.files)
		if _, err := Load(filepath.Join(dir, "s.yaml")); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}

// The same name in two repositories is fine while the services don't push the
// same image or write the same field; it is refused when they do.
func TestCollisions(t *testing.T) {
	envs := "environments:\n  - { name: production, branch: main, domain: p }\n"
	for name, tc := range map[string]struct{ services, want string }{
		"the same name, one repository": {
			"  - { repository: a, name: api }\n  - { repository: a, name: api }\n", "api is already listed for a",
		},
		"the same name in two repositories, colliding": {
			"  - { repository: a, name: api }\n  - { repository: b, name: api }\n", "both push the image api-p in production",
		},
		"another registry, the same field": {
			"  - { repository: a, name: api }\n  - { repository: b, name: api, registry: ghcr.io/b }\n", "both write",
		},
		"another registry and its own field": {
			"  - { repository: a, name: api }\n  - { repository: b, name: api, registry: ghcr.io/b, values: { key: \"services.b-{name}\" } }\n", "",
		},
		"another environment": {
			"  - { repository: a, name: api, environments: [production] }\n  - { repository: b, name: api, environments: [staging] }\n", "",
		},
	} {
		doc := envs + "  - { name: staging, branch: dev, domain: s }\nservices:\n" + tc.services
		_, err := Parse("s.yaml", []byte(doc))
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s: %v", name, err)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}

// build.policy is laid over like the rest of build: if_not_present merges key
// by key, so a repository sets it and a service adds what runs again, and
// always replaces it, settings and all.
func TestBuildPolicy(t *testing.T) {
	f, err := Parse("s.yaml", []byte(`
repositories:
  shop: { build: { policy: if_not_present } }
  strict: { build: { policy: { if_not_present: { scan: true } } } }
  fresh: { build: { policy: always } }
services:
  - { repository: shop, name: api }
  - { repository: shop, name: web, build: { policy: always } }
  - { repository: shop, name: db, build: { policy: { if_not_present: { tests: true } } } }
  - { repository: strict, name: gate, build: { policy: { if_not_present: { scan: false, tests: true } } } }
  - { repository: strict, name: keep, build: { policy: if_not_present } }
  - { repository: strict, name: both, build: { policy: { if_not_present: { tests: true } } } }
  - { repository: strict, name: rebuild, build: { policy: always } }
  - { repository: fresh, name: cached, build: { policy: if_not_present } }
  - { repository: other, name: tool }
  - { repository: shop, name: vendor, import: true, write: false }
`))
	if err != nil {
		t.Fatal(err)
	}
	type got struct {
		reuse, scan, tests bool
	}
	have := map[string]got{}
	for _, e := range f.Services {
		m := f.WithDefaults(e)
		b := m.Build()
		have[e.Name()] = got{m.ReusesBuild(), b.Rescan, b.Retest}
	}
	for name, want := range map[string]got{
		"api":     {true, false, false},
		"web":     {false, false, false},
		"db":      {true, false, true},   // if_not_present from the repository, tests from the service
		"gate":    {true, false, true},   // the service's scan: false over the repository's true
		"keep":    {true, true, false},   // the shorthand keeps the repository's scan
		"both":    {true, true, true},    // one setting from each layer
		"rebuild": {false, false, false}, // always drops the repository's scan
		"cached":  {true, false, false},
		"tool":    {false, false, false},
		"vendor":  {false, false, false},
	} {
		if have[name] != want {
			t.Errorf("%s: %+v, want %+v", name, have[name], want)
		}
	}
	for doc, want := range map[string]string{
		"services:\n  - { name: a, build: { policy: sometimes } }\n":                           "it must be always, if_not_present",
		"services:\n  - { name: a, build: { policy: { when: if_not_present } } }\n":            "build.policy.when",
		"services:\n  - { name: a, build: { policy: { always: { scan: true } } } }\n":          "build.policy.always",
		"services:\n  - { name: a, build: { policy: {} } }\n":                                  "build.policy must be",
		"services:\n  - { name: a, build: { policy: { if_not_present: { retry: 3 } } } }\n":    "has scan and tests",
		"services:\n  - { name: a, build: { policy: { if_not_present: true } } }\n":            "an object of scan and tests",
		"services:\n  - { name: a, build: { policy: { if_not_present: { scan: maybe } } } }\n": "must be true or false",
		"services:\n  - { name: a, import: true, build: { policy: if_not_present } }\n":        "no build policy",
		"services:\n  - { name: a, import: true, build: { policy: always } }\n":                "no build policy",
	} {
		if _, err := Parse("s.yaml", []byte(doc)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", doc, err)
		}
	}
}
