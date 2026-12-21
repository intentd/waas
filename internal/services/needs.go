package services

import (
	"fmt"
	"slices"
	"time"
)

// checkNeeds validates service delivery dependencies. For each service that
// declares needs, it checks that:
//
//   - The service's repository is a monorepo.
//   - The declaring service writes to GitOps.
//   - Each dependency belongs to the same repository.
//   - Each dependency exists and is not the declaring service itself.
//   - Each dependency writes to GitOps.
//   - The services share at least one delivery environment.
//   - Each dependency uses direct GitOps writes, without pull requests, in
//     every shared environment.
//
// It also validates the optional dependency delay and timeout durations.
func checkNeeds(f *File, root object) {
	// Index services by repository and name. Service names are not
	// necessarily unique across repositories.
	byRepository := make(map[string]Entry, len(f.Services))
	for _, service := range f.Services {
		key := service.Repository() + "\x00" + service.Name()
		byRepository[key] = service
	}

	for i, service := range f.Services {
		needs, errs := service.Needs()
		at := fmt.Sprintf("services[%d].needs", i)

		for _, err := range errs {
			root.add("%s: %v", at, err)
		}

		if needs == nil {
			continue
		}

		repository := service.Repository()

		// Delivery dependencies are supported only for monorepositories.
		if !f.isMonorepo(repository) {
			root.add("%s: repository %q must be a monorepo", at, repository)
			continue
		}

		checkNeedsRepo(f, root, needs, service, byRepository, repository, at)

		// Validate optional dependency timing settings.
		checkNeedsDuration(root, at+".delay", needs.Delay)
		checkNeedsDuration(root, at+".timeout", needs.Timeout)
	}
}

// checkNeedsRepo validates the repository and delivery environment of each
// dependency. Cross-repository dependencies are not supported.
func checkNeedsRepo(
	f *File,
	root object,
	needs *Needs,
	service Entry,
	byRepository map[string]Entry,
	repository string,
	at string,
) {
	if !service.Writes() {
		root.add("%s: service %q does not write to GitOps and cannot declare needs", at, service.Name())
	}

	// Sort names so validation errors are reported deterministically.
	names := make([]string, 0, len(needs.Dependencies))
	for name := range needs.Dependencies {
		names = append(names, name)
	}
	slices.Sort(names)

	for _, name := range names {
		dependencyRepository := needs.Dependencies[name].Repository
		if dependencyRepository == "" {
			// Shorthand dependencies belong to the declaring service's
			// repository.
			dependencyRepository = repository
		}

		if dependencyRepository != repository {
			root.add(
				"%s: dependency %q belongs to repository %q; cross-repository dependencies are not supported",
				at, name, dependencyRepository,
			)
			continue
		}

		if name == service.Name() {
			root.add("%s: service %q cannot depend on itself", at, name)
			continue
		}

		// Resolve dependencies within the declaring service's repository.
		dependency, ok := byRepository[dependencyRepository+"\x00"+name]
		if !ok {
			root.add(
				"%s: dependency %q is not a service in repository %q",
				at, name, dependencyRepository,
			)
			continue
		}
		if !dependency.Writes() {
			root.add("%s: dependency %q does not write to GitOps", at, name)
			continue
		}
		environments := f.EnvironmentsOf(service)
		dependencyEnvironments := f.EnvironmentsOf(dependency)

		// Both services must have at least one delivery environment in
		// common for the dependency to be meaningful.
		if !sharesEnvironment(environments, dependencyEnvironments) {
			root.add("%s: dependency %q has no delivery environment in common", at, name)
		}
		for _, envName := range environments {
			if !slices.Contains(dependencyEnvironments, envName) {
				continue
			}

			env := f.environment(envName)
			if env == nil {
				continue
			}

			if dependency.EffectivePullRequestFor(*env) != nil {
				root.add("%s: dependency %q uses pull request delivery in environment %q; needs requires direct GitOps writes by %q", at, name, envName, name)
			}
		}
	}
}

// isMonorepo reports whether a repository is configured as a monorepo.
func (f *File) isMonorepo(name string) bool {
	repository, ok := f.Repositories[name]
	return ok && repository.Monorepo()
}

// sharesEnvironment reports whether two services are delivered to at least
// one common environment.
func sharesEnvironment(a, b []string) bool {
	for _, name := range a {
		if slices.Contains(b, name) {
			return true
		}
	}
	return false
}

// checkNeedsDuration validates an optional dependency duration.
// When configured, the duration must be valid and greater than zero.
func checkNeedsDuration(root object, at, value string) {
	if value == "" {
		return
	}

	d, err := time.ParseDuration(value)
	if err != nil {
		root.add("%s: invalid duration %q: %v", at, value, err)
		return
	}

	if d <= 0 {
		root.add("%s: duration must be greater than zero", at)
	}
}
