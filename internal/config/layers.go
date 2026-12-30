package config

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/intentd/waas/internal/env"
)

// Layers are where a run's settings come from, first winning: --set, the
// repository's waas.yaml, the GitOps repository's, then the defaults.
type Layers struct {
	Set, Local, GitOps *Config
}

// Read is the layers a command starts with: sets, each path=value as
// --set gives it, and the repository's waas.yaml at file (-f; "" for the
// working directory's).
func Read(file string, sets []string) (Layers, error) {
	set, err := Set(sets)
	if err != nil {
		return Layers{}, err
	}
	local, err := Local(file)
	if err != nil {
		return Layers{}, err
	}
	return Layers{Set: set, Local: local}, nil
}

// Merged is the settings the layers make, the defaults filling what none
// sets.
func (l Layers) Merged() *Config {
	return Merge(l.Set, l.Local, l.GitOps, Defaults())
}

// Defaults are the settings no layer sets.
func Defaults() *Config {
	no, yes := false, true
	return &Config{
		Repository: &Repository{Monorepo: &yes},
		GitOps:     &GitOps{Ref: "main", Attempts: 3, Author: &Author{Name: "waas", Email: "waas@users.noreply.github.com"}},
		Services:   &Services{From: DefaultServiceFrom, Dir: DefaultServicesDir, Catalog: DefaultServicesCatalog, Local: DefaultServicesLocal},
		Registry:   env.Get(env.ArtifactRegistry, ""),
		Deliver:    &Deliver{Promote: &yes, Signing: &Signing{SBOM: &yes, Keyless: &Keyless{Enabled: &no}}},
		Notify:     &Notify{Always: &no},
	}
}

// Set is the layer --set makes: each of pairs is path=value, path a field
// of waas.yaml by its dotted path (deliver.signing.key) and value YAML
// (true, 3, [a, b]), else the text as it is. A later pair wins over an earlier one; nil when there
// are none.
func Set(pairs []string) (*Config, error) {
	var layers []*Config
	var problems []string
	for _, pair := range slices.Backward(pairs) {
		c, err := setOne(pair)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		layers = append(layers, c)
	}
	if len(problems) > 0 {
		return nil, invalid("--set", problems)
	}
	if len(layers) == 0 {
		return nil, nil
	}
	return Merge(layers...), nil
}

// setOne is the layer of one --set pair.
func setOne(pair string) (*Config, error) {
	path, raw, ok := strings.Cut(pair, "=")
	if !ok || path == "" {
		return nil, fmt.Errorf("%q: path=value, such as deliver.signing.key=gcpkms://…", pair)
	}
	// Text that isn't YAML, such as @here, is the text.
	var value any = raw
	if err := yaml.Unmarshal([]byte(raw), &value); err != nil {
		value = raw
	}
	var doc any = value
	keys := strings.Split(path, ".")
	for _, k := range slices.Backward(keys) {
		if k == "" {
			return nil, fmt.Errorf("%q: a path's names are separated by one dot", path)
		}
		doc = map[string]any{k: doc}
	}
	out, err := yaml.Marshal(doc)
	if err != nil {
		return nil, err
	}
	c, problems := parse(out)
	if len(problems) > 0 {
		for i, p := range problems {
			problems[i] = strings.TrimPrefix(lineRE.ReplaceAllString(p, ""), ": ")
		}
		return nil, fmt.Errorf("%s: %s", path, strings.Join(problems, "; "))
	}
	return c, nil
}

// Merge is layers merged, the first that sets a field winning. The layers
// are left as they are.
func Merge(layers ...*Config) *Config {
	out := &Config{}
	for _, l := range layers {
		if l != nil {
			fill(reflect.ValueOf(out).Elem(), reflect.ValueOf(l).Elem())
		}
	}
	return out
}

// fill sets each field of the struct dst that is unset from src, objects
// field by field.
func fill(dst, src reflect.Value) {
	for i := range dst.NumField() {
		if name, _, _ := strings.Cut(dst.Type().Field(i).Tag.Get("yaml"), ","); name == "-" {
			continue
		}
		d, s := dst.Field(i), src.Field(i)
		if s.IsZero() {
			continue
		}
		if s.Kind() == reflect.Pointer && s.Elem().Kind() == reflect.Struct {
			if d.IsNil() {
				d.Set(reflect.New(s.Elem().Type()))
			}
			fill(d.Elem(), s.Elem())
			continue
		}
		if d.IsZero() {
			d.Set(s)
		}
	}
}

// fields are the dotted paths of the fields c sets.
func (c *Config) fields() []string {
	var out []string
	var walk func(prefix string, v reflect.Value)
	walk = func(prefix string, v reflect.Value) {
		for i := range v.NumField() {
			name, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("yaml"), ",")
			f := v.Field(i)
			if name == "-" || f.IsZero() {
				continue
			}
			if f.Kind() == reflect.Pointer && f.Elem().Kind() == reflect.Struct {
				walk(prefix+name+".", f.Elem())
				continue
			}
			out = append(out, prefix+name)
		}
	}
	walk("", reflect.ValueOf(c).Elem())
	return out
}
