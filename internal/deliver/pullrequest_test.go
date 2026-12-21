package deliver

import (
	"context"
	"strings"
	"testing"

	"github.com/intentd/waas/internal/gitops"
	"github.com/intentd/waas/internal/policy"
	"github.com/intentd/waas/internal/services"
	"github.com/intentd/waas/internal/source"
)

// proposer records the pull request proposed; open is the page of the one
// open from the head, "" for none.
type proposer struct {
	f    *fakes
	got  source.PullRequest
	open string
}

func (p *proposer) Find(_ context.Context, pr source.PullRequest) (string, error) {
	p.f.add("find " + pr.Head + " into " + pr.Base)
	return p.open, nil
}

func (p *proposer) Propose(_ context.Context, pr source.PullRequest) (string, error) {
	p.f.add("propose " + pr.Head + " into " + pr.Base)
	p.got = pr
	return "https://source.example/acme/gitops/pull/7", nil
}

// A proposed write goes to the delivery's own branch, never the GitOps
// branch, and a pull request from it is opened: its title and description
// filled in, the summary under them.
func TestBuilt_Proposed(t *testing.T) {
	r, d, f := setup(t, "build-5-sha-bbbbbbb")
	r.PullRequest = &services.PullRequest{Description: "{app} for {service} in {environment}"}
	r.GitOpsRepository = "acme/gitops"
	p := &proposer{f: f}
	d.Proposer = p
	res, err := Run(context.Background(), nil, r, d, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	tail := strings.Join(f.log[len(f.log)-3:], "\n")
	want := "commit production: Update api-production to " + tag + "\n" +
		"push-branch waas/production/api-production\n" +
		"propose waas/production/api-production into main"
	if tail != want {
		t.Errorf("did:\n%s", strings.Join(f.log, "\n"))
	}
	if p.got.Repository != "acme/gitops" || p.got.Title != "production: Update api-production to "+tag {
		t.Errorf("proposed %+v", p.got)
	}
	if !strings.HasPrefix(p.got.Body, "backend for api-production in production\n\n## Deliver\n") ||
		!strings.Contains(p.got.Body, "| Result | built |") {
		t.Errorf("body:\n%s", p.got.Body)
	}
	if res.Outcome != Proposed || res.How != "built" || res.PullRequest != "https://source.example/acme/gitops/pull/7" {
		t.Errorf("result %+v", res)
	}
}

// A run whose image an open pull request proposes already builds nothing
// and proposes nothing; once that pull request is closed, it proposes
// again.
func TestProposed_Already(t *testing.T) {
	r, d, f := setup(t, "build-5-sha-bbbbbbb")
	r.PullRequest, r.GitOpsRepository = &services.PullRequest{}, "acme/gitops"
	p := &proposer{f: f, open: "https://source.example/acme/gitops/pull/7"}
	d.Proposer = p
	f.branches = map[string]string{"waas/production/api-production": "services:\n  api-production:\n    tag: " + tag + "\n"}
	res, err := Run(context.Background(), nil, r, d, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != Unchanged || res.PullRequest != p.open || strings.Join(f.log, "\n") != "find waas/production/api-production into main" {
		t.Errorf("result %+v, did %v", res, f.log)
	}

	// Its pull request closed: built and proposed again.
	p.open, f.log = "", nil
	res, err = Run(context.Background(), nil, r, d, nil, nil)
	if err != nil || res.Outcome != Proposed || !strings.Contains(strings.Join(f.log, "\n"), "push-branch waas/production/api-production") {
		t.Errorf("closed: %v, %+v, did %v", err, res, f.log)
	}
}

// What it would promote, proposed already, is that too.
func TestProposed_AlreadyPromoted(t *testing.T) {
	r, d, f := setup(t, "build-5-sha-bbbbbbb")
	r.Promote = &Source{Service: "api-staging", Environment: "staging", Repository: reg + "/api-staging"}
	r.Promote.Target, _ = gitops.DefaultTarget("api-staging", "staging")
	r.PullRequest, r.GitOpsRepository = &services.PullRequest{}, "acme/gitops"
	d.Proposer = &proposer{f: f, open: "https://source.example/acme/gitops/pull/8"}
	f.branches = map[string]string{"waas/production/api-production": "services:\n  api-production:\n    tag: build-5-sha-bbbbbbb\n"}
	res, err := Run(context.Background(), nil, r, d, nil, nil)
	if err != nil || res.Outcome != Unchanged || res.Image.Tag != "build-5-sha-bbbbbbb" || strings.Contains(strings.Join(f.log, "\n"), "copy") {
		t.Errorf("%v, %+v, did %v", err, res, f.log)
	}
}

// A proposed write with no forge to propose it fails before anything is
// built.
func TestProposed_NeedsAForge(t *testing.T) {
	r, d, f := setup(t, "build-5-sha-bbbbbbb")
	r.PullRequest = &services.PullRequest{}
	if _, err := Run(context.Background(), nil, r, d, nil, nil); err == nil || !strings.Contains(err.Error(), "forge") || len(f.log) != 0 {
		t.Errorf("want refused before building: %v, did %v", err, f.log)
	}
}

func TestPullRequestBody(t *testing.T) {
	row := Row{Service: "api-production", Environment: "production", Image: "v1", Commit: commit, Result: "imported"}
	findings := []policy.Finding{{Rule: "image_scan", OnViolation: policy.Warn, Message: "2 HIGH",
		Vulnerabilities: []policy.Vulnerability{{ID: "CVE-1", Severity: "HIGH", Package: "stdlib"}}}}
	body := PullRequestBody("", row, findings, "")
	if !strings.HasPrefix(body, "Imported `v1`.\n\n## Deliver\n") || !strings.Contains(body, "### Policy") || !strings.Contains(body, "CVE-1") {
		t.Errorf("body:\n%s", body)
	}

	long := PullRequestBody(strings.Repeat("a line\n", 10000), row, nil, "https://ci.example/run/1")
	if len(long) > maxBody+100 || !strings.HasSuffix(long, "…cut: [the run's summary](https://ci.example/run/1) has the rest.") {
		t.Errorf("a long body is cut, the run linked: %d, ends %q", len(long), long[len(long)-80:])
	}
}

// An image built from the paths as they are, waiting in an open pull
// request, is proposed already, whatever run built it; a change to the
// paths builds and proposes again.
func TestProposed_AlreadyBuiltFromPaths(t *testing.T) {
	r, d, f := setup(t, "build-5-sha-bbbbbbb")
	r.Paths = []string{"api"}
	r.PullRequest, r.GitOpsRepository = &services.PullRequest{}, "acme/gitops"
	d.Proposer = &proposer{f: f, open: "https://source.example/acme/gitops/pull/9"}
	f.branches = map[string]string{"waas/production/api-production": "services:\n  api-production:\n    tag: build-7-sha-ddddddd\n"}
	ran := 0
	d.Compare = compareBy(func(from string) int { ran++; return map[string]int{"aaaaaaa": 1, "ddddddd": 0}[from] })
	res, err := Run(context.Background(), nil, r, d, nil, nil)
	if err != nil || res.Outcome != Unchanged || res.Image.Tag != "build-7-sha-ddddddd" || res.PullRequest != "https://source.example/acme/gitops/pull/9" {
		t.Fatalf("%v, %+v, did %v", err, res, f.log)
	}
	if strings.Contains(strings.Join(f.log, "\n"), "image ") || ran == 0 {
		t.Errorf("built: %v (compared %d)", f.log, ran)
	}

	d.Compare = compareBy(func(string) int { return 1 })
	f.log = nil
	if res, err := Run(context.Background(), nil, r, d, nil, nil); err != nil || res.Outcome != Proposed {
		t.Errorf("changed: %v, %+v", err, res)
	}
}

// The plan finds the waiting pull request as deliver does, and a delivery
// from that plan follows it; without a forge to ask, the plan builds.
func TestPreview_ProposedAlready(t *testing.T) {
	ctx := context.Background()
	r, d, f := setup(t, "build-5-sha-bbbbbbb")
	r.PullRequest, r.GitOpsRepository = &services.PullRequest{}, "acme/gitops"
	f.branches = map[string]string{"waas/production/api-production": "services:\n  api-production:\n    tag: " + tag + "\n"}
	if c, err := Preview(ctx, r, d); err != nil || c.Action != services.Build {
		t.Errorf("no forge: %v, %+v", err, c)
	}
	d.Proposer = &proposer{f: f, open: "https://source.example/acme/gitops/pull/7"}
	c, err := Preview(ctx, r, d)
	if err != nil || c.Action != services.Unchanged || c.Current != "build-1-sha-aaaaaaa" || c.Next != tag ||
		c.PullRequest != "https://source.example/acme/gitops/pull/7" {
		t.Fatalf("%v, %+v", err, c)
	}
	r.Planned = &c.Change
	if res, err := Run(ctx, nil, r, d, nil, nil); err != nil || res.Outcome != Unchanged || res.PullRequest == "" {
		t.Errorf("as planned: %v, %+v", err, res)
	}
}

// compareBy compares by the commit compared from.
type compareBy func(from string) int

func (c compareBy) Changed(_ context.Context, from, _ string, _ []string) (int, error) {
	return c(from), nil
}
