package deliver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/intentd/waas/internal/policy"
	"github.com/intentd/waas/internal/scan"
	"github.com/intentd/waas/internal/services"
)

// Recheck reads the service's own Dockerfile and stage, with its build
// arguments, and fails only on a denial.
func TestRecheck(t *testing.T) {
	root := t.TempDir()
	dockerfile := "ARG SERVICE_DIR\nFROM mcr.microsoft.com/dotnet/aspnet:8.0 AS ok\nFROM node:${SERVICE_DIR} AS web\n"
	if err := os.WriteFile(filepath.Join(root, "web.Dockerfile"), []byte(dockerfile), 0o644); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"SERVICE_DIR": "20"}
	e := services.Entry{"name": "web", "build": map[string]any{"dockerfile": "web.Dockerfile", "target": "web", "args": args}}
	p := &services.Plan{Policy: &policy.Policy{OnViolation: policy.Deny,
		BaseImages: &policy.BaseImageRule{Allow: []policy.Allowed{{Image: "mcr.microsoft.com/dotnet/aspnet"}}}}}
	p.Name = "production"
	err := Recheck(p, e, root, time.Now())
	if err == nil || !strings.Contains(err.Error(), "web.Dockerfile:3 FROM node:20") {
		t.Errorf("err = %v", err)
	}
	e["build"] = map[string]any{"dockerfile": "web.Dockerfile", "target": "ok", "args": args}
	if err := Recheck(p, e, root, time.Now()); err != nil {
		t.Errorf("allowed stage: %v", err)
	}
	p.Policy.OnViolation = policy.Warn
	e["build"] = map[string]any{"dockerfile": "web.Dockerfile", "target": "web", "args": args}
	if err := Recheck(p, e, root, time.Now()); err != nil {
		t.Errorf("a warning fails: %v", err)
	}
}

type scanner struct {
	f     *fakes
	found []policy.Vulnerability
	// ignore is the ignore file the scan was given, and what it held.
	ignore, held *string
}

func (s scanner) Scan(_ context.Context, image string, o scan.Options) ([]policy.Vulnerability, error) {
	s.f.add("scan " + image + " " + strings.Join(o.Severity, ","))
	raw, err := os.ReadFile(o.IgnoreFile)
	if err != nil {
		return nil, err
	}
	*s.ignore, *s.held = o.IgnoreFile, string(raw)
	return s.found, nil
}

// The image is loaded, scanned, and pushed only when nothing denies; the
// ignore file is the GitOps repository's, else an empty one of waas's own.
func TestRun_Scan(t *testing.T) {
	vuln := []policy.Vulnerability{{ID: "CVE-2026-1", Package: "openssl", Installed: "3.0.1", Fixed: "3.0.2", Severity: "CRITICAL"}}
	image := reg + "/api-production:" + tag
	for name, tc := range map[string]struct {
		on       policy.OnViolation
		found    []policy.Vulnerability
		ignore   string
		pushed   bool
		findings int
	}{
		"clean":                         {policy.Deny, nil, "", true, 0},
		"warns":                         {policy.Warn, vuln, "", true, 1},
		"denies":                        {policy.Deny, vuln, "", false, 1},
		"the GitOps repo's ignore file": {policy.Deny, nil, "security/api.trivyignore", true, 0},
	} {
		t.Run(name, func(t *testing.T) {
			r, d, f := setup(t, "build-5-sha-bbbbbbb")
			if tc.ignore != "" {
				path := filepath.Join(d.GitOpsDir, tc.ignore)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("CVE-2026-9\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			var ignore, held string
			d.Scanner = scanner{f: f, found: tc.found, ignore: &ignore, held: &held}
			r.Scan = &policy.Scan{Service: "api", OnViolation: tc.on, Severity: []string{"CRITICAL", "HIGH"}, IgnoreFile: tc.ignore}
			res, err := Run(context.Background(), nil, r, d, nil)
			log := strings.Join(f.log, "\n")
			if !strings.Contains(log, "image "+image+" load=yes") || !strings.Contains(log, "scan "+image+" CRITICAL,HIGH") {
				t.Errorf("not loaded and scanned:\n%s", log)
			}
			if pushed := strings.Contains(log, "push-image"); pushed != tc.pushed || (err == nil) != tc.pushed {
				t.Errorf("pushed %v, err %v:\n%s", pushed, err, log)
			}
			if len(res.Findings) != tc.findings {
				t.Errorf("findings: %+v", res.Findings)
			}
			if tc.ignore != "" && (ignore != filepath.Join(d.GitOpsDir, tc.ignore) || held != "CVE-2026-9\n") {
				t.Errorf("ignore file %q held %q", ignore, held)
			}
			if tc.ignore == "" && (ignore == "" || held != "") {
				t.Errorf("no ignore file of the platform's: %q held %q", ignore, held)
			}
		})
	}
}

// An ignore file that leaves the GitOps checkout, or isn't there, fails
// before anything is pushed.
func TestRun_ScanIgnoreFileProblems(t *testing.T) {
	for _, path := range []string{"../outside", "security/missing"} {
		r, d, f := setup(t, "build-5-sha-bbbbbbb")
		var ignore, held string
		d.Scanner = scanner{f: f, ignore: &ignore, held: &held}
		r.Scan = &policy.Scan{Service: "api", OnViolation: policy.Deny, Severity: []string{"HIGH"}, IgnoreFile: path}
		if _, err := Run(context.Background(), nil, r, d, nil); err == nil || strings.Contains(strings.Join(f.log, "\n"), "push-image") {
			t.Errorf("%s: err %v, log %v", path, err, f.log)
		}
	}
}

// An exception belongs to a repository's service, not every service with
// the same name in another repository.
func TestCheckPolicy_ExceptionRepository(t *testing.T) {
	p := &services.Plan{
		Name: "production",
		Policy: &policy.Policy{
			OnViolation: policy.Deny,
			BaseImages: &policy.BaseImageRule{
				Rule: policy.Rule{OnViolation: policy.Deny},
				Allow: []policy.Allowed{
					{Image: "mcr.microsoft.com/dotnet/aspnet"},
				},
			},
			Exceptions: []policy.Exception{
				{
					Repository:  "shop",
					Service:     "api",
					Rule:        policy.BaseImages,
					Environment: "production",
					Reason:      "migration",
					Until:       "2027-03-31",
				},
			},
		},
		Services: services.Entries{
			{"repository": "shop", "name": "api", "action": services.Build},
			{"repository": "billing", "name": "api", "action": services.Build},
		},
	}
	p.Deliver = true

	root := t.TempDir()
	if err := os.WriteFile(
		filepath.Join(root, "Dockerfile"),
		[]byte("FROM node:20\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	fs := CheckPolicy(p, root, time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC))

	if len(fs) != 1 {
		t.Fatalf("got %d findings, want 1: %+v", len(fs), fs)
	}
	if !fs.Denied() {
		t.Errorf("findings should deny: %+v", fs)
	}
}

// An environment-scoped exception only excuses the service in that environment.
func TestCheckPolicy_ExceptionEnvironment(t *testing.T) {
	p := &services.Plan{
		Name: "production",
		Policy: &policy.Policy{
			OnViolation: policy.Deny,
			BaseImages: &policy.BaseImageRule{
				Rule: policy.Rule{OnViolation: policy.Deny},
				Allow: []policy.Allowed{
					{Image: "mcr.microsoft.com/dotnet/aspnet"},
				},
			},
			Exceptions: []policy.Exception{
				{
					Repository:  "shop",
					Service:     "api",
					Environment: "staging",
					Rule:        policy.BaseImages,
					Reason:      "migration",
					Until:       "2027-03-31",
				},
			},
		},
		Services: services.Entries{
			{"repository": "shop", "name": "api", "action": services.Build},
		},
	}
	p.Deliver = true

	fs := CheckPolicy(p, t.TempDir(), time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC))

	if len(fs) != 1 {
		t.Fatalf("got %d findings, want 1: %+v", len(fs), fs)
	}
	if !fs.Denied() {
		t.Errorf("findings should deny: %+v", fs)
	}

	p.Name = "staging"
	fs = CheckPolicy(p, t.TempDir(), time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC))
	if len(fs) != 0 {
		t.Errorf("staging exception should excuse the service: %+v", fs)
	}
}
