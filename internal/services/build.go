package services

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/intentd/waas/internal/source"
)

// ImageBuild is how a service's image is built:
//
//	"build": { "dockerfile": "api/Dockerfile", "target": "runtime", "context": ".",
//	           "args": { "NODE_ENV": "production" },
//	           "secrets": [ { "id": "npm", "env": "NPM_TOKEN" }, { "id": "ca", "src": "certs/ca.pem" } ],
//	           "paths": [ "api", "libs/shared", "!api/**/*_test.go" ] }
//
// A service's build merges over its repository's key by key, args too;
// secrets are replaced whole, and paths add to the repository's.
type ImageBuild struct {
	// Dockerfile is the Dockerfile; "" is deliver's default, Dockerfile.
	Dockerfile string `json:"dockerfile,omitempty"`
	// Target is the stage built; "" is the last.
	Target string `json:"target,omitempty"`
	// Context is the build context; "" is deliver's default, the
	// repository's root.
	Context string `json:"context,omitempty"`
	// Args are the build arguments, by key, over the project type's.
	Args [][2]string `json:"args,omitempty"`
	// Secrets are the build secrets as docker takes them: id=<id>,env=<var>
	// or id=<id>,src=<file>. Never build arguments: those stay in the
	// image's history.
	Secrets []string `json:"secrets,omitempty"`
	// Paths are the files its image is built from, as source.Match takes
	// them (files, directories or globs from the repository's root, "!"
	// excluding), the repository's then the service's own, each once: when none changed since the commit
	// the image it runs was built from, it isn't built again, and the
	// environment after promotes it while none changed. None: every run
	// builds, and promotion compares the whole repository.
	Paths []string `json:"paths,omitempty"`
}

var buildKeys = []string{"dockerfile", "target", "context"}

// parseBuild checks the build at key of o.
func parseBuild(o object, key string) {
	if !o.Has(key) {
		return
	}
	b, ok := o.Object(key, "an object of dockerfile, target, context, args, secrets and paths")
	if !ok {
		return
	}
	for _, k := range buildKeys {
		b.Text(k)
	}
	b.TextMap("args", "an object of build arguments, KEY: value")
	for _, s := range b.Objects("secrets", "a list of secrets, {id, env} or {id, src}", "a secret, {id, env} or {id, src}") {
		if s.Text("id") == "" {
			s.add("%s needs its id, as the Dockerfile's RUN --mount=type=secret,id=… names it", s.At)
		}
		if (s.Text("env") == "") == (s.Text("src") == "") {
			s.add("%s is one of env (an environment variable) and src (a file)", s.At)
		}
	}
	if b.Has("paths") {
		paths := b.Texts("paths", "a list of paths, from the repository's root")
		if len(paths) == 0 {
			b.add("%s names no path: drop it, and every run builds", b.path("paths"))
		}
		for i, p := range paths {
			if _, err := source.CleanPath(p); err != nil {
				b.add("%s[%d]: %q %v", b.path("paths"), i, p, err)
			}
		}
	}
}

// Build is e's build.
func (e Entry) Build() ImageBuild {
	o, ok := e.fields().Object("build", "an object")
	if !ok {
		return ImageBuild{}
	}
	b := ImageBuild{Dockerfile: o.Text("dockerfile"), Target: o.Text("target"), Context: o.Text("context")}
	args := o.TextMap("args", "an object")
	for _, k := range slices.Sorted(maps.Keys(args)) {
		b.Args = append(b.Args, [2]string{k, args[k]})
	}
	for _, s := range o.Objects("secrets", "a list", "an object") {
		from := "env=" + s.Text("env")
		if s.Text("env") == "" {
			from = "src=" + s.Text("src")
		}
		b.Secrets = append(b.Secrets, strings.Join([]string{"id=" + s.Text("id"), from}, ","))
	}
	for _, p := range o.Texts("paths", "a list") {
		if clean, err := source.CleanPath(p); err == nil && !slices.Contains(b.Paths, clean) {
			b.Paths = append(b.Paths, clean)
		}
	}
	return b
}

// ComparedPaths are the paths deciding whether e is built again: its
// build.paths, for a built service that writes its image; nil for an
// imported one, delivered once per tag, and one that writes nothing, with
// no image to compare with. Those may inherit their repository's paths, and
// they don't apply.
func (e Entry) ComparedPaths() []string {
	if e.Imports() || !e.Writes() {
		return nil
	}
	return e.Build().Paths
}

// Promotion is where a service's image is promoted from.
//
//	"promote": false                                // never: always build
//	"promote": { "from": "staging" }                // that environment, the same service
//	"promote": { "from": "staging", "service": "x" } // a service of another name
//
// Unset, the environment before the one delivered to, the same service.
// from promotes the environments after it in metadata.environments' order;
// it, and those before it, build. A service that sets write: false never
// promotes: no tag of it is written to promote from.
type Promotion struct {
	// From is the environment; "" is the one before.
	From string `json:"from,omitempty"`
	// Service is the service there; "" is this one's name.
	Service string `json:"service,omitempty"`
	// MaxAge is the maximum age of the image that may be promoted;
	// zero means no maximum.
	MaxAge time.Duration `json:"max_age,omitempty"`
}

// parsePromote checks promote at key of o: false, or an object of from,
// service, and maxAge. from must name one of envs, when it is set.
func parsePromote(o object, key string, envs, services []string) {
	switch v := o.Raw(key).(type) {
	case nil:
	case bool:
		if v {
			o.add("%s must be false, or an object: {from: <environment>, service: <name>}", o.path(key))
		}
	case map[string]any:
		p, _ := o.Object(key, "")
		for _, k := range p.Keys() {
			if k != "from" && k != "service" && k != "max_age" {
				p.add("%s is not a field: promote takes from, service, and max_age", p.path(k))
			}
		}
		if from := p.Text("from"); p.Has("from") && from == "" {
			p.add("%s must name an environment", p.path("from"))
		} else if from != "" && !slices.Contains(envs, from) {
			p.add("%s: %s is not an environment: %v", p.path("from"), from, envs)
		}
		if service := p.Text("service"); p.Has("service") {
			if service == "" {
				p.add("%s must name a service", p.path("service"))
			} else if !slices.Contains(services, service) {
				p.add("%s: %s is not a service: %v", p.path("service"), service, services)
			}
		}
		if p.Has("max_age") {
			if age := p.Text("max_age"); age == "" {
				p.add("%s must be a duration", p.path("max_age"))
			} else if _, err := time.ParseDuration(age); err != nil {
				p.add("%s must be a valid duration: %v", p.path("max_age"), err)
			}
		}
	default:
		o.add("%s must be false, or an object: {from: <environment>, service: <name>}", o.path(key))
	}
}

// Promotion is where e promotes from; ok false when it sets promote: false,
// or write: false.
func (e Entry) Promotion() (p Promotion, ok bool) {
	o := e.fields()
	if !e.Writes() {
		return Promotion{}, false
	}
	if b, isBool := o.Raw("promote").(bool); isBool && !b {
		return Promotion{}, false
	}
	if obj, set := o.Object("promote", "an object"); set && o.Has("promote") {
		p = Promotion{
			From:    obj.Text("from"),
			Service: obj.Text("service"),
		}
		if maxAge := obj.Text("max_age"); maxAge != "" {
			p.MaxAge, _ = time.ParseDuration(maxAge)
		}
		return p, true
	}
	return Promotion{}, true
}
