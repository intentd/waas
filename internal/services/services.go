// Package services reads a services file, JSON or YAML: the services a repository delivers,
// each with the environments it delivers to and its build options, and a
// repository's defaults under its entries.
//
//	{
//	  "name": "Acme platform",
//	  "environments": [ { "name": "staging", "branch": "dev" }, { "name": "production", "branch": "main" } ],
//	  "repositories": { "shop": { "project": { "type": "nx", "version": "22" } } },
//	  "services": [ { "repository": "shop", "name": "web", "environments": ["staging"] } ]
//	}
//
// The file is read strictly: a field it doesn't declare is refused. A
// team's own fields go under "extra", on an entry or a repository; an entry's
// is carried into the plan as written, over its repository's key by key, and
// waas never reads it.
//
// The same file in YAML (.yaml or .yml):
//
//	name: Acme platform
//	environments:
//	  - { name: staging, branch: dev }
//	  - { name: production, branch: main }
//	repositories:
//	  shop: { project: { type: nx, version: "22" } }
//	services:
//	  - { repository: shop, name: web, environments: [staging] }
package services

import (
	"errors"
	"os"
	"slices"

	"github.com/intentd/waas/internal/policy"
)

// DefaultEnvironments are the environments an entry delivers to when neither
// it nor the file says: an environment with default: false is left out.
var DefaultEnvironments = []string{"staging", "production"}

// File is a services file.
type File struct {
	Path string
	// Name and Description say what the file is, for the people who read it
	// and for summaries; both optional.
	Name, Description string
	// Services are the entries, in file order.
	Services Entries
	// effectiveServices are services with repository defaults applied.
	effectiveServices Entries
	// Repositories are each repository's defaults, fields as an entry has.
	Repositories map[string]Entry
	// DefaultEnvironments are the environments declared without default:
	// false, or DefaultEnvironments when the file declares none.
	DefaultEnvironments []string
	// Environments are the file's environments: where the file's repositories
	// deliver, and from which branch. Empty: the caller's defaults apply.
	Environments Environments
	// DeliverOn is which pushes deliver to an environment that doesn't say:
	// DefaultDeliverOn.
	DeliverOn *DeliverOn
	// Policy is the platform's rules, "policy"; nil when the file has none.
	Policy *policy.Policy
}

// Invalid is a services file that can't be used, with every reason.
type Invalid struct {
	Path     string
	Problems []string
}

func (e *Invalid) Error() string {
	msg := e.Path + " is not a valid services file:"
	for _, p := range e.Problems {
		msg += "\n  - " + p
	}
	return msg
}

// IsNotExist reports whether err says the file is not there.
func IsNotExist(err error) bool { return errors.Is(err, os.ErrNotExist) }

// Names are the entries' names, in file order.
func (f *File) Names() []string {
	out := make([]string, 0, len(f.Services))
	for _, e := range f.Services {
		out = append(out, e.Name())
	}
	return out
}

// WithDefaults returns e over its repository's defaults: e's own fields win,
// and fields that are objects on both sides (such as "project") merge key by
// key. The repository's "branches" and "values" say where it delivers, not
// how a service builds, and are left out. "tests" merge by name (TestsOf),
// each with its phase filled in.
func (f *File) WithDefaults(e Entry) Entry {
	d := f.Repositories[e.Repository()]
	_, hasBranches := d["branches"]
	_, hasValues := d["values"]
	if hasBranches || hasValues {
		trimmed := make(map[string]any, len(d))
		for k, v := range d {
			if k != "branches" && k != "values" {
				trimmed[k] = v
			}
		}
		d = trimmed
	}
	return layer(d, e)
}

// layer is e laid over defaults d: e's fields win, objects merge key by key,
// tests merge by name and build.paths add up.
func layer(d, e Entry) Entry {
	out := Entry(merge(d, e))
	if tests := mergeTests(TestsOf(d), TestsOf(e)); len(tests) > 0 {
		out["tests"] = testsValue(tests)
	}
	addPaths(out, d, e)
	return out
}

// EnvironmentNames returns the names of the file's environments, in order.
func (f *File) EnvironmentNames() []string {
	names := make([]string, 0, len(f.Environments))
	for _, env := range f.Environments {
		names = append(names, env.Name)
	}
	return names
}

// ServiceNames returns the names of the file's services, in file order.
func (f *File) ServiceNames() []string {
	names := make([]string, 0, len(f.Services))
	for _, service := range f.Services {
		names = append(names, service.Name())
	}
	return names
}

// RepositoryNames returns the names of the file's repositories, sorted.
func (f *File) RepositoryNames() []string {
	names := make([]string, 0, len(f.Repositories))
	for name := range f.Repositories {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// HasService reports whether repository contains a service named name.
func (f *File) HasService(repository, name string) bool {
	for _, e := range f.Services {
		if e.Repository() == repository && e.Name() == name {
			return true
		}
	}
	return false
}

// addPaths sets out's build.paths to the repository's (d) then the
// service's (e) own: a service's paths add to its repository's. out's
// build is merge's own map when both have one, so it's set there.
func addPaths(out, d, e Entry) {
	base, own := pathsOf(d), pathsOf(e)
	if len(base) == 0 || len(own) == 0 {
		return
	}
	b, ok := out["build"].(map[string]any)
	if !ok {
		return
	}
	b["paths"] = append(append([]any{}, base...), own...)
}

// pathsOf is the build.paths list of e as written; nil when it has none.
func pathsOf(e Entry) []any {
	b, _ := e["build"].(map[string]any)
	list, _ := b["paths"].([]any)
	return list
}

// EnvironmentsOf are the environments e delivers to: its own, else the file's
// defaults.
func (f *File) EnvironmentsOf(e Entry) []string {
	if o := e.fields(); o.Has("environments") {
		return o.Texts("environments", "")
	}
	return f.DefaultEnvironments
}

// merge returns over laid on base: keys of both, over's value winning unless
// both are objects, which merge the same way.
func merge(base, over map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(over))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range over {
		b, bObj := out[k].(map[string]any)
		o, oObj := v.(map[string]any)
		if bObj && oObj {
			out[k] = merge(b, o)
			continue
		}
		out[k] = v
	}
	return out
}
