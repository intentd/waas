package services

import (
	"os"
	"slices"
	"sort"
	"strings"
)

// A repository describes how its own services are made in a services file of
// its own, with only a services block: next to the code, so a new build path
// or test is one pull request. The platform's services file, in the GitOps
// repository, says which services the repository may deliver, and where each
// goes and how it is written. A service is the platform's entry laid under the
// repository's, and the repository can't say what is the platform's.

// platformFields are what a repository's block may not set: where a service
// goes, and how it is written. They belong on its entry in the GitOps
// repository's services file.
var platformFields = []string{"repository", "environments", "values", "registry", "pull_request", "promote", "write"}

// applyBlock lays the repository's block, the file at r.Local, over picked, the
// entries the platform registers for the repository. It does nothing when the
// platform's services file isn't in the GitOps repository, or r has no block.
func (r Request) applyBlock(f *File, picked Entries) (Entries, error) {
	if r.Local == "" || !r.inGitOps() {
		return picked, nil
	}
	path, err := Find(r.Local)
	if IsNotExist(err) {
		return picked, nil
	} else if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	doc, err := decode(FormatOf(path), raw)
	if err != nil {
		return nil, &Invalid{Path: path, Problems: []string{err.Error()}}
	}
	if problems := checkSchema(raw); len(problems) > 0 {
		return nil, &Invalid{Path: path, Problems: problems}
	}

	inv := &Invalid{Path: path}
	root := object{m: doc, add: inv.add}
	for _, key := range sortedKeys(doc) {
		if key != "services" {
			inv.add("%s is the platform's: it belongs in the GitOps repository's services file; a repository's file has only a services block", key)
		}
	}

	registered := map[string]int{}
	for i, e := range picked {
		registered[e.Name()] = i
	}
	merged := slices.Clone(picked)
	for _, o := range root.Objects("services", "a list", "an object") {
		checkEntry(o)
		name := o.Text("name")
		for _, field := range platformFields {
			if o.Has(field) {
				inv.add("%s: %s is the platform's: set it on %s's entry in the GitOps repository's services file", o.At, field, name)
			}
		}
		i, ok := registered[name]
		if !ok {
			inv.add("%s: %q isn't registered for %s: add it to the GitOps repository's services file (it has: %s)",
				o.At, name, r.Repository, strings.Join(picked.names(), ", "))
			continue
		}
		merged[i] = Entry(merge(picked[i], o.m))
	}
	if len(inv.Problems) == 0 {
		// What a block can say about how services relate is checked on the
		// result, as the whole file would be.
		g := *f
		g.Services = slices.Clone(f.Services)
		for i, e := range g.Services {
			for j, p := range picked {
				if sameEntry(e, p) {
					g.Services[i] = merged[j]
				}
			}
		}
		checkNeeds(&g, object{add: inv.add})
		checkImports(&g, object{add: inv.add})
	}
	if len(inv.Problems) > 0 {
		sort.Strings(inv.Problems)
		return nil, inv
	}
	return merged, nil
}

// sameEntry says a and b are the one service of a file.
func sameEntry(a, b Entry) bool {
	return a.Repository() == b.Repository() && a.Name() == b.Name()
}

func (es Entries) names() []string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.Name()
	}
	return out
}
