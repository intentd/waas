package deliver

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/intentd/waas/internal/gitops"
	"github.com/intentd/waas/internal/services"
)

// Needs contains the resolved dependencies for a delivery.
type Needs struct {
	Dependencies []Dependency
	Timeout      string
}

// HasDeps reports whether any delivery dependencies remain.
func (n *Needs) HasDeps() bool {
	return n != nil && len(n.Dependencies) > 0
}

// Dependency is a resolved delivery dependency: its values target and
// the image tag expected in GitOps for this run.
type Dependency struct {
	Service string
	Target  gitops.Target
	Tag     string
}

// ResolveNeeds resolves e's delivery dependencies for this plan.
func (r Request) ResolveNeeds(e services.Entry, p *services.Plan, run string) (*Needs, error) {
	needs, errs := e.Needs()
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	if needs == nil {
		return nil, nil
	}
	if p == nil {
		return nil, errors.New("needs: cannot resolve dependencies without a plan")
	}

	resolved := &Needs{Timeout: needs.Timeout}

	for name, dependency := range needs.Dependencies {
		resolvedDependency, err := r.resolveDependency(p, e, name, dependency, run)
		if err != nil {
			return nil, err
		}

		resolved.Dependencies = append(resolved.Dependencies, resolvedDependency)
	}

	return resolved, nil
}

// resolveDependency finds a dependency in the plan and resolves the image tag
// it is expected to deliver.
func (r Request) resolveDependency(p *services.Plan, e services.Entry, name string, dependency services.Dependency, run string) (Dependency, error) {
	repository := dependency.Repository
	if repository == "" {
		repository = e.Repository()
	}

	entry, ok := p.Services.Find(repository, name)
	if !ok {
		return Dependency{}, fmt.Errorf("needs: dependency %q in repository %q is not in the plan", name, repository)
	}

	target, ok := entry.GitOpsTarget()
	if !ok {
		return Dependency{}, fmt.Errorf("needs: dependency %q has no GitOps target in the plan", name)
	}

	tag, err := (Request{
		Tag:    entry.Change().Next,
		Commit: r.Commit,
	}).TagFor(run)
	if err != nil {
		return Dependency{}, fmt.Errorf("needs: dependency %q: %w", name, err)
	}

	return Dependency{
		Service: entry.DeliveryName(),
		Target:  target,
		Tag:     tag,
	}, nil
}

const (
	// defaultNeedsTimeout is the maximum time to wait for dependencies
	// when no timeout is configured.
	defaultNeedsTimeout = 5 * time.Minute

	// needsPollInterval is how often to check whether dependency tags
	// have been written to GitOps.
	needsPollInterval = 10 * time.Second
)

// waitForNeeds waits until every dependency has its expected image tag in GitOps.
// The timeout covers both waiting for dependencies.
func waitForNeeds(ctx context.Context, r Request, d Deps) error {
	if !r.Needs.HasDeps() {
		return nil
	}

	timeout := defaultNeedsTimeout
	if r.Needs.Timeout != "" {
		var err error
		timeout, err = time.ParseDuration(r.Needs.Timeout)
		if err != nil {
			return fmt.Errorf("needs: invalid timeout: %w", err)
		}
	}
	if timeout <= 0 {
		return errors.New("needs: timeout must be greater than zero")
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("needs: waiting for dependencies: %w", err)
	}

	pending := append([]Dependency(nil), r.Needs.Dependencies...)

	for len(pending) > 0 {
		var remaining []Dependency

		for _, dep := range pending {
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("needs: waiting for dependencies: %w", err)
			}

			paths, _, doc, err := gitops.Open(d.GitOpsDir, dep.Target)
			if err != nil {
				return fmt.Errorf("needs: read dependency %q: %w", dep.Service, err)
			}

			img, err := gitops.Read(doc, paths)
			if err != nil {
				return fmt.Errorf("needs: read dependency %q image: %w", dep.Service, err)
			}

			if img.Tag != dep.Tag {
				remaining = append(remaining, dep)
			}
		}

		pending = remaining
		if len(pending) == 0 {
			break
		}

		timer := time.NewTimer(needsPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			if errors.Is(ctx.Err(), context.Canceled) {
				return fmt.Errorf("needs: waiting for dependencies: %w", ctx.Err())
			}
			return fmt.Errorf("needs: timed out waiting for dependencies: %w", ctx.Err())
		case <-timer.C:
		}
	}

	return nil
}
