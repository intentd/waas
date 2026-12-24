package services

import "fmt"

// A service that sets "write": false is delivered without the GitOps
// repository: its image is built or imported, tested, scanned, pushed and
// signed, and its tag is written nowhere. Something else writes it, from
// the delivery's result.
//
//	{ "name": "worker", "write": false }
//	{ "name": "kyverno", "import": true, "write": false }
//
// Nothing written, nothing is promoted: each environment builds or imports
// its own, and the delivery is unchanged when the registry holds its image
// already.

// Writes says the service's tag is written to the GitOps repository: true
// unless it sets write: false.
func (e Entry) Writes() bool { return e.fields().BoolOr("write", true) }

// checkWrites checks each service that writes nothing, over its
// repository's defaults: it sets no values and no promote of its own, since
// both are about the tag it doesn't write, no pull_request and no
// build.paths, and no other service promotes from it.
func checkWrites(f *File, root object) {
	unwritten := map[string]bool{}
	for _, raw := range f.Services {
		if !f.WithDefaults(raw).Writes() {
			unwritten[raw.Name()] = true
		}
	}
	for i, raw := range f.Services {
		at := fmt.Sprintf("services[%d]", i)
		o := object{At: at, m: raw, add: root.add}
		if !f.WithDefaults(raw).Writes() {
			if o.Has("values") {
				o.add("%s: write: false writes nothing: values has nowhere to go", at)
			}
			if _, isObject := o.Raw("promote").(map[string]any); isObject {
				o.add("%s: write: false writes no tag to promote: drop promote", at)
			}
			if _, isObject := f.WithDefaults(raw).fields().Raw("pull_request").(map[string]any); isObject {
				o.add("%s: write: false writes nothing to propose: drop pull_request", at)
			}
			if len(pathsOf(raw)) > 0 { // its repository's don't apply
				o.add("%s: write: false writes no image to compare its paths with: drop build.paths", at)
			}
			continue
		}
		if p, ok := f.WithDefaults(raw).Promotion(); ok && p.Service != "" && unwritten[p.Service] {
			o.add("%s: promote.service: %s sets write: false, so it has no tag to promote", at, p.Service)
		}
	}
}
