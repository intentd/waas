package services

import (
	"fmt"
	"slices"
)

// Environment is where services deliver, and from which branch.
//
//	//	  "environments": [
//	    { "name": "staging",    "branch": "dev",  "domain": "shop-dev" },
//	    { "name": "production", "branch": "main", "domain": "shop" }
//	  ]
//
// The order is the promotion path: an environment promotes the image the one
// before it built.
type Environment struct {
	// Name is the environment, as the GitOps repository's
	// environment/<name>/ directory and the GitHub environment name it.
	Name string `json:"name"`
	// Branch is the branch whose pushes deliver here. Empty: none does.
	Branch string `json:"branch,omitempty"`
	// Domain completes a service's values key, <name>-<domain>.
	Domain string `json:"domain,omitempty"`
	// DeliverOn is which pushes to Branch deliver. Unset in the file,
	// metadata.deliver_on, else DefaultDeliverOn.
	DeliverOn *DeliverOn `json:"deliver_on,omitempty"`
	// Values is where the environment's services are written in the GitOps
	// repository, over DefaultValues; nil, the default.
	Values *Values `json:"-"`
	// PullRequest, set, proposes the environment's writes as pull
	// requests, under each service's own (PullRequestFor).
	PullRequest *PullRequest `json:"-"`
	// Default says an entry without environments delivers here: false is
	// default: false, an environment only a service that names it delivers to.
	Default bool `json:"-"`
	// Registry is where the environment's images are pushed, under each
	// service's own (RegistryFor); "" is waas.yaml's.
	Registry string `json:"-"`
}
type Environments []Environment

// parseEnvironments reads environments: each needs a name, names
// and branches are unique, every field is text, and deliver_on is a rule
// (parseDeliverOn).
func parseEnvironments(root object) Environments {
	var out Environments
	names, branches := map[string]bool{}, map[string]string{}
	for _, o := range root.Objects("environments", "a list", "an object") {
		e := Environment{Name: o.Text("name"), Branch: o.Text("branch"), Domain: o.Text("domain"),
			DeliverOn: parseDeliverOn(o, "deliver_on")}
		e.Values = parseValues(o, "values")
		e.PullRequest, _ = parsePullRequest(o, "pull_request")
		e.Registry = checkRegistry(o)
		e.Default = true
		if o.Has("default") {
			e.Default = o.Bool("default")
		}
		switch {
		case e.Name == "":
			o.add("%s is missing its name", o.At)
		case names[e.Name]:
			o.add("%s: %s is listed twice", root.path("environments"), e.Name)
		}
		if prior, dup := branches[e.Branch]; dup && e.Branch != "" {
			o.add("%s: branch %s delivers to both %s and %s", root.path("environments"), e.Branch, prior, e.Name)
		}
		names[e.Name], branches[e.Branch] = true, e.Name
		out = append(out, e)
	}
	return out
}

// deliverOn are envs with each one's DeliverOn set: its own, else def.
func deliverOn(envs Environments, def *DeliverOn) Environments {
	for i := range envs {
		if envs[i].DeliverOn == nil {
			envs[i].DeliverOn = def
		}
	}
	return envs
}

// checkBranches reads each repository's "branches", an object of branch →
// environment name: every value must be an environment the file declares.
func checkBranches(f *File, add func(string, ...any)) {
	for _, repo := range sortedKeys(f.Repositories) {
		d := object{At: "repositories." + repo, m: f.Repositories[repo], add: add}
		if !d.Has("branches") {
			continue
		}
		m := d.TextMap("branches", "an object of branch → environment")
		if m == nil {
			continue
		}
		if len(f.Environments) == 0 {
			add("%s needs environments to name them", d.path("branches"))
			continue
		}
		used := map[string]string{}
		for _, branch := range sortedKeys(m) {
			name := m[branch]
			if f.environment(name) == nil {
				add("%s.%s: %s is not an environment in environments", d.path("branches"), branch, name)
				continue
			}
			if prior, dup := used[name]; dup {
				add("%s: %s and %s both deliver to %s", d.path("branches"), prior, branch, name)
			}
			used[name] = branch
		}
	}
}

// sortedKeys are m's keys, sorted: problems in a steady order.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func (f *File) environment(name string) *Environment {
	for i := range f.Environments {
		if f.Environments[i].Name == name {
			return &f.Environments[i]
		}
	}
	return nil
}

// EnvironmentsFor are the environments repo delivers to, with the branch that
// delivers to each: the repository's "branches" when it declares them (an
// environment it doesn't map gets no branch), else the file's.
func (f *File) EnvironmentsFor(repo string) Environments {
	out := append(Environments(nil), f.Environments...)
	m := f.Repositories[repo].fields().TextMap("branches", "")
	if m == nil {
		return out
	}
	for i := range out {
		out[i].Branch = ""
		for branch, env := range m {
			if env == out[i].Name {
				out[i].Branch = branch
			}
		}
	}
	return out
}

// DefaultRoutes are the environments of a repository whose services file
// declares none, or that has no file: dev delivers to staging and main to
// production, each environment's name its domain, built as Release.
var DefaultRoutes = Environments{
	{Name: "staging", Branch: "dev", Domain: "staging"},
	{Name: "production", Branch: "main", Domain: "production"},
}

// defaultRoutes is a copy of DefaultRoutes, for a caller to keep.
func defaultRoutes() Environments {
	return append(Environments(nil), DefaultRoutes...)
}

// Route is where a push to a branch delivers.
type Route struct {
	// Deliver is false when no environment takes the branch, or when it
	// takes only merged pull requests and this push isn't one (Admit).
	Deliver bool `json:"deliver"`
	// Trigger says why the push delivers or doesn't, once admitted.
	Trigger string `json:"trigger,omitempty"`
	Environment
	// PromoteFrom is the environment before this one, whose image this one
	// can promote; nil for the first.
	PromoteFrom *Environment `json:"promote_from,omitempty"`
}

// RouteBranch finds the environment branch delivers to, in envs.
func RouteBranch(envs Environments, branch string) (Route, error) {
	if branch == "" {
		return Route{}, fmt.Errorf("no branch to route")
	}
	for i, e := range envs {
		if e.Branch != branch {
			continue
		}
		r := Route{Deliver: true, Environment: e}
		if i > 0 {
			prev := envs[i-1]
			r.PromoteFrom = &prev
		}
		return r, nil
	}
	return Route{}, nil
}
