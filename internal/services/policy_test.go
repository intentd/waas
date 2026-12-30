package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/intentd/waas/internal/policy"
)

const withPolicy = `
environments:
  - name: staging
    branch: dev
    domain: shop-staging
policy:
  on_violation: warn
  base_images:
    on_violation: deny
    allow:
      - { image: nginx, version: "^1.27" }
      - { image: gcr.io/distroless/* }
    environments:
      staging: { on_violation: warn }
    services:
      api: { on_violation: off }
  exceptions:
    - { repository: shop, service: api, environment: staging, rule: base_images, reason: migrating, until: 2027-03-31 }
repositories:
  shop: {}
services:
  - { repository: shop, name: api }
`

// An unquoted date reads as the date it says.
func TestParse_Policy(t *testing.T) {
	f, err := Parse("s.yaml", []byte(withPolicy))
	if err != nil {
		t.Fatal(err)
	}

	p := f.Policy
	if p == nil ||
		p.OnViolation != policy.Warn ||
		p.BaseImages.OnViolation != policy.Deny ||
		len(p.BaseImages.Allow) != 2 ||
		p.BaseImages.Environments["staging"].OnViolation != policy.Warn ||
		p.BaseImages.Services["api"].OnViolation != policy.Off {
		t.Fatalf("policy: %+v", p)
	}

	if len(p.Exceptions) != 1 {
		t.Fatalf("exceptions: %+v", p.Exceptions)
	}

	e := p.Exceptions[0]
	if e.Repository != "shop" ||
		e.Service != "api" ||
		e.Environment != "staging" ||
		e.Rule != policy.BaseImages ||
		e.Reason != "migrating" ||
		e.Until != "2027-03-31" {
		t.Errorf("exception: %+v", e)
	}
}

// Every problem at once: unknown fields, values, constraints, tags,
// exceptions without what they need.
func TestParse_PolicyProblems(t *testing.T) {
	_, err := Parse("s.yaml", []byte(`
environments:
  - name: staging
    branch: dev
repositories:
  shop: {}
policy:
  on_violation: block
  base_images:
    allow:
      - { image: "nginx:1.27" }
      - { image: node, version: "~> 20" }
      - { version: "^1" }
  image_scan:
    on_violation: on
    services:
      api: { on_violation: block }
  exceptions:
    - { repository: shop, service: api, environment: staging, rule: base_image, reason: migration, until: next-year }
services:
  - { repository: shop, name: api }
`))

	for _, want := range []string{
		"policy.on_violation must be warn, deny, off",
		`has a tag or digest`,
		"~> is not used here",
		"is missing its image",
		"must be a rule: base_images",
		`"next-year" is not a date`,
		"policy.image_scan.services.api.on_violation must be warn, deny, off",
		"policy.image_scan.on_violation must be warn, deny, off",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in:\n%v", want, err)
		}
	}

	_, err = Parse("s.yaml", []byte("policy:\n  base_imagez: {}\nservices: [{name: api}]\n"))
	if err == nil || !strings.Contains(err.Error(), `unknown field "base_imagez"`) {
		t.Errorf("unknown field: %v", err)
	}

	_, err = Parse("s.yaml", []byte("policy:\n  base_images: { allow: [] }\nservices: [{name: api}]\n"))
	if err == nil || !strings.Contains(err.Error(), "must list at least one image") {
		t.Errorf("empty allow: %v", err)
	}
}

// A policy is read from the GitOps repository only: a repository's own
// file can't hold one.
func TestResolve_PolicyIsTheGitOpsRepositorys(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "shop.yaml"), []byte(withPolicy), 0o644); err != nil {
		t.Fatal(err)
	}

	r := Request{Repository: "shop", Monorepo: true}

	own, err := r.Reach(FromRepository, dir, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(own); err == nil || !strings.Contains(err.Error(), "policy is the platform's") {
		t.Errorf("from the repository: %v", err)
	}

	gitops, err := r.Reach(FromGitOps, dir, "", true)
	if err != nil {
		t.Fatal(err)
	}
	m, err := Resolve(gitops)
	if err != nil || m.Policy == nil {
		t.Errorf("from the GitOps repository: %+v, %v", m, err)
	}
}

func TestParse_ImageScan(t *testing.T) {
	f, err := Parse("s.yaml", []byte(`
policy:
  image_scan:
    on_violation: deny
    trivy: v0.77.0
    severity: [CRITICAL]
    ignore_unfixed: true
    ignore_files: { api: security/api.trivyignore.yaml }
services: [{ name: api }]
`))
	if err != nil {
		t.Fatal(err)
	}

	s := f.Policy.ImageScan
	if s.OnViolation != policy.Deny ||
		s.Trivy != "v0.77.0" ||
		len(s.Severity) != 1 ||
		!s.IgnoreUnfixed ||
		s.IgnoreFiles["api"] != "security/api.trivyignore.yaml" {
		t.Errorf("%+v", s)
	}

	_, err = Parse("s.yaml", []byte(`
policy:
  image_scan:
    trivy: latest
    severity: [SEVERE]
    ignore_files: { api: ../outside }
services: [{ name: api }]
`))

	for _, want := range []string{
		"must be a Trivy release",
		`"SEVERE" must be one of`,
		"must be a path in the GitOps repository",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in:\n%v", want, err)
		}
	}
}

func TestParse_DeliveryWindows(t *testing.T) {
	f, err := Parse("s.yaml", []byte(`
policy:
  delivery_windows:
    on_violation: deny
    windows:
      - schedule: "0 17 * * 1-5"
        duration: 2h
        timezone: Europe/London
        message: "Weekday production window."
      - schedule: "0 9 * * 6"
        duration: 3h
        timezone: Europe/London
        message: "Saturday production window."
services:
  - { name: api }
`))
	if err != nil {
		t.Fatal(err)
	}

	w := f.Policy.DeliveryWindows
	if w == nil || w.OnViolation != policy.Deny || len(w.Windows) != 2 {
		t.Fatalf("delivery windows: %+v", w)
	}

	first := w.Windows[0]
	if first.Schedule != "0 17 * * 1-5" ||
		first.Duration != "2h" ||
		first.Timezone != "Europe/London" ||
		first.Message != "Weekday production window." {
		t.Errorf("first window: %+v", first)
	}

	second := w.Windows[1]
	if second.Schedule != "0 9 * * 6" ||
		second.Duration != "3h" ||
		second.Timezone != "Europe/London" ||
		second.Message != "Saturday production window." {
		t.Errorf("second window: %+v", second)
	}

	// Optional fields default as expected.
	f, err = Parse("s.yaml", []byte(`
policy:
  delivery_windows:
    windows:
      - schedule: "0 17 * * 1-5"
        duration: 2h
services:
  - { name: api }
`))
	if err != nil {
		t.Fatal(err)
	}

	w = f.Policy.DeliveryWindows
	if w == nil || len(w.Windows) != 1 {
		t.Fatalf("delivery windows defaults: %+v", w)
	}

	first = w.Windows[0]
	if first.Timezone != "" || first.Message != "" {
		t.Errorf("window defaults: %+v", first)
	}
}

func TestParse_DeliveryWindowProblems(t *testing.T) {
	tests := []struct {
		name string
		rule string
		want string
	}{
		{
			name: "missing windows",
			rule: `on_violation: deny`,
			want: "policy.delivery_windows: windows.windows must contain at least one delivery window",
		},
		{
			name: "empty windows",
			rule: `windows: []`,
			want: "policy.delivery_windows: windows.windows must contain at least one delivery window",
		},
		{
			name: "missing schedule",
			rule: `windows:
      - duration: 2h`,
			want: "windows[0]: schedule is required",
		},
		{
			name: "invalid schedule",
			rule: `windows:
      - schedule: "not-a-cron"
        duration: 2h`,
			want: "windows[0]: schedule",
		},
		{
			name: "missing duration",
			rule: `windows:
      - schedule: "0 17 * * 1-5"`,
			want: "windows[0]: duration is required",
		},
		{
			name: "invalid duration",
			rule: `windows:
      - schedule: "0 17 * * 1-5"
        duration: someday`,
			want: "windows[0]: duration",
		},
		{
			name: "zero duration",
			rule: `windows:
      - schedule: "0 17 * * 1-5"
        duration: 0s`,
			want: "windows[0]: duration must be greater than zero",
		},
		{
			name: "negative duration",
			rule: `windows:
      - schedule: "0 17 * * 1-5"
        duration: -1h`,
			want: "windows[0]: duration must be greater than zero",
		},
		{
			name: "invalid timezone",
			rule: `windows:
      - schedule: "0 17 * * 1-5"
        duration: 2h
        timezone: Invalid/Timezone`,
			want: "windows[0]: timezone",
		},
		{
			name: "invalid second window",
			rule: `windows:
      - schedule: "0 17 * * 1-5"
        duration: 2h
      - schedule: "not-a-cron"
        duration: 2h`,
			want: "windows[1]: schedule",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse("s.yaml", []byte(`
policy:
  delivery_windows:
    `+tt.rule+`
services:
  - { name: api }
`))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("want %q in:\n%v", tt.want, err)
			}
		})
	}
}

func TestParse_Blackout(t *testing.T) {
	f, err := Parse("s.yaml", []byte(`
policy:
  blackout:
    dates:
      - { from: "2026-12-24", until: "2027-01-04" }
      - { from: "2027-03-01", until: "2027-03-05" }
    message: "Deliveries are suspended."
    on_violation: deny
services:
  - { name: api }
`))
	if err != nil {
		t.Fatal(err)
	}

	b := f.Policy.Blackout
	if b == nil ||
		b.OnViolation != policy.Deny ||
		len(b.Dates) != 2 ||
		b.Dates[0].From != "2026-12-24" ||
		b.Dates[0].Until != "2027-01-04" ||
		b.Dates[1].From != "2027-03-01" ||
		b.Dates[1].Until != "2027-03-05" ||
		b.Message != "Deliveries are suspended." {
		t.Fatalf("blackout: %+v", b)
	}

	// Optional fields default as expected.
	f, err = Parse("s.yaml", []byte(`
policy:
  blackout:
    dates:
      - { from: "2026-12-24", until: "2027-01-04" }
services:
  - { name: api }
`))
	if err != nil {
		t.Fatal(err)
	}

	b = f.Policy.Blackout
	if b == nil || b.Message != "" {
		t.Errorf("blackout defaults: %+v", b)
	}
}

func TestParse_Exceptions(t *testing.T) {
	tests := []struct {
		name            string
		exception       string
		wantProblems    []string
		wantEnvironment string
	}{
		{
			name:            "valid",
			exception:       `{ repository: shop, service: api, environment: staging, rule: base_images, reason: migrating, until: 2027-03-31 }`,
			wantEnvironment: "staging",
		},
		{
			name:      "missing repository",
			exception: `{ service: api, environment: staging, rule: base_images, reason: migrating, until: 2027-03-31 }`,
			wantProblems: []string{
				"is missing its repository",
			},
		},
		{
			name:      "unknown repository",
			exception: `{ repository: shop-api, service: api, environment: staging, rule: base_images, reason: migrating, until: 2027-03-31 }`,
			wantProblems: []string{
				`repository: "shop-api" is not a repository`,
				`service: "api" is not a service in repository "shop-api"`,
			},
		},
		{
			name:      "missing service",
			exception: `{ repository: shop, environment: staging, rule: base_images, reason: migrating, until: 2027-03-31 }`,
			wantProblems: []string{
				"is missing its service",
			},
		},
		{
			name:      "unknown service",
			exception: `{ repository: shop, service: unknown, environment: staging, rule: base_images, reason: migrating, until: 2027-03-31 }`,
			wantProblems: []string{
				`service: "unknown" is not a service in repository "shop"`,
			},
		},
		{
			name:      "missing environment",
			exception: `{ repository: shop, service: api, rule: base_images, reason: migrating, until: 2027-03-31 }`,
			wantProblems: []string{
				"is missing its environment",
			},
		},
		{
			name:      "unknown environment",
			exception: `{ repository: shop, service: api, environment: production, rule: base_images, reason: migrating, until: 2027-03-31 }`,
			wantProblems: []string{
				`environment: "production" is not an environment`,
			},
		},
		{
			name:      "unknown rule",
			exception: `{ repository: shop, service: api, environment: staging, rule: unknown, reason: migrating, until: 2027-03-31 }`,
			wantProblems: []string{
				"must be a rule:",
			},
		},
		{
			name:      "unconfigured rule",
			exception: `{ repository: shop, service: api, environment: staging, rule: image_scan, reason: migrating, until: 2027-03-31 }`,
			wantProblems: []string{
				`rule: "image_scan" is not configured in policy`,
			},
		},
		{
			name:      "missing reason",
			exception: `{ repository: shop, service: api, environment: staging, rule: base_images, until: 2027-03-31 }`,
			wantProblems: []string{
				"is missing its reason",
			},
		},
		{
			name:      "invalid until",
			exception: `{ repository: shop, service: api, environment: staging, rule: base_images, reason: migrating, until: tomorrow }`,
			wantProblems: []string{
				`until`,
				`"tomorrow" is not a date`,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := `
environments:
  - name: staging
    branch: dev
repositories:
  shop: {}
policy:
  base_images:
    allow:
      - image: nginx
  exceptions:
    - ` + tt.exception + `
services:
  - { repository: shop, name: api }
`
			f, err := Parse("s.yaml", []byte(raw))

			if len(tt.wantProblems) == 0 {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if f.Policy == nil || len(f.Policy.Exceptions) != 1 {
					t.Fatalf("expected one policy exception, got %#v", f.Policy)
				}
				if got := f.Policy.Exceptions[0].Environment; got != tt.wantEnvironment {
					t.Errorf("environment = %q, want %q", got, tt.wantEnvironment)
				}
				return
			}

			if err == nil {
				t.Fatal("expected validation error")
			}

			for _, want := range tt.wantProblems {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %v, want it to contain %q", err, want)
				}
			}
		})
	}
}

func TestParse_DuplicateExceptions(t *testing.T) {
	tests := []struct {
		name       string
		exceptions string
		wantError  bool
	}{
		{
			name: "same identity",
			exceptions: `
    - { repository: shop, service: api, environment: staging, rule: base_images, reason: migrating, until: 2027-03-31 }
    - { repository: shop, service: api, environment: staging, rule: base_images, reason: migrating, until: 2027-03-31 }`,
			wantError: true,
		},
		{
			name: "different expiry",
			exceptions: `
    - { repository: shop, service: api, environment: staging, rule: base_images, reason: migrating, until: 2027-03-31 }
    - { repository: shop, service: api, environment: staging, rule: base_images, reason: extended migration, until: 2027-06-30 }`,
			wantError: true,
		},
		{
			name: "different environment",
			exceptions: `
    - { repository: shop, service: api, environment: staging, rule: base_images, reason: migrating, until: 2027-03-31 }
    - { repository: shop, service: api, environment: production, rule: base_images, reason: migrating, until: 2027-03-31 }`,
		},
		{
			name: "different repository",
			exceptions: `
    - { repository: shop, service: api, environment: staging, rule: base_images, reason: migrating, until: 2027-03-31 }
    - { repository: billing, service: api, environment: staging, rule: base_images, reason: migrating, until: 2027-03-31 }`,
		},
		{
			name: "different rule",
			exceptions: `
    - { repository: shop, service: api, environment: staging, rule: base_images, reason: migrating, until: 2027-03-31 }
    - { repository: shop, service: api, environment: staging, rule: image_scan, reason: migrating, until: 2027-03-31 }`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := `
environments:
  - name: staging
    branch: dev
  - name: production
    branch: main
repositories:
  shop: {}
  billing: {}
policy:
  base_images:
    allow:
      - image: nginx
  image_scan: {}
  exceptions:` + tt.exceptions + `
services:
  - { repository: shop, name: api }
  - { repository: billing, name: api, registry: ghcr.io/billing, values: { key: "services.billing-{name}" } }
`
			_, err := Parse("s.yaml", []byte(raw))

			if tt.wantError {
				if err == nil || !strings.Contains(err.Error(), "duplicate exception identity") {
					t.Errorf("expected duplicate exception error, got: %v", err)
				}
			} else if err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}
