package deliver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/intentd/waas/internal/policy"
	"github.com/intentd/waas/internal/registry"
	"github.com/intentd/waas/internal/scan"
	"github.com/intentd/waas/internal/services"
)

// DefaultDockerfile is the Dockerfile a service builds from when it names
// none.
const DefaultDockerfile = "Dockerfile"

// CheckPolicy checks each service of p that changes (Work) against p's
// policy, its Dockerfile read under root, the repository's checkout, on
// today. Each service carries its findings; all of them are returned.
func CheckPolicy(p *services.Plan, root string, today time.Time) policy.Findings {
	if p.Policy == nil {
		return nil
	}
	var all policy.Findings
	for _, e := range p.Work() {
		fs := p.Policy.Check(Subject(p, e, root), today)
		e.SetFindings(fs)
		all = append(all, fs...)
	}
	return all
}

// RecheckTime checks the clock's rules again for e, just before its write:
// an error naming each denial.
func RecheckTime(p *services.Plan, e services.Entry, now time.Time) error {
	if p.Policy == nil {
		return nil
	}
	var denied []string
	pol := policySubject(p, e)

	for _, f := range p.Policy.CheckTime(pol, now) {
		if f.OnViolation == policy.Deny {
			denied = append(denied, f.Message)
		}
	}
	if len(denied) == 0 {
		return nil
	}
	return fmt.Errorf("the policy denies %s:\n  - %s", e.Name(), strings.Join(denied, "\n  - "))
}

// Subject is entry e's delivery in plan p, as the policy checks it: its
// Dockerfile under root, its stage and its build arguments.
func Subject(p *services.Plan, e services.Entry, root string) policy.Subject {
	s := policySubject(p, e)
	path := dockerfileOf(e)

	d := policy.Dockerfile{
		Path:   path,
		Target: e.Build().Target,
		Args:   e.Build().Args,
	}
	d.Content, d.Err = os.ReadFile(filepath.Join(root, path))

	s.Dockerfile = d
	s.Digest = baseDigest
	return s
}

// policySubject is entry e's identity in plan p, as the policy checks it.
func policySubject(p *services.Plan, e services.Entry) policy.Subject {
	return policy.Subject{
		Repository:  e.Repository(),
		Service:     e.Name(),
		Environment: p.Name,
	}
}

// Recheck checks e, a service of p, again, as a delivery from the plan is
// about to build it: an error naming each denial. The plan checked the
// same commit; this holds when a delivery runs without its plan's check.
func Recheck(p *services.Plan, e services.Entry, root string, today time.Time) error {
	if p.Policy == nil {
		return nil
	}
	var denied []string
	for _, f := range p.Policy.Check(Subject(p, e, root), today) {
		if f.OnViolation == policy.Deny {
			denied = append(denied, f.Message)
		}
	}
	if len(denied) == 0 {
		return nil
	}
	return fmt.Errorf("the policy denies %s:\n  - %s", e.Name(), strings.Join(denied, "\n  - "))
}

// scanImage scans image as s says: its ignore file read from the GitOps
// checkout, else an empty one, so the service repository's .trivyignore is
// never read. The findings, and an error when they deny.
func scanImage(ctx context.Context, s *policy.Scan, image string, d Deps, out io.Writer) (policy.Findings, error) {
	if d.Scanner == nil {
		return nil, errors.New("the policy scans images, and no scanner is set")
	}
	ignore, done, err := ignoreFile(s.IgnoreFile, d.GitOpsDir)
	if err != nil {
		return nil, err
	}
	defer done()
	vs, err := d.Scanner.Scan(ctx, image, scan.Options{Severity: s.Severity, IgnoreUnfixed: s.IgnoreUnfixed, IgnoreFile: ignore})
	if err != nil {
		return nil, err
	}
	fs := s.Findings(image, vs)
	if len(fs) == 0 {
		fmt.Fprintf(out, "✅ Scanned %s: no known %s vulnerabilities\n", image, strings.Join(s.Severity, ", "))
		return nil, nil
	}
	if fs.Denied() {
		return fs, fmt.Errorf("the policy denies it: %s", fs[0].Message)
	}
	fmt.Fprintln(out, "⚠️", fs[0].Message)
	return fs, nil
}

// ignoreFile is the path of the ignore file the scan reads: rel in the
// GitOps checkout dir, or, rel "", an empty file of its own, removed by done.
func ignoreFile(rel, dir string) (path string, done func(), err error) {
	if rel != "" {
		clean, err := policy.CleanIgnoreFile(rel)
		if err != nil {
			return "", nil, err
		}
		path = filepath.Join(dir, clean)
		if _, err := os.Stat(path); err != nil {
			return "", nil, fmt.Errorf("the ignore file %s isn't in the GitOps repository: %w", clean, err)
		}
		return path, func() {}, nil
	}
	f, err := os.CreateTemp("", "waas-trivyignore-*")
	if err != nil {
		return "", nil, err
	}
	f.Close()
	return f.Name(), func() { os.Remove(f.Name()) }, nil
}

// baseDigest looks a base image's digest up, only for a by_digest finding.
func baseDigest(ref string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return registry.Remote{}.Digest(ctx, ref)
}
