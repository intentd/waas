package services

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// catalogYAML is catalog, written in YAML.
const catalogYAML = `
repositories:
  shop:
    project: { type: nx, version: "24.x", image: mirror/node }
services:
  - repository: shop
    name: web
    project: { version: "22.x" }
  - repository: shop
    name: admin
    environments: [staging]
  - repository: billing
    name: billing
    extra: { replicas: 2 }
  - name: loner
`

func TestFormatOf(t *testing.T) {
	for path, want := range map[string]Format{
		"services.json":    JSON,
		"services.yaml":    YAML,
		"services.yml":     YAML,
		"dir/Services.YML": YAML,
		"services":         JSON,
		"services.txt":     JSON,
	} {
		if got := FormatOf(path); got != want {
			t.Errorf("FormatOf(%q) = %s, want %s", path, got, want)
		}
	}
}

func TestParse_YAMLSameAsJSON(t *testing.T) {
	fromJSON, err := Parse("s.json", []byte(catalog))
	if err != nil {
		t.Fatal(err)
	}
	fromYAML, err := Parse("s.yaml", []byte(catalogYAML))
	if err != nil {
		t.Fatal(err)
	}
	fromYAML.Path = fromJSON.Path
	if !reflect.DeepEqual(fromYAML, fromJSON) {
		t.Errorf("YAML gave %+v\nJSON gave %+v", fromYAML, fromJSON)
	}
}

func TestParse_YAMLNumbersPassThrough(t *testing.T) {
	f, err := Parse("s.yml", []byte(catalogYAML))
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Services[2]["extra"].(map[string]any)["replicas"]; got != json.Number("2") {
		t.Errorf("replicas = %#v, want json.Number(\"2\")", got)
	}
}

func TestParse_DecodeProblems(t *testing.T) {
	for name, tc := range map[string]struct{ path, doc, want string }{
		"invalid YAML":         {"s.yaml", "services: [\n  - name: a\n bad", "invalid YAML"},
		"YAML not an object":   {"s.yaml", "- a\n- b\n", "invalid YAML"},
		"JSON two values":      {"s.json", `{"services": []} {}`, "invalid JSON: more than one value"},
		"JSON not an object":   {"s.json", `[]`, "invalid JSON"},
		"YAML read as JSON":    {"s.json", catalogYAML, "invalid JSON"},
		"YAML checks the same": {"s.yaml", "services: {}\n", `expected a list, got an object`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(tc.path, []byte(tc.doc))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestLoad_YAMLByExtension(t *testing.T) {
	dir := write(t, map[string]string{"services.yml": catalogYAML})
	f, err := Load(filepath.Join(dir, "services.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := names(f.Services), []string{"web", "admin", "billing", "loner"}; !reflect.DeepEqual(got, want) {
		t.Errorf("names = %v, want %v", got, want)
	}
}

func TestFind(t *testing.T) {
	for name, tc := range map[string]struct {
		files   []string
		path    string
		want    string // "" when an error is wanted
		wantErr string
	}{
		"exact JSON":              {[]string{"services.json"}, "services.json", "services.json", ""},
		"exact wins over sibling": {[]string{"services.json", "services.yaml"}, "services.json", "services.json", ""},
		"base finds YAML":         {[]string{"services.yaml"}, "services", "services.yaml", ""},
		"base finds yml":          {[]string{"services.yml"}, "services", "services.yml", ""},
		"base finds JSON":         {[]string{"services.json"}, "services", "services.json", ""},
		"JSON path finds YAML":    {[]string{"services.yaml"}, "services.json", "services.yaml", ""},
		"YAML path finds JSON":    {[]string{"services.json"}, "services.yaml", "services.json", ""},
		"both: ambiguous":         {[]string{"services.json", "services.yaml"}, "services", "", "ambiguous"},
		"none":                    {nil, "services", "", "not found"},
		"other extension kept":    {[]string{"services.json"}, "services.txt", "", "not found"},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{}
			for _, f := range tc.files {
				files[f] = `{"services": []}`
			}
			dir := write(t, files)
			got, err := Find(filepath.Join(dir, tc.path))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want it to mention %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if want := filepath.Join(dir, tc.want); got != want {
				t.Errorf("Find = %s, want %s", got, want)
			}
		})
	}
}

func TestLoad_NotFoundIsNotExist(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "services"))
	if !IsNotExist(err) {
		t.Errorf("err = %v, want IsNotExist", err)
	}
}

// An entry without environments delivers to every environment, except one that
// says default: false.
func TestDefaultEnvironments(t *testing.T) {
	for name, tc := range map[string]struct {
		declared Environments
		want     []string
	}{
		"all":     {Environments{{Name: "dev", Default: true}, {Name: "prod", Default: true}}, []string{"dev", "prod"}},
		"opt out": {Environments{{Name: "dev", Default: true}, {Name: "preview"}, {Name: "prod", Default: true}}, []string{"dev", "prod"}},
		"neither": {nil, DefaultEnvironments},
	} {
		t.Run(name, func(t *testing.T) {
			if got := defaultEnvironments(tc.declared); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
	f, err := Parse("s.yaml", []byte("environments:\n  - { name: dev }\n  - { name: preview, default: false }\n  - { name: prod }\nservices:\n  - { name: a }\n"))
	if err != nil || !reflect.DeepEqual(f.DefaultEnvironments, []string{"dev", "prod"}) {
		t.Errorf("default: false: %v %v", err, f)
	}
	if _, err := Parse("s.yaml", []byte("environments:\n  - { name: dev, default: maybe }\nservices: []\n")); err == nil {
		t.Error("a default that isn't a boolean was accepted")
	}
}
