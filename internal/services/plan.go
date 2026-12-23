package services

import (
	"fmt"
	"slices"

	"github.com/intentd/waas/internal/config"
	"github.com/intentd/waas/internal/policy"
)

// Plan is what a push delivers: the environment its branch takes, and the
// repository's services there.
type Plan struct {
	Route
	// BuildOnly says waas plan --build made it: nothing delivers from it.
	BuildOnly bool `json:"build_only,omitempty"`
	// Monorepo says the repository delivers as a monorepo.
	Monorepo bool `json:"monorepo"`
	// Service is the polyrepo's service name, "" for a monorepo.
	Service string `json:"service"`
	// Source is the file the services came from, "" when delivered by name.
	Source string `json:"source"`
	// Services are the services delivering to the environment, each over its
	// repository's defaults; empty when the branch delivers nowhere. Each
	// carries "delivery_name", its values key and image name (Key), "gitops",
	// the Target its image is written to (none for write: false), and, when it promotes, "promotion":
	// the environment, its delivery name there and where its image is read
	// there (PromotionSource).
	// An online plan adds what each will do: "action", "current", "next",
	// "reason", and "preflight" once its pushes were checked.
	Services Entries `json:"services"`
	// Online says the plan looked at the GitOps repository and the
	// registry: Services say what each will do, and Work is what changes.
	Online bool `json:"online"`
	// Tag is the image tag an online plan decided with: deliveries from the
	// plan build it, where their own run's number could differ (a GitLab
	// child pipeline's).
	Tag string `json:"tag,omitempty"`
	// Signing is how the images are signed; nil, not at all.
	Signing *Signing `json:"signing,omitempty"`
	// Policy is the platform's rules; nil when the services file has none.
	// The services checked against it carry their findings ("policy").
	Policy *policy.Policy `json:"policy,omitempty"`
	// Config is the GitOps repository's waas.yaml, for the deliveries to
	// apply as the plan did; nil when it has none.
	Config *config.Config `json:"config,omitempty"`
	// Matrix is everything Resolve found, for the outputs per environment.
	Matrix *Matrix `json:"-"`
}

// Actions an online plan gives a service.
const (
	// Unchanged: the values hold the image already; nothing delivers.
	Unchanged = "unchanged"
	// Promote: the environment before runs an image of this commit, or,
	// imported, of this tag.
	Promote = "promote"
	// Build: a new image is built.
	Build = "build"
	// Import: the image the service's Dockerfile names is imported.
	Import = "import"
)

// Key is a service's values key and image name in an environment of
// domain: <name>-<domain>, or name alone without a domain.
func Key(name, domain string) string {
	if domain == "" {
		return name
	}
	return name + "-" + domain
}

// Unchanged says why an online plan changes nothing: what the environment
// runs already, naming the service when there is one.
func (p *Plan) Unchanged() string {
	if len(p.Services) == 1 {
		return p.Services[0].Name() + " in " + p.Name + " runs this image already"
	}
	return p.Name + " runs every image already"
}

// Writes says a service of the plan writes its image to GitOps. A plan where
// none does has nothing to read there or to check, and needs no credentials.
func (p *Plan) Writes() bool {
	for _, e := range p.Services {
		if e.Writes() {
			return true
		}
	}
	return false
}

// Work are the services that change: those whose action isn't Unchanged,
// every service for an offline plan.
func (p *Plan) Work() Entries {
	out := Entries{}
	for _, e := range p.Services {
		if e.Change().Action != Unchanged {
			out = append(out, e)
		}
	}
	return out
}

// JobMatrix is Work as a CI's job matrix: each service's name and what the
// plan adds to it (where it is written, where it promotes from, its
// action, …), never what the file declares. A delivery reads that from the
// plan, and a client's free text, such as a test's script, is then never a
// job output, which a CI drops whole when it holds anything like a secret.
func (p *Plan) JobMatrix() []Entry {
	out := []Entry{}
	for _, e := range p.Work() {
		m := Entry{"name": e.Name()}
		for _, k := range planFields {
			if v, ok := e[k]; ok {
				m[k] = v
			}
		}
		out = append(out, m)
	}
	return out
}

// Total is how many services take an action.
type Total struct {
	Action string
	N      int
}

// Totals are how many services take each action an online plan gives, in
// the order shown: "1 to build, 0 to promote, 2 unchanged"; imports, when
// there are any, after the builds.
func (p *Plan) Totals() []Total {
	n := map[string]int{}
	for _, e := range p.Services {
		n[e.Change().Action]++
	}
	out := []Total{{Build, n[Build]}}
	if n[Import] > 0 {
		out = append(out, Total{Import, n[Import]})
	}
	return append(out, Total{Promote, n[Promote]}, Total{Unchanged, n[Unchanged]})
}

// Find returns the service named name in repository, if present.
func (entries Entries) Find(repository, name string) (Entry, bool) {
	for _, e := range entries {
		if e.Repository() == repository && e.Name() == name {
			return e, true
		}
	}
	return nil, false
}

// GitOpsTarget returns the service's GitOps target from the plan.
// The second result is false when the service writes nowhere.
func (e Entry) GitOpsTarget() (Target, bool) {
	// A plan read from its file holds the target as a map, not a Target.
	if e[fieldGitOps] == nil {
		return Target{}, false
	}
	target, err := e.GitOps()
	return target, err == nil
}

// PlanPush resolves what r's repository delivers and routes branch through
// its environments (Resolve's routes).
func PlanPush(r Request, branch string) (*Plan, error) {
	r.Environments = nil
	m, err := Resolve(r)
	if err != nil {
		return nil, err
	}
	route, err := RouteBranch(m.Routes, branch)
	if err != nil {
		return nil, err
	}
	p := &Plan{Route: route, Monorepo: m.Monorepo, Service: m.Service, Source: m.Source, Services: Entries{}, Signing: m.Signing, Policy: m.Policy, Matrix: m}
	if !route.Deliver {
		return p, nil
	}
	for _, e := range m.Environments[route.Name] {
		withTargets, err := targets(m.File, m.Routes, route, e)
		if err != nil {
			return nil, err
		}
		p.Services = append(p.Services, withTargets)
	}
	return p, nil
}

// ResolveNeeds removes dependencies that do not need delivery in this plan.
func (p *Plan) ResolveNeeds() {
	p.Services.ResolveNeeds()
}

func (entries Entries) ResolveNeeds() {
	actions := make(map[string]string, len(entries))
	for _, e := range entries {
		key := e.Repository() + "\x00" + e.Name()
		actions[key] = e.Change().Action
	}

	for _, e := range entries {
		needs, errs := e.Needs()
		if len(errs) > 0 || needs == nil {
			continue
		}

		repository := e.Repository()
		dependencies := make([]string, 0, len(needs.Dependencies))

		for _, name := range needs.Dependencies {
			key := repository + "\x00" + name
			if action, exists := actions[key]; exists && action != Unchanged {
				dependencies = append(dependencies, name)
			}
		}

		needs.Dependencies = dependencies
		e.SetNeeds(needs)
	}
}

// Promotes says some service of the plan promotes.
func (p *Plan) Promotes() bool {
	return slices.ContainsFunc(p.Services, Entry.promotes)
}

// Proposes says some service of the plan writes through a pull request.
func (p *Plan) Proposes() bool {
	return slices.ContainsFunc(p.Services, func(e Entry) bool { return e[fieldProposal] != nil })
}

// Compares says deciding the plan compares commits: some service promotes,
// or has build.paths.
func (p *Plan) Compares() bool {
	return p.Promotes() || slices.ContainsFunc(p.Services, func(e Entry) bool { return len(e.ComparedPaths()) > 0 })
}

// Commit is what Admit knows of the commit pushed.
type Commit struct {
	// Message is its message.
	Message string
	// Merged says whether it is the one a merged pull or merge request
	// made; asked only when the rule needs it, after the message.
	Merged func() (bool, error)
}

// Admit applies the environment's deliver_on to the commit pushed: it
// delivers when it meets every condition. One that doesn't delivers nowhere: Deliver false
// and no services. Trigger says why, either way. A plan that delivers
// nowhere already is left as it is.
func (p *Plan) Admit(c Commit) error {
	if !p.Deliver {
		return nil
	}
	on := DefaultDeliverOn
	if p.DeliverOn != nil {
		on = *p.DeliverOn
	}
	if !on.Merged && on.Message == nil {
		p.Trigger = p.Name + " delivers on every push"
		return nil
	}
	refuse := func(why string) {
		p.Deliver, p.Services = false, Entries{}
		p.Trigger = why + ": " + p.Name + " delivers on " + on.String()
	}
	if why := on.Message.Mismatch(c.Message); why != "" {
		refuse(why)
		return nil
	}
	if on.Merged {
		merged, err := c.Merged()
		if err != nil {
			return fmt.Errorf("asking whether this push merged a pull request: %w", err)
		}
		if !merged {
			refuse("not a merged pull or merge request")
			return nil
		}
	}
	p.Trigger = p.Name + " delivers on " + on.String() + ": this push is one"
	return nil
}

// targets is a copy of e with "gitops", where it is written in route's
// environment (none when it sets write: false), "proposal", its
// PullRequest, when that write is proposed (PullRequestFor), and, when it promotes, "promotion",
// where from: a PromotionSource.
func targets(f *File, envs Environments, route Route, e Entry) (Entry, error) {
	out := make(Entry, len(e)+3)
	for k, v := range e {
		out[k] = v
	}
	out[fieldDeliveryName] = Key(e.Name(), route.Domain)
	if r := RegistryFor(route.Environment, e); r != "" {
		out["registry"] = r // where the image is pushed, even with write: false
	}
	if !e.Writes() {
		return out, nil // written nowhere, promoted from nowhere
	}
	to, err := f.TargetFor(route.Environment, e)
	if err != nil {
		return nil, err
	}
	out[fieldGitOps] = to
	if pr := PullRequestFor(route.Environment, e); pr != nil {
		out[fieldProposal] = *pr
	}
	src, service, err := promotesFrom(envs, route, e)
	if err != nil || src == nil {
		return out, err
	}
	as := e
	if service != e.Name() {
		as = make(Entry, len(e))
		for k, v := range e {
			as[k] = v
		}
		as["name"] = service
	}
	from, err := f.TargetFor(*src, as)
	if err != nil {
		return nil, err
	}
	out[fieldPromotion] = PromotionSource{Environment: src.Name, DeliveryName: Key(service, src.Domain), GitOps: from,
		Registry: RegistryFor(*src, as)}
	return out, nil
}

// promotesFrom is the environment e promotes from in route, and the service
// there: its promote's, else the environment before, the same service; nil
// when it doesn't promote. A promote.from promotes the environments after
// it, in envs' order.
func promotesFrom(envs Environments, route Route, e Entry) (*Environment, string, error) {
	p, ok := e.Promotion()
	if !ok {
		return nil, "", nil
	}
	service := e.Name()
	if p.Service != "" {
		service = p.Service
	}
	if p.From == "" {
		return route.PromoteFrom, service, nil
	}
	// from applies to the environments after it: it, and those before it,
	// build.
	at := slices.IndexFunc(envs, func(env Environment) bool { return env.Name == route.Name })
	from := slices.IndexFunc(envs, func(env Environment) bool { return env.Name == p.From })
	if from < 0 {
		return nil, "", fmt.Errorf("%s: promote.from: %s is not an environment", e.Name(), p.From)
	}
	if at <= from {
		return nil, "", nil
	}
	return &envs[from], service, nil
}
