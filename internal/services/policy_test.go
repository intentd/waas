package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/intentd/waas/internal/policy"
)

const withPolicy = `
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
    - { service: api, rule: base_images, reason: migrating, until: 2027-03-31 }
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
	if p == nil || p.OnViolation != policy.Warn || p.BaseImages.OnViolation != policy.Deny ||
		len(p.BaseImages.Allow) != 2 || p.BaseImages.Environments["staging"].OnViolation != policy.Warn ||
		p.BaseImages.Services["api"].OnViolation != policy.Off {
		t.Fatalf("policy: %+v", p)
	}
	if len(p.Exceptions) != 1 || p.Exceptions[0].Until != "2027-03-31" {
		t.Errorf("exceptions: %+v", p.Exceptions)
	}
}

// Every problem at once: unknown fields, values, constraints, tags,
// exceptions without what they need.
func TestParse_PolicyProblems(t *testing.T) {
	_, err := Parse("s.yaml", []byte(`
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
    - { service: api, rule: base_image, until: next-year }
services:
  - { name: api }
`))
	for _, want := range []string{
		"policy.on_violation must be warn, deny, off",
		`has a tag or digest`,
		"~> is not used here",
		"is missing its image",
		"must be a rule: base_images",
		"is missing its reason",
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
	if s.OnViolation != policy.Deny || s.Trivy != "v0.77.0" || len(s.Severity) != 1 || !s.IgnoreUnfixed || s.IgnoreFiles["api"] != "security/api.trivyignore.yaml" {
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
	for _, want := range []string{"must be a Trivy release", `"SEVERE" must be one of`, "must be a path in the GitOps repository"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in:\n%v", want, err)
		}
	}
}

func TestParse_DeliveryWindow(t *testing.T) {
	f, err := Parse("s.yaml", []byte(`
policy:
  delivery_window:
    schedule: "0 17 * * 1-5"
    duration: 2h
    timezone: Europe/London
    message: "Production maintenance window."
    on_violation: deny
services:
  - { name: api }
`))
	if err != nil {
		t.Fatal(err)
	}

	w := f.Policy.DeliveryWindow
	if w == nil ||
		w.OnViolation != policy.Deny ||
		w.Schedule != "0 17 * * 1-5" ||
		w.Duration != "2h" ||
		w.Timezone != "Europe/London" ||
		w.Message != "Production maintenance window." {
		t.Fatalf("delivery_window: %+v", w)
	}

	// Optional fields default as expected.
	f, err = Parse("s.yaml", []byte(`
policy:
  delivery_window:
    schedule: "0 17 * * 1-5"
    duration: 2h
services:
  - { name: api }
`))
	if err != nil {
		t.Fatal(err)
	}
	w = f.Policy.DeliveryWindow
	if w == nil || w.Timezone != "" || w.Message != "" {
		t.Errorf("delivery_window defaults: %+v", w)
	}
}

func TestParse_DeliveryWindowProblems(t *testing.T) {
	tests := []struct {
		name string
		rule string
		want string
	}{
		{
			name: "missing schedule",
			rule: `duration: 2h`,
			want: "delivery_window.schedule is required",
		},
		{
			name: "invalid schedule",
			rule: `schedule: "not-a-cron"
    duration: 2h`,
			want: "delivery_window.schedule",
		},
		{
			name: "missing duration",
			rule: `schedule: "0 17 * * 1-5"`,
			want: "delivery_window.duration is required",
		},
		{
			name: "invalid duration",
			rule: `schedule: "0 17 * * 1-5"
    duration: someday`,
			want: "delivery_window.duration",
		},
		{
			name: "zero duration",
			rule: `schedule: "0 17 * * 1-5"
    duration: 0s`,
			want: "delivery_window.duration must be greater than zero",
		},
		{
			name: "invalid timezone",
			rule: `schedule: "0 17 * * 1-5"
    duration: 2h
    timezone: Invalid/Timezone`,
			want: "delivery_window.timezone",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse("s.yaml", []byte(`
policy:
  delivery_window:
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
