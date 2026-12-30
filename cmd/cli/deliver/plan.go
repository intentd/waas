package deliver

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/intentd/waas/internal/build"
	"github.com/intentd/waas/internal/ci"
	"github.com/intentd/waas/internal/config"
	dl "github.com/intentd/waas/internal/deliver"
	"github.com/intentd/waas/internal/env"
	"github.com/intentd/waas/internal/gitops"
	"github.com/intentd/waas/internal/services"
)

// readPlan is the plan file (what waas plan prints) and its service named
// entry, rechecked against today's policy.
func readPlan(file, entry string) (*services.Plan, services.Entry, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, nil, err
	}
	var p services.Plan
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, nil, fmt.Errorf("--plan %s: %w", file, err)
	}
	if !p.Deliver {
		return nil, nil, fmt.Errorf("--plan %s: the branch %s delivers nowhere", file, p.Branch)
	}
	var e services.Entry
	for _, s := range p.Services {
		if s.Name() == entry {
			e = s
		}
	}
	if e == nil {
		return nil, nil, fmt.Errorf("--plan %s: no service %q in %s", file, entry, p.Name)
	}
	if err := dl.Recheck(&p, e, ".", time.Now()); err != nil {
		return nil, nil, fmt.Errorf("--plan %s: %w", file, err)
	}
	return &p, e, nil
}

// request is the delivery of e, the service named name in the plan p,
// with the settings s: its values key (<name>-<domain>) and environment,
// its project, Dockerfile, stage and paths, where its image is
// written (or that it writes nothing) and whether that write is proposed as
// a pull request, its tests, the environment it
// promotes from (unless s says never), what an online plan decided, and
// whether it checked the pushes.
func request(c ci.Context, p *services.Plan, e services.Entry, name string, s *config.Config) (dl.Request, error) {
	r := dl.Request{Service: e.DeliveryName(), Environment: p.Name, GitRef: s.GitOps.Ref, Attempts: s.GitOps.Attempts,
		Preflighted: e.Preflighted(), NoWrite: !e.Writes(), Commit: c.Commit(), RunURL: c.Event().URL}
	if r.Service == "" {
		return r, fmt.Errorf("deliver: %s has no delivery_name in the plan", name)
	}
	needs, needsErr := r.ResolveNeeds(e, p, c.Run())
	if needsErr != nil {
		return r, fmt.Errorf("deliver: needs: %w", needsErr)
	}
	r.Needs = needs

	registry := or(e.Registry(), s.Registry)
	if registry == "" {
		return r, fmt.Errorf("deliver: registry in waas.yaml, or --set registry=…, or $%s, or the services file's", env.ArtifactRegistry)
	}
	r.Repository = strings.TrimSuffix(registry, "/") + "/" + r.Service
	b := e.Build()
	r.Image = build.Image{Dockerfile: or(b.Dockerfile, "Dockerfile"), Context: or(b.Context, "."), Target: b.Target,
		BuildArgs: b.Args, Secrets: b.Secrets}
	r.Paths = e.ComparedPaths()
	r.Reuse = e.ReusesBuild()
	r.Rescan, r.Retest = e.Build().Rescan, e.Build().Retest
	if ch := e.Change(); ch.Action != "" {
		r.Planned, r.Tag = &ch, p.Tag
	}
	var err error
	if e.Imports() {
		if r.Import, err = dl.ImportFrom(r.Image.Dockerfile, r.Image.BuildArgs, e.Verify()); err != nil {
			return r, fmt.Errorf("deliver: %w", err)
		}
		r.Tag = r.Import.Given.Tag
	}
	// A build's tag only names a local image: it needs no run or commit.
	if p.BuildOnly && r.Tag == "" {
		r.Tag = "check"
	}
	if r.Tag, err = r.TagFor(c.Run()); err != nil {
		return r, fmt.Errorf("deliver: %w", err)
	}
	if !r.NoWrite {
		if r.Target, err = target(e["gitops"], r.Service, r.Environment); err != nil {
			return r, err
		}
		if r.PullRequest, err = e.PullRequest(); err != nil {
			return r, fmt.Errorf("deliver: %w", err)
		}
	}
	project := e.Project()
	if r.Project, err = build.New(project.Type, build.Settings{Version: project.Version, Image: project.Image, Root: ".",
		Name: or(project.Name, name), Run: project.Run, Service: r.Service}); err != nil {
		return r, err
	}
	raw, _ := json.Marshal(e["tests"])
	if r.Tests, err = services.ParseTests(string(raw)); err != nil {
		return r, err
	}
	r.Scan = p.Policy.ScanFor(r.Repository, name, r.Environment, time.Now())
	from, err := e.PromotesFrom()
	if err != nil {
		return r, err
	}
	if from != nil && *s.Deliver.Promote {
		r.Promote = &dl.Source{Service: from.DeliveryName, Environment: from.Environment,
			Repository: strings.TrimSuffix(or(from.Registry, s.Registry), "/") + "/" + from.DeliveryName, Target: from.GitOps}
	}
	return r, nil
}

// target is where the image is written: v, the plan's "gitops", or for
// none the default for service in environment.
func target(v any, service, environment string) (gitops.Target, error) {
	if v == nil {
		return gitops.DefaultTarget(service, environment)
	}
	raw, _ := json.Marshal(v)
	var t gitops.Target
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&t); err != nil {
		return t, fmt.Errorf("%s is not a target: %w", raw, err)
	}
	return t, nil
}

// or is s, else def.
func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
