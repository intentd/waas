package services

import (
	"fmt"
	"slices"
	"time"
)

// checkNeeds validates service delivery dependencies.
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

		// Both services must have at least one delivery environment in
		// common for the dependency to be meaningful.
		if !sharesEnvironment(
			f.EnvironmentsOf(service),
			f.EnvironmentsOf(dependency),
		) {
			root.add(
				"%s: dependency %q has no delivery environment in common",
				at, name,
			)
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
