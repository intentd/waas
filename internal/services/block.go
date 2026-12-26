package services

import (
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/intentd/waas/internal/strict"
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

// block is a repository's own services file, read and checked on its own: what
// it says about its services, and what they have in common.
type block struct {
	path     string
	defaults Entry
	entries  []object
}

// readBlock reads the block at path, checking it without the platform's file:
// its shape, that it is only a services block, and that each service sets only
// how an image is made.
func readBlock(path string) (*block, *Invalid, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	doc, err := decode(FormatOf(path), raw)
	if err != nil {
		return nil, &Invalid{Path: path, Problems: []string{err.Error()}}, nil
	}
	inv := &Invalid{Path: path}
	for _, key := range sortedKeys(doc) {
		if key != "services" && key != "defaults" {
			inv.add("%s is the platform's: it belongs in the GitOps repository's services file; a repository's file has only a services block, and defaults for them", key)
		}
	}
	if len(inv.Problems) > 0 {
		return nil, inv, nil
	}
	if problems := strict.Problems(raw, &blockSchema{}); len(problems) > 0 {
		return nil, &Invalid{Path: path, Problems: problems}, nil
	}

	normalizeBuildPolicies(doc)
	root := object{m: doc, add: inv.add}
	b := &block{path: path}
	if d, ok := root.Object("defaults", "an object of what every service has in common: project, build, tests"); ok {
		parseProject(d, "project")
		parseBuild(d, "build")
		parseTests(d, "tests")
		b.defaults = Entry(d.m)
	}
	for _, o := range root.Objects("services", "a list", "an object") {
		checkEntry(o)
		name := o.Text("name")
		for _, field := range platformFields {
			if o.Has(field) {
				inv.add("%s: %s is the platform's: set it on %s's entry in the GitOps repository's services file", o.At, field, name)
			}
		}
		b.entries = append(b.entries, o)
	}
	if len(inv.Problems) > 0 {
		sort.Strings(inv.Problems)
		return nil, inv, nil
	}
	return b, nil, nil
}

// ValidateBlock checks the repository's block at path, YAML or JSON, the
// extension optional, as far as the platform's file isn't needed: how many
// services it describes. A service it names that the platform hasn't
// registered is plan's to refuse.
func ValidateBlock(path string) (string, int, error) {
	path, err := Find(path)
	if err != nil {
		return "", 0, err
	}
	b, inv, err := readBlock(path)
	if err != nil {
		return path, 0, err
	}
	if inv != nil {
		return path, 0, inv
	}
	return path, len(b.entries), nil
}

// applyBlock lays the repository's block, the file at r.Local, over picked, the
// entries the platform registers for the repository: its defaults, which every
// registered service takes, then the service's own. It does nothing when the
// platform's services file isn't in the GitOps repository, or r has no block.
func (r Request) applyBlock(f *File, picked Entries) (Entries, error) {
	if r.Local == "" || !r.inGitOps() || r.Whole {
		return picked, nil
	}
	path, err := Find(r.Local)
	if IsNotExist(err) {
		return picked, nil
	} else if err != nil {
		return nil, err
	}
	b, inv, err := readBlock(path)
	if err != nil {
		return nil, err
	}
	if inv != nil {
		return nil, inv
	}

	inv = &Invalid{Path: path}
	registered := map[string]int{}
	for i, e := range picked {
		registered[e.Name()] = i
	}
	own := map[int]Entry{}
	for _, o := range b.entries {
		name := o.Text("name")
		i, ok := registered[name]
		if !ok {
			inv.add("%s: %q isn't registered for %s: add it to the GitOps repository's services file (it has: %s)",
				o.At, name, r.Repository, strings.Join(picked.names(), ", "))
			continue
		}
		own[i] = Entry(o.m)
	}
	if len(inv.Problems) > 0 {
		sort.Strings(inv.Problems)
		return nil, inv
	}

	// The platform's entry, then what the repository says for all its
	// services, then for this one: each over the one before.
	merged := slices.Clone(picked)
	for i, e := range picked {
		described := layer(b.defaults, own[i])
		merged[i] = layer(e, described)
	}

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
