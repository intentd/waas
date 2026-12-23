package services

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// checkNeeds validates service delivery dependencies. For each service that
// declares needs, it checks that:
//
//   - The service's repository is a monorepo.
//   - The declaring service writes to GitOps.
//   - Each dependency exists in the same repository and is not the service itself.
//   - Each dependency writes to GitOps.
//   - The services share at least one delivery environment.
//   - Each dependency uses direct GitOps writes, without pull requests, in
//     every shared environment.
//
// It also validates the optional dependency timeout duration.
func checkNeeds(f *File, root object) {
	// Index services by repository and name. Service names are not
	// necessarily unique across repositories.
	byRepository := make(map[string]Entry, len(f.effectiveServices))
	for _, service := range f.effectiveServices {
		key := service.Repository() + "\x00" + service.Name()
		byRepository[key] = service
	}

	for i, service := range f.effectiveServices {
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
		checkNeedsDuration(root, at+".timeout", needs.Timeout)
	}

	if err := checkNeedsCycles(f.effectiveServices); err != nil {
		root.add("needs: %v", err)
	}
}

// checkNeedsRepo validates the repository and delivery environment of each
// dependency. Dependencies belong to the declaring service's repository.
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
	names := slices.Clone(needs.Dependencies)
	slices.Sort(names)

	for _, name := range names {
		if name == service.Name() {
			root.add("%s: service %q cannot depend on itself", at, name)
			continue
		}

		// Resolve dependencies within the declaring service's repository.
		dependency, ok := byRepository[repository+"\x00"+name]
		if !ok {
			root.add(
				"%s: dependency %q is not a service in repository %q",
				at, name, repository,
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

// checkNeedsCycles reports dependency cycles in the effective service
// entries. Entries must include repository defaults and any repository block
// overrides so that all declared dependencies are visible.
func checkNeedsCycles(entries Entries) error {
	const visiting, visited = 1, 2

	byRepository := make(map[string]Entry, len(entries))
	for _, service := range entries {
		key := service.Repository() + "\x00" + service.Name()
		byRepository[key] = service
	}

	state := make(map[string]int, len(byRepository))
	var path []string

	var visit func(repository, name string) error
	visit = func(repository, name string) error {
		key := repository + "\x00" + name

		switch state[key] {
		case visited:
			return nil
		case visiting:
			start := slices.Index(path, key)
			cycle := append(slices.Clone(path[start:]), key)

			names := make([]string, 0, len(cycle))
			for _, item := range cycle {
				names = append(names, strings.TrimPrefix(item, repository+"\x00"))
			}

			return fmt.Errorf(
				"repository %q has a dependency cycle: %s",
				repository,
				strings.Join(names, " → "),
			)
		}

		state[key] = visiting
		path = append(path, key)

		service := byRepository[key]
		if needs, errs := service.Needs(); len(errs) == 0 && needs != nil {
			dependencies := slices.Clone(needs.Dependencies)
			slices.Sort(dependencies)

			for _, dep := range dependencies {
				depKey := repository + "\x00" + dep
				if _, ok := byRepository[depKey]; !ok {
					continue
				}
				if err := visit(repository, dep); err != nil {
					return err
				}
			}
		}

		path = path[:len(path)-1]
		state[key] = visited
		return nil
	}

	for _, service := range entries {
		if err := visit(service.Repository(), service.Name()); err != nil {
			return err
		}
	}

	return nil
}
