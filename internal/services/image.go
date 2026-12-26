package services

import (
	"fmt"

	"github.com/intentd/waas/internal/sign"
)

// An imported service, "import": true, isn't built: deliver delivers the
// image its Dockerfile's one FROM names, as it is (copied, signed, written),
// through the same pipeline as a built one.
//
//	{ "name": "keycloak", "import": true, "build": { "dockerfile": "keycloak/Dockerfile" } }
//	{ "name": "otel", "import": { "verify": { "key": "cosign.pub" } } }
//
// "verify", in an import, is how the image's own signature is checked before
// it's imported: with a key, or keyless from an identity and issuer. Without
// it, the image is taken as checked already.

// importOf is e's import: whether it is set, and its object when it has one.
func importOf(o object) (set bool, spec object, hasSpec bool) {
	switch v := o.m["import"].(type) {
	case bool:
		return v, object{}, false
	case map[string]any:
		return true, object{At: o.path("import"), m: v, add: o.add}, true
	}
	return false, object{}, false
}

// Imports says the service is imported: delivered from its Dockerfile's
// image, not built.
func (e Entry) Imports() bool {
	set, _, _ := importOf(e.fields())
	return set
}

// Verify is how an imported image's signature is checked.
type Verify struct {
	Key              string
	Keyless          bool
	Identity, Issuer string
}

// Verify is e's verify; nil when it has none.
func (e Entry) Verify() *Verify {
	_, spec, has := importOf(e.fields())
	if !has {
		return nil
	}
	o, ok := spec.Object("verify", "an object")
	if !ok {
		return nil
	}
	v := &Verify{Key: o.Text("key")}
	if k, ok := o.Object("keyless", "an object"); ok {
		v.Keyless, v.Identity, v.Issuer = true, k.Text("identity"), k.Text("issuer")
	}
	return v
}

// checkImports checks each service as it delivers, over its repository's
// defaults: an imported one has no project, build target, context or
// secrets, no paths of its own (its repository's don't apply), and no
// pre_build test, since nothing is built; verify is an import's, a key
// or keyless with the identity and issuer it must come from.
func checkImports(f *File, root object) {
	for i, raw := range f.Services {
		e := f.WithDefaults(raw)
		at := fmt.Sprintf("services[%d]", i)
		o := object{At: at, m: e, add: root.add}
		if _, spec, has := importOf(o); has && spec.Has("verify") {
			checkVerify(spec)
		}
		if !e.Imports() {
			if b := e.Build(); (b.Rescan || b.Retest) && b.Policy != BuildIfNotPresent {
				o.add("%s: build.policy scan and tests run on an image taken from the registry: they need when: if_not_present", at)
			}
			continue
		}
		if o.Has("project") {
			o.add("%s: import: true delivers an image as it is: there's no project to build", at)
		}
		if b := e.Build(); b.Target != "" || b.Context != "" || len(b.Secrets) > 0 || len(pathsOf(raw)) > 0 || ownPolicy(raw) {
			o.add("%s: import: true delivers its Dockerfile's one FROM: build takes only dockerfile and args: it is never built, so it has no build policy", at)
		}
		for _, t := range TestsOf(e) {
			if t.Phase == PreBuild {
				o.add("%s: test %s runs before a build, and import: true builds nothing: make it a post_build test", at, t.Name)
			}
		}
	}
}

// checkImport checks o's import: true, or an object with only a verify.
func checkImport(o object) {
	if !o.Has("import") {
		return
	}
	switch v := o.m["import"].(type) {
	case bool:
	case map[string]any:
		for key := range v {
			if key != "verify" {
				o.add("%s: import takes only verify, how the image's own signature is checked", o.path("import")+"."+key)
			}
		}
	default:
		o.add("%s: true, or an object: { verify: … }", o.path("import"))
	}
}

// checkVerify checks o's verify: a key, or keyless with an identity (a
// regular expression) and an issuer.
func checkVerify(o object) {
	v, ok := o.Object("verify", "an object: {key: …} or {keyless: {identity, issuer}}")
	if !ok {
		return
	}
	key := v.Text("key")
	identity, keyless := "", v.Has("keyless")
	if k, ok := v.Object("keyless", "an object: {identity, issuer}"); ok {
		identity = k.Text("identity")
		if identity == "" || k.Text("issuer") == "" {
			k.add("%s needs the identity and issuer the image must be signed by", k.At)
		}
	}
	if key == "" && !keyless {
		v.add("%s: a key, or keyless: {identity, issuer}", v.At)
	}
	if err := sign.Check(key, keyless, identity); err != nil {
		v.add("%s: %v", v.At, err)
	}
}

// ownPolicy says e sets a build policy itself, not one it inherits: a
// repository can default it for services that are built, and an imported one
// ignores it.
func ownPolicy(e Entry) bool {
	b, _ := e["build"].(map[string]any)
	policy, _ := b["policy"].(map[string]any)
	return len(policy) > 0
}
