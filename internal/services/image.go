package services

import (
	"fmt"

	"github.com/intentd/waas/internal/sign"
)

// An imported service, "image": true, isn't built: deliver delivers the
// image its Dockerfile's one FROM names, as it is (copied, signed, written),
// through the same pipeline as a built one.
//
//	{ "name": "keycloak", "image": true, "build": { "dockerfile": "keycloak/Dockerfile" },
//	  "verify": { "key": "cosign.pub" } }
//
// "verify", when set, is how the image's own signature is checked before
// it's imported: with a key, or keyless from an identity and issuer.
// Without it, the image is taken as checked already.

// Imports says the service is imported: delivered from its Dockerfile's
// image, not built.
func (e Entry) Imports() bool { return e.fields().Bool("image") }

// Verify is how an imported image's signature is checked.
type Verify struct {
	Key              string
	Keyless          bool
	Identity, Issuer string
}

// Verify is e's verify; nil when it has none.
func (e Entry) Verify() *Verify {
	o, ok := e.fields().Object("verify", "an object")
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
		if o.Has("verify") {
			checkVerify(o)
		}
		if !e.Imports() {
			if o.Has("verify") {
				o.add("%s.verify checks an imported image: it needs image: true", at)
			}
			continue
		}
		if o.Has("project") {
			o.add("%s: image: true delivers an image as it is: there's no project to build", at)
		}
		if b := e.Build(); b.Target != "" || b.Context != "" || len(b.Secrets) > 0 || len(pathsOf(raw)) > 0 {
			o.add("%s: image: true delivers its Dockerfile's one FROM: build takes only dockerfile and args", at)
		}
		for _, t := range TestsOf(e) {
			if t.Phase == PreBuild {
				o.add("%s: test %s runs before a build, and image: true builds nothing: make it a post_build test", at, t.Name)
			}
		}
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
