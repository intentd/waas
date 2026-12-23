package deliver

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/intentd/waas/internal/gitops"
	"github.com/intentd/waas/internal/services"
)

// Change is what a delivery would do, found without doing it, and the values
// file it reads.
type Change struct {
	services.Change
	// File is the values file, in the GitOps repository; "" for NoWrite.
	File string
}

// Preview is what Run would do with r, decided the way Run decides it but
// only reading: the values, the source environment's values and the
// commits, an open pull request's branch (with a Proposer), or, for
// NoWrite, the registry. A promotion previewed may still
// build, when its image can't be copied or verified.
func Preview(ctx context.Context, r Request, d Deps) (Change, error) {
	if err := r.checkNoWrite(); err != nil {
		return Change{}, err
	}
	p, file, doc := unwritten, "", (*gitops.Doc)(nil)
	if !r.NoWrite {
		var err error
		if p, file, doc, err = gitops.Open(d.GitOpsDir, r.Target); err != nil {
			return Change{File: file}, err
		}
	}
	c := Change{File: file}
	shown := p
	shown.Digest = nil // not known before it's built or copied
	if doc != nil {
		if cur, err := gitops.Read(doc, p); err == nil && (cur.Tag != "" || cur.Repository != "") {
			c.Current = cur.Shown(shown)
		}
	}
	if r.PullRequest != nil && d.Proposer != nil {
		img := gitops.Image{Tag: r.Tag, Repository: r.Repository}
		held, u, err := proposedAlready(ctx, r, d, file, p, img)
		if err != nil {
			return c, err
		}
		if held != nil {
			c.Action, c.Next, c.PullRequest = services.Unchanged, held.Shown(shown), u
			return c, nil
		}
	}
	if r.Promote != nil {
		from, reason := promotable(ctx, r, d)
		c.Reason = reason
		if from != nil {
			to := gitops.Image{Tag: from.Tag, Repository: r.Repository}
			c.Action, c.Next = services.Promote, to.Shown(shown)
			if same, err := gitops.Holds(doc, p, to); err == nil && same {
				c.Action = services.Unchanged
			}
			return c, nil
		}
	}
	if built, reason := builtAlready(ctx, r, d, doc, p); built != nil {
		c.Action, c.Next, c.Reason = services.Unchanged, built.Shown(shown), reason
		return c, nil
	}
	img := gitops.Image{Tag: r.Tag, Repository: r.Repository}
	c.Action, c.Next = services.Build, img.Shown(shown)
	if r.Import != nil {
		c.Action = services.Import
	}
	same, err := holds(ctx, r, d, file, doc, p, img)
	if err != nil {
		return c, err
	}
	if same {
		c.Action = services.Unchanged
		if r.NoWrite {
			c.Current = c.Next
		}
	}
	return c, nil
}

// Tag is a run's image tag: build-<run>-sha-<the commit's first 7>.
func Tag(run, commit string) (string, error) {
	if run == "" || len(commit) < 7 {
		return "", errors.New("no run number or commit to make the tag from: outside a CI, set $WAAS_RUN and $WAAS_COMMIT, or plan with --tag")
	}
	return "build-" + run + "-sha-" + commit[:7], nil
}

// tagFor returns the image tag for this request, using the given CI run
// and commit when no tag has already been specified.
func (r Request) TagFor(run string) (string, error) {
	if r.Tag != "" {
		return r.Tag, nil
	}
	return Tag(run, r.Commit)
}

// Online is what an online plan reaches to decide and check its services.
type Online struct {
	// Registry is where images go, registry/path: a service's image is
	// <registry>/<delivery name>.
	Registry string
	// Tag is this run's image tag; Commit the commit delivered.
	Tag, Commit string
	// Root is the repository's checkout, where an imported service's
	// Dockerfile is read; "" the working directory.
	Root string
	// GitOpsRepository is the GitOps repository's path on its forge, and
	// GitRef its branch, for a service written through a pull request:
	// with Deps.Proposer, its open one is found.
	GitOpsRepository, GitRef string
	// Deps are the GitOps checkout and its git, the registry, and the
	// commit comparison promotion decides with.
	Deps Deps
}

// PlanOnline decides what each of p's services will do and, for those that
// change, checks their pushes: the registry for each image, the GitOps
// repository once, when one of them writes to it. It writes each decision into p.Services ("action",
// "current", "next", "reason", then "preflight" once every check passed);
// every check runs, and a failure fails the plan, listing them all.
func PlanOnline(ctx context.Context, p *services.Plan, o Online) error {
	p.Online, p.Tag = true, o.Tag
	if !p.Deliver {
		return nil
	}
	var errs []error
	var changing []services.Entry
	writes := false
	for _, e := range p.Services {
		r, err := requestFor(p, e, o)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		c, err := Preview(ctx, r, o.Deps)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Name(), err))
			continue
		}
		e.SetChange(c.Change)
		if c.Action == services.Unchanged {
			continue
		}
		changing = append(changing, e)
		writes = writes || !r.NoWrite
		if err := o.Deps.Registry.CheckPush(ctx, r.Repository); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Name(), err))
		}
	}
	if writes {
		if err := o.Deps.Git.CanPush(ctx); err != nil {
			errs = append(errs, fmt.Errorf("the GitOps repository: %w", err))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("plan: %w", err)
	}
	p.ResolveNeeds()
	for _, e := range changing {
		e.SetPreflighted()
	}
	return nil
}

// requestFor is what delivering e would ask, as far as deciding it needs:
// its values key, where it's written and whether through a pull request,
// its image, its paths, and where it promotes from.
func requestFor(p *services.Plan, e services.Entry, o Online) (Request, error) {
	name := e.DeliveryName()
	registry := strings.TrimSuffix(or(e.Registry(), o.Registry), "/")
	r := Request{Service: name, Environment: p.Name, NoWrite: !e.Writes(), Repository: registry + "/" + name, Tag: o.Tag, Commit: o.Commit,
		Paths: e.ComparedPaths()}
	if !r.NoWrite {
		to, err := e.GitOps()
		if err != nil {
			return Request{}, fmt.Errorf("%s: gitops: %w", e.Name(), err)
		}
		r.Target = to
		if r.PullRequest, err = e.PullRequest(); err != nil {
			return Request{}, fmt.Errorf("%s: %w", e.Name(), err)
		}
		r.GitOpsRepository, r.GitRef = o.GitOpsRepository, o.GitRef
	}
	from, err := e.PromotesFrom()
	if err != nil {
		return Request{}, fmt.Errorf("%s: %w", e.Name(), err)
	}
	if from != nil {
		r.Promote = &Source{Service: from.DeliveryName, Environment: from.Environment, Target: from.GitOps, Repository: strings.TrimSuffix(or(from.Registry, o.Registry), "/") + "/" + from.DeliveryName}
	}
	if e.Imports() {
		if r.Import, err = ImportFrom(filepath.Join(o.Root, dockerfileOf(e)), e.Build().Args, e.Verify()); err != nil {
			return Request{}, fmt.Errorf("%s: %w", e.Name(), err)
		}
		r.Tag = r.Import.Given.Tag
	}
	return r, nil
}

// dockerfileOf is e's Dockerfile, in the repository.
func dockerfileOf(e services.Entry) string {
	if f := e.Build().Dockerfile; f != "" {
		return f
	}
	return DefaultDockerfile
}

// or is a, else b.
func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
