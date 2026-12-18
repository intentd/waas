package policy

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

const dockerfile = `# syntax=docker/dockerfile:1
ARG DOTNET=8.0
ARG REGISTRY=mcr.microsoft.com

FROM ${REGISTRY}/dotnet/sdk:${DOTNET} AS build
COPY . .
RUN dotnet publish

FROM node:20-alpine AS assets
RUN npm ci

FROM build AS test
RUN dotnet test

FROM --platform=linux/amd64 \
     ${REGISTRY}/dotnet/aspnet:${DOTNET}-alpine AS final
COPY --from=build /out /app
COPY --from=assets /dist /app/wwwroot

FROM alpine:3.20 AS debug
`

// The target's stages and those it reads: build args over ARG defaults,
// stages and scratch left out, a stage the target never reads too.
func TestBases(t *testing.T) {
	got, err := Bases([]byte(dockerfile), "final", [][2]string{{"DOTNET", "9.0"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []Base{
		{Image: "mcr.microsoft.com/dotnet/sdk:9.0", Line: 5},
		{Image: "node:20-alpine", Line: 9},
		{Image: "mcr.microsoft.com/dotnet/aspnet:9.0-alpine", Line: 15},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Bases:\n got %+v\nwant %+v", got, want)
	}
	// No target: the last stage alone.
	got, _ = Bases([]byte(dockerfile), "", nil)
	if len(got) != 1 || got[0].Image != "alpine:3.20" {
		t.Errorf("last stage: %+v", got)
	}
	// Defaults, and ${:-}; scratch is no image.
	got, _ = Bases([]byte("ARG TAG\nFROM nginx:${TAG:-1.27}\nFROM scratch\nCOPY --from=0 /x /x\n"), "", nil)
	if len(got) != 1 || got[0].Image != "nginx:1.27" {
		t.Errorf("defaults: %+v", got)
	}
	if _, err := Bases([]byte(dockerfile), "nope", nil); err == nil || !strings.Contains(err.Error(), `no stage "nope"`) {
		t.Errorf("unknown target: %v", err)
	}
	if _, err := Bases([]byte("# nothing\n"), "", nil); err == nil {
		t.Error("no FROM: no error")
	}
}

func TestRefuses(t *testing.T) {
	r := &BaseImageRule{Allow: []Allowed{
		{Image: "mcr.microsoft.com/dotnet/aspnet", Version: ">= 8.0, < 11"},
		{Image: "nginx", Version: "^1.27"},
		{Image: "gcr.io/distroless/*"},
		{Image: "acme/*"},
	}}
	for image, want := range map[string]string{
		"mcr.microsoft.com/dotnet/aspnet:9.0-alpine": "",
		"mcr.microsoft.com/dotnet/aspnet:6.0":        "version 6.0 is outside >= 8.0, < 11",
		"nginx:1.27.3-bookworm":                      "",
		"docker.io/library/nginx:1.29":               "",
		"nginx:2.0":                                  "version 2.0 is outside ^1.27",
		"nginx":                                      "its tag latest has no version",
		"nginx:stable":                               "its tag stable has no version",
		"nginx@sha256:abc":                           "pinned by digest alone",
		"gcr.io/distroless/static:nonroot":           "",
		"gcr.io/distroless-other/static":             "is not an allowed base image",
		"acme/base:1":                                "",
		"node:20":                                    "docker.io/library/node is not an allowed base image",
		"":                                           "empty once the build arguments are filled in",
	} {
		got := r.refuses(image)
		if want == "" && got != "" || want != "" && !strings.Contains(got, want) {
			t.Errorf("%q: %q, want %q", image, got, want)
		}
	}
}

func subject(service, env, content string) Subject {
	return Subject{Service: service, Environment: env, Dockerfile: Dockerfile{Path: "Dockerfile", Content: []byte(content)}}
}

// on_violation: the environment's, the rule's, the policy's, else warn;
// off checks nothing.
func TestCheck_OnViolation(t *testing.T) {
	today := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	p := &Policy{OnViolation: Deny, BaseImages: &BaseImageRule{
		Rule:  Rule{Environments: map[string]Environment{"staging": {OnViolation: Warn}, "dev": {OnViolation: Off}}},
		Allow: []Allowed{{Image: "nginx"}},
	}}
	s := subject("api", "production", "FROM node:20\n")
	if fs := p.Check(s, today); len(fs) != 1 || fs[0].OnViolation != Deny || !strings.Contains(fs[0].Message, "api: Dockerfile:1 FROM node:20") {
		t.Errorf("production: %+v", fs)
	}
	s.Environment = "staging"
	if fs := p.Check(s, today); len(fs) != 1 || fs[0].OnViolation != Warn {
		t.Errorf("staging: %+v", fs)
	}
	s.Environment = "dev"
	if fs := p.Check(s, today); len(fs) != 0 {
		t.Errorf("dev, off: %+v", fs)
	}
	p.OnViolation = ""
	s.Environment = "production"
	if fs := p.Check(s, today); len(fs) != 1 || fs[0].OnViolation != Warn {
		t.Errorf("default warn: %+v", fs)
	}
	// A service's own wins over its environment's and the rule's.
	p.BaseImages.Services = map[string]Service{"api": {OnViolation: Deny}, "web": {OnViolation: Off}}
	s.Environment = "staging"
	if fs := p.Check(s, today); len(fs) != 1 || fs[0].OnViolation != Deny {
		t.Errorf("api in staging: %+v", fs)
	}
	s.Service = "web"
	if fs := p.Check(s, today); len(fs) != 0 {
		t.Errorf("web, off: %+v", fs)
	}
	s.Service = "admin" // none of its own: staging's
	if fs := p.Check(s, today); len(fs) != 1 || fs[0].OnViolation != Warn {
		t.Errorf("admin in staging: %+v", fs)
	}
	var none *Policy
	if fs := none.Check(s, today); fs != nil {
		t.Errorf("no policy: %+v", fs)
	}
}

// An exception excuses its service through its until's day, then the
// finding says it ended.
func TestCheck_Exceptions(t *testing.T) {
	p := &Policy{OnViolation: Deny, BaseImages: &BaseImageRule{Allow: []Allowed{{Image: "nginx"}}},
		Exceptions: []Exception{{Service: "legacy", Rule: BaseImages, Reason: "migrating", Until: "2027-03-31"}}}
	s := subject("legacy", "production", "FROM node:20\n")
	if fs := p.Check(s, time.Date(2027, 3, 31, 23, 0, 0, 0, time.UTC)); len(fs) != 0 {
		t.Errorf("on its last day: %+v", fs)
	}
	fs := p.Check(s, time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC))
	if len(fs) != 1 || !strings.Contains(fs[0].Message, "(its exception ended 2027-03-31)") {
		t.Errorf("after: %+v", fs)
	}
	if fs := p.Check(subject("other", "production", "FROM node:20\n"), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)); len(fs) != 1 {
		t.Errorf("another service: %+v", fs)
	}
}

// A Dockerfile that can't be read, or holds no FROM, is a finding.
func TestCheck_Unreadable(t *testing.T) {
	p := &Policy{BaseImages: &BaseImageRule{Allow: []Allowed{{Image: "nginx"}}}}
	s := Subject{Service: "api", Dockerfile: Dockerfile{Path: "build/Dockerfile", Err: errors.New("no such file")}}
	if fs := p.Check(s, time.Now()); len(fs) != 1 || !strings.Contains(fs[0].Message, "build/Dockerfile can't be read") {
		t.Errorf("%+v", fs)
	}
}

func TestParseConstraint(t *testing.T) {
	for _, ok := range []string{"^1.27", "~1.27", ">= 8.0, < 11", "= 1.27.3"} {
		if _, err := ParseConstraint(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	if _, err := ParseConstraint("~> 1.27"); err == nil || !strings.Contains(err.Error(), "write ^") {
		t.Errorf("~>: %v", err)
	}
	if _, err := ParseConstraint("one point two"); err == nil {
		t.Error("nonsense: no error")
	}
}

// ScanFor: the rule's settings for the service, nil when off or excused.
func TestScanFor(t *testing.T) {
	today := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	p := &Policy{ImageScan: &ImageScanRule{Rule: Rule{OnViolation: Deny, Environments: map[string]Environment{"dev": {OnViolation: Off}}},
		IgnoreUnfixed: true, IgnoreFiles: map[string]string{"api": "security/api.trivyignore"}},
		Exceptions: []Exception{{Service: "legacy", Rule: ImageScan, Reason: "r", Until: "2027-06-30"}}}
	s := p.ScanFor("api", "production", today)
	if s == nil || s.OnViolation != Deny || !reflect.DeepEqual(s.Severity, DefaultSeverity) || !s.IgnoreUnfixed || s.IgnoreFile != "security/api.trivyignore" {
		t.Errorf("api: %+v", s)
	}
	if s := p.ScanFor("api", "dev", today); s != nil {
		t.Errorf("off in dev: %+v", s)
	}
	if s := p.ScanFor("legacy", "production", today); s != nil {
		t.Errorf("excused: %+v", s)
	}
	if s := (&Policy{}).ScanFor("api", "production", today); s != nil {
		t.Errorf("no image_scan: %+v", s)
	}
	p.ImageScan.OnViolation = Warn
	p.ImageScan.Services = map[string]Service{"vault": {OnViolation: Deny}}
	if s := p.ScanFor("vault", "production", today); s == nil || s.OnViolation != Deny {
		t.Errorf("vault denies: %+v", s)
	}
	if s := p.ScanFor("vault", "dev", today); s == nil || s.OnViolation != Deny {
		t.Errorf("vault denies in dev too: %+v", s)
	}
	if s := p.ScanFor("api", "production", today); s == nil || s.OnViolation != Warn {
		t.Errorf("api warns: %+v", s)
	}
}

// One finding, counted by severity, carrying them the most severe first.
func TestScan_Findings(t *testing.T) {
	s := &Scan{Service: "api", OnViolation: Warn}
	if fs := s.Findings("img", nil); fs != nil {
		t.Errorf("none: %+v", fs)
	}
	var vs []Vulnerability
	for i := range 6 {
		vs = append(vs, Vulnerability{ID: "CVE-H" + string(rune('0'+i)), Package: "p", Installed: "1", Severity: "HIGH"})
	}
	vs = append(vs, Vulnerability{ID: "CVE-C", Package: "openssl", Installed: "3.0.1", Fixed: "3.0.2", Severity: "CRITICAL"})
	fs := s.Findings("img:1", vs)
	if len(fs) != 1 || fs[0].Rule != ImageScan || fs[0].OnViolation != Warn {
		t.Fatalf("%+v", fs)
	}
	if want := "api: img:1 has 7 known vulnerabilities (1 CRITICAL, 6 HIGH)"; fs[0].Message != want {
		t.Errorf("message:\n%s", fs[0].Message)
	}
	if v := fs[0].Vulnerabilities; len(v) != 7 || v[0].ID != "CVE-C" || v[1].ID != "CVE-H0" {
		t.Errorf("vulnerabilities %+v", v)
	}
}

// The summary is a line a finding, and a table of a scan's
// vulnerabilities, linked to their advisories, the cells escaped.
func TestSummary(t *testing.T) {
	if Summary(nil) != "" {
		t.Error("no findings: a summary")
	}
	vs := []Vulnerability{{ID: "CVE-1", URL: "https://avd.example/cve-1", Package: "a|b", Installed: "1", Fixed: "2", Severity: "CRITICAL"},
		{ID: "CVE-2", Package: "c", Installed: "3", Severity: "HIGH"}}
	got := Summary([]Finding{{Rule: ImageScan, OnViolation: Warn, Message: "api: img has 2", Vulnerabilities: vs},
		{Rule: Signing, OnViolation: Deny, Message: "api: unsigned"}})
	for _, want := range []string{"### Policy", "⚠️ `image_scan` api: img has 2",
		"| Severity | Vulnerability | Package | Installed | Fixed in |",
		"| CRITICAL | [CVE-1](https://avd.example/cve-1) | a\\|b | 1 | 2 |", "| HIGH | CVE-2 | c | 3 | no fix yet |",
		"❌ `signing` api: unsigned"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	many := make([]Vulnerability, listed+3)
	if got := Summary([]Finding{{Rule: ImageScan, Vulnerabilities: many}}); !strings.Contains(got, "and 3 more.") {
		t.Errorf("not capped:\n%s", got)
	}
}

func TestCleanIgnoreFile(t *testing.T) {
	if p, err := CleanIgnoreFile("security/./api.trivyignore"); err != nil || p != "security/api.trivyignore" {
		t.Errorf("%q, %v", p, err)
	}
	for _, bad := range []string{"", "/etc/x", "../x", "a/../../x"} {
		if _, err := CleanIgnoreFile(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

// signing: the image is signed, and with sbom its SBOM attested too.
func TestCheck_Signing(t *testing.T) {
	today := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	p := &Policy{Signing: &SigningRule{Rule: Rule{OnViolation: Deny}, SBOM: true},
		Exceptions: []Exception{{Service: "legacy", Rule: Signing, Reason: "r", Until: "2027-06-30"}}}
	for name, tc := range map[string]struct {
		s    Subject
		want string
	}{
		"signed with its SBOM": {Subject{Service: "api", Signed: true, SBOM: true}, ""},
		"unsigned":             {Subject{Service: "api"}, "api: its image isn't signed"},
		"no SBOM":              {Subject{Service: "api", Signed: true}, "api: its image is signed without its SBOM"},
		"excused":              {Subject{Service: "legacy"}, ""},
	} {
		fs := p.Check(tc.s, today)
		got := ""
		if len(fs) > 0 {
			got = fs[0].Message
			if fs[0].Rule != Signing || fs[0].OnViolation != Deny {
				t.Errorf("%s: %+v", name, fs[0])
			}
		}
		if !strings.HasPrefix(got, tc.want) || (tc.want == "") != (got == "") {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	// Without sbom, signing alone meets it.
	p.Signing.SBOM = false
	if fs := p.Check(Subject{Service: "api", Signed: true}, today); len(fs) != 0 {
		t.Errorf("signed, sbom not required: %+v", fs)
	}
}

// An imported service's Dockerfile is one FROM: anything more is a build.
func TestImageOnly(t *testing.T) {
	g, err := ImageOnly([]byte("# syntax=docker/dockerfile:1\n# keycloak, pinned\nARG VERSION=26.1.2\nFROM --platform=linux/amd64 quay.io/keycloak/keycloak:${VERSION}@sha256:abc\n"), nil)
	if err != nil || g != (Given{Image: "quay.io/keycloak/keycloak:26.1.2@sha256:abc", Name: "quay.io/keycloak/keycloak", Tag: "26.1.2", Digest: "sha256:abc", Line: 4}) {
		t.Errorf("%+v, %v", g, err)
	}
	if g, err := ImageOnly([]byte("ARG VERSION=1\nFROM localhost:5000/nginx:${VERSION}\n"), [][2]string{{"VERSION", "1.27"}}); err != nil || g.Tag != "1.27" || g.Name != "localhost:5000/nginx" {
		t.Errorf("args: %+v, %v", g, err)
	}
	for content, want := range map[string]string{
		"FROM nginx:1.27\nRUN apk add curl\n": "line 2 is RUN",
		"FROM nginx:1.27\nFROM redis:7\n":     "2 FROMs",
		"FROM nginx:1.27 AS web\n":            "a stage name is for a build",
		"FROM nginx\n":                        "names no tag",
		"FROM nginx@sha256:abc\n":             "names no tag",
		"# nothing\n":                         "0 FROMs",
		"ENV A=1\nFROM nginx:1.27\n":          "line 1 is ENV",
		"FROM nginx:1.27\nARG LATE=1\n":       "line 2 is ARG",
		"FROM localhost:5000/nginx\n":         "names no tag",
	} {
		if _, err := ImageOnly([]byte(content), nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", content, err, want)
		}
	}
}
