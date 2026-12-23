package services

import "strings"

// A service's image is pushed to waas.yaml's registry, unless its
// environment, its repository or the service itself says another:
//
//	"registry": "europe-docker.pkg.dev/acme/images"
//
// Set in layers, as values and pull_request are: the entry's own (laid over
// its repository's) wins over the environment's, which wins over waas.yaml's.

// checkRegistry reads "registry" of o: a registry, or a registry and path
// (ghcr.io/acme); "" when it is unset or not one.
func checkRegistry(o object) string {
	if !o.Has("registry") {
		return ""
	}
	v := o.Text("registry")
	if v == "" || strings.ContainsAny(v, " @") || strings.Contains(v, "://") {
		o.add("%s: %q is a registry, or a registry and path, such as ghcr.io/acme", o.path("registry"), v)
		return ""
	}
	return strings.TrimSuffix(v, "/")
}

// RegistryFor is where e's image is pushed in env: its own, its repository's,
// else env's; "" for waas.yaml's.
func RegistryFor(env Environment, e Entry) string {
	if v := strings.TrimSuffix(e.fields().Text("registry"), "/"); v != "" {
		return v
	}
	return env.Registry
}

// Registry is where the plan pushes the service's image; "" is waas.yaml's.
func (e Entry) Registry() string { return strings.TrimSuffix(e.fields().Text("registry"), "/") }
