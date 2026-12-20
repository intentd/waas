package services

import (
	"strings"
	"testing"
)

func TestParse_Needs(t *testing.T) {
	_, err := Parse("s.yaml", []byte(`
metadata:
  environments:
    - { name: dev, branch: dev }
    - { name: staging, branch: release }
    - { name: production, branch: main }
repositories:
  payments: {}
services:
  - { name: api, repository: payments, environments: [staging] }
  - { name: worker, repository: payments, environments: [staging, production] }
  - { name: web, repository: payments, environments: [dev, production], needs: [worker] }
`))
	if err != nil {
		t.Fatalf("valid needs: %v", err)
	}

	_, err = Parse("s.yaml", []byte(`
repositories:
  payments: {}
services:
  - { name: api, repository: payments, needs: [missing] }
  - { name: web, repository: payments, needs: [web] }
  - { name: worker, repository: payments, needs: [api, api] }
  - { name: jobs, repository: payments, needs: { dependencies: [api], delay: invalid, timeout: 5m } }
  - { name: tasks, repository: payments, needs: { dependencies: [api], delay: 0s, timeout: -1m } }
`))
	for _, want := range []string{
		`services[0].needs: dependency "missing" is not a service`,
		`services[1].needs: service "web" cannot depend on itself`,
		`services[2].needs: duplicate dependency "api"`,
		`services[3].needs.delay: invalid duration "invalid"`,
		`services[4].needs.delay: duration must be greater than zero`,
		`services[4].needs.timeout: duration must be greater than zero`,
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in:\n%v", want, err)
		}
	}
}

func TestParse_NeedsRepositories(t *testing.T) {
	// An omitted monorepo setting defaults to true.
	_, err := Parse("s.yaml", []byte(`
repositories:
  payments: {}
services:
  - { name: api, repository: payments }
  - { name: web, repository: payments, needs: [api] }
`))
	if err != nil {
		t.Fatalf("default monorepo: %v", err)
	}

	_, err = Parse("s.yaml", []byte(`
repositories:
  payments:
    monorepo: true
services:
  - { name: api, repository: payments }
  - { name: web, repository: payments, needs: [api] }
`))
	if err != nil {
		t.Fatalf("monorepo true: %v", err)
	}

	_, err = Parse("s.yaml", []byte(`
repositories:
  payments:
    monorepo: false
services:
  - { name: api, repository: payments }
  - { name: web, repository: payments, needs: [api] }
`))
	if err == nil || !strings.Contains(err.Error(),
		`services[1].needs: repository "payments" must be a monorepo`) {
		t.Errorf("non-monorepo: %v", err)
	}
}

func TestParse_NeedsDependencyRepository(t *testing.T) {
	_, err := Parse("s.yaml", []byte(`
repositories:
  payments: {}
  platform: {}
services:
  - { name: api, repository: payments }
  - { name: web, repository: payments, needs: { dependencies: { api: { repository: payments } } } }
`))
	if err != nil {
		t.Fatalf("explicit same repository: %v", err)
	}

	_, err = Parse("s.yaml", []byte(`
repositories:
  payments: {}
  platform: {}
services:
  - { name: api, repository: payments }
  - { name: api, repository: platform }
  - { name: web, repository: payments, needs: { dependencies: { api: { repository: platform } } } }
`))
	if err == nil || !strings.Contains(err.Error(),
		`cross-repository dependencies are not supported`) {
		t.Errorf("cross-repository dependency: %v", err)
	}
}

func TestParse_NeedsEnvironments(t *testing.T) {
	_, err := Parse("s.yaml", []byte(`
metadata:
  environments:
    - { name: dev, branch: dev }
    - { name: staging, branch: release }
    - { name: production, branch: main }
repositories:
  payments: {}
services:
  - { name: api, repository: payments, environments: [staging] }
  - { name: worker, repository: payments, environments: [production] }
  - { name: web, repository: payments, environments: [dev, production], needs: [worker] }
`))
	if err != nil {
		t.Fatalf("overlapping environments: %v", err)
	}

	_, err = Parse("s.yaml", []byte(`
metadata:
  environments:
    - { name: dev, branch: dev }
    - { name: staging, branch: release }
repositories:
  payments: {}
services:
  - { name: api, repository: payments, environments: [staging] }
  - { name: web, repository: payments, environments: [dev], needs: [api] }
`))
	if err == nil || !strings.Contains(err.Error(),
		`services[1].needs: dependency "api" has no delivery environment in common`) {
		t.Errorf("non-overlapping environments: %v", err)
	}
}
