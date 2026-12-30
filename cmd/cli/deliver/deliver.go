// Package deliver is waas deliver: one service, start to finish.
package deliver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/intentd/waas/cmd/cli/cmdutil"
	"github.com/intentd/waas/internal/build"
	"github.com/intentd/waas/internal/ci"
	"github.com/intentd/waas/internal/config"
	"github.com/intentd/waas/internal/dashboard"
	dl "github.com/intentd/waas/internal/deliver"
	"github.com/intentd/waas/internal/env"
	"github.com/intentd/waas/internal/gitops"
	"github.com/intentd/waas/internal/metrics"
	"github.com/intentd/waas/internal/notify"
	"github.com/intentd/waas/internal/policy"
	"github.com/intentd/waas/internal/registry"
	"github.com/intentd/waas/internal/scan"
	"github.com/intentd/waas/internal/services"
	"github.com/intentd/waas/internal/sign"
	"github.com/intentd/waas/internal/source"
	"github.com/intentd/waas/internal/tests"
)

// flags are waas deliver's run.
type flags struct {
	plan, service, result, gitopsDir string
	insecure                         bool
	// r is the delivery, from the plan.
	r dl.Request
	// findings are the plan's policy findings of the service.
	findings policy.Findings
}

// Command is waas deliver. getCI is the CI it reports to.
func Command(getCI func() ci.Context) *cobra.Command {
	var f flags
	cmd := &cobra.Command{
		Use:   "deliver",
		Short: "deliver one service of a plan: promote or build, sign, and write it to the GitOps repository",
		Long: `Delivers one service of a plan: promotes or builds its image, tests it,
pushes and signs it, then writes it to the GitOps repository, or, for a
service with pull_request, proposes the write in a pull request; for a
service with write: false, it stops once the image is pushed and signed.`,
		Example: `  waas deliver --plan plan.json --service api --result results/api.json`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c := getCI()
			l, err := cmdutil.Layers(cmd)
			if err != nil {
				return err
			}
			res, s, err := run(cmd, c, &f, l)
			status := "success"
			if err != nil {
				status = "failure"
			}
			outs := [][2]string{
				{"outcome", string(res.Outcome)},
				{"status", status},
				{"duration", strconv.Itoa(int(res.Duration.Seconds()))},
				{"no-changes", strconv.FormatBool(res.Outcome == dl.Unchanged)},
				{"promoted", strconv.FormatBool(res.Outcome == dl.Promoted)},
				{"image-tag", res.Image.Tag},
				{"image", res.Shown},
				{"file", res.File},
				{"pull-request", res.PullRequest},
			}
			if oerr := c.Output(outs...); oerr != nil {
				err = errors.Join(err, oerr)
			}
			tag := res.Image.Tag
			if tag == "" {
				tag = f.r.Tag
			}
			if perr := res.Findings.Report(c); perr != nil {
				err = errors.Join(err, perr)
			}
			r := notify.Result{Service: f.r.Service, Environment: f.r.Environment, Outcome: string(res.Outcome), Status: status,
				Image: res.Shown, Tag: tag, Duration: int(res.Duration.Seconds()),
				PolicyWarnings: policy.Count(append(f.findings, res.Findings...), policy.Warn)}
			if res.PullRequest != "" {
				r.Links = append(r.Links, dashboard.Link{Label: "Pull request", Text: f.r.Service + " in " + f.r.Environment, URL: res.PullRequest})
			}
			// Proposed, nothing is deployed yet: no live deployment.
			if d := s.Dashboards; d != nil && d.GitOps != nil && res.PullRequest == "" {
				if l, ok := dashboard.Live(d.GitOps.Name, d.GitOps.URL, f.r.Environment, res.File, f.r.Service); ok {
					r.Links = append(r.Links, l)
				}
			}
			if res.Outcome.Recorded() {
				if l, ok := record(cmd, c, metrics.From(s.Dashboards), r, res.Findings); ok {
					r.Links = append(r.Links, l)
				}
			}
			links, lerr := dashboard.Usable(r.Links)
			if lerr != nil {
				fmt.Fprintln(cmd.ErrOrStderr(), "⚠️", lerr)
			}
			r.Links = links
			if f.result != "" {
				if werr := r.Write(f.result); werr != nil {
					err = errors.Join(err, werr)
				}
			}
			if err != nil {
				return failure(c, "Deliver of "+or(f.r.Service, f.service), err, r.Links)
			}
			return c.Summary(dl.Summary(dl.Row{Service: f.r.Service, Environment: f.r.Environment, Image: res.Shown,
				Commit: f.r.Commit, Result: res.How, File: res.File, Links: r.Links}))
		},
	}
	fs := cmd.Flags()
	fs.StringVarP(&f.plan, "plan", "p", "", "the plan file, as waas plan writes it (default: waas.yaml's plan)")
	fs.StringVarP(&f.service, "service", "s", "", "the service's name in the plan")
	fs.StringVar(&f.result, "result", "", "write how the delivery ended to this file, as JSON, for waas notify --results")
	fs.StringVar(&f.gitopsDir, "gitops-dir", "", "a checkout of the GitOps repository, instead of cloning gitops.repo")
	fs.BoolVar(&f.insecure, "insecure", false, "allow plain HTTP, for a local registry")
	return cmd
}

// record records the delivery where s says (waas.yaml's
// dashboards.deliveries), when it says somewhere, and is where it can be
// seen; ok false when nowhere. A record that fails is reported, never
// failing the delivery.
func record(cmd *cobra.Command, c ci.Context, s metrics.Settings, r notify.Result, scanned policy.Findings) (dashboard.Link, bool) {
	var d metrics.Delivery
	metrics.Fill(&d, r)
	d.Vulnerabilities = scanned
	link, recorded, err := s.WithSecrets().Record(cmd.Context(), c, d)
	switch {
	case err != nil:
		fmt.Fprintf(cmd.ErrOrStderr(), "⚠️ The delivery was not recorded: %v\n", err)
	case recorded:
		fmt.Fprintf(cmd.OutOrStdout(), "📊 Recorded %s in %s: %s, %ds\n", d.Service, d.Environment, d.Status, d.Duration)
		if link.URL != "" {
			fmt.Fprintf(cmd.OutOrStdout(), "🔗 %s\n", link.URL)
			return link, true
		}
	}
	return dashboard.Link{}, false
}

// run delivers the plan's service, with the settings l and the plan's
// GitOps repository's waas.yaml make, which it returns too.
func run(cmd *cobra.Command, c ci.Context, f *flags, l config.Layers) (dl.Result, *config.Config, error) {
	ctx, out := cmd.Context(), cmd.OutOrStdout()
	s := l.Merged()
	if f.plan == "" {
		f.plan = s.Plan
	}
	if f.plan == "" || f.service == "" {
		return dl.Result{}, s, errors.New("deliver: --plan and --service")
	}
	p, entry, err := readPlan(f.plan, f.service)
	if err != nil {
		return dl.Result{}, s, err
	}
	if p.BuildOnly {
		return dl.Result{}, s, errors.New("deliver: the plan is from waas plan --build: plan the push to deliver it")
	}
	// The GitOps repository's waas.yaml, as the plan read it.
	l.GitOps = p.Config
	s = l.Merged()
	f.findings = entry.Findings()
	if f.r, err = request(c, p, entry, f.service, s); err != nil {
		return dl.Result{}, s, err
	}
	r := &f.r

	trivy := scan.Trivy{CacheDir: env.Get(env.TrivyCache, "")}
	testHost, testUser := ci.GitDefaults(c, "", "")
	tr := &runner{root: ".", service: r.Service, toolchain: r.Project.Toolchain(), c: c, out: out,
		git: tests.Git{Host: testHost, User: testUser, Getenv: os.Getenv}}
	defer tr.close()
	d := dl.Deps{Registry: registry.Remote{Insecure: f.insecure}, Builder: build.Docker{}, Out: out,
		Tests: tr, Scanner: trivy}
	if sg := p.Signing; sg != nil {
		keyless := sg.Keyless != nil && sg.Keyless.Enabled
		var identity, issuer string
		if keyless {
			identity, issuer = sg.Keyless.Identity, sg.Keyless.Issuer
		}
		if d.Signer, d.Verifier, err = sign.From(sg.Key, keyless, identity, issuer, c.Slug()); err != nil {
			return dl.Result{}, s, err
		}
		if sg.AttestsSBOM() {
			d.SBOM = trivy
		}
	}
	if r.Compares() {
		if d.Compare, err = source.For(c, s.Deliver.Compare, "", env.Get(env.GitHubToken, ""), ""); err != nil {
			return dl.Result{}, s, err
		}
	}

	if r.NoWrite {
		res, err := dl.Run(ctx, entry, *r, d, p)
		return res, s, err
	}
	src := s.GitOps
	host, user := ci.GitDefaults(c, src.Host, src.User)
	g, done, err := gitops.Checkout(ctx, gitops.Source{Dir: f.gitopsDir, Repo: src.Repo, Host: host, Ref: src.Ref,
		User: user, Token: env.Get(env.GitToken, ""), Author: gitops.Author{Name: src.Author.Name, Email: src.Author.Email}})
	if err != nil {
		return dl.Result{}, s, fmt.Errorf("deliver: %w", err)
	}
	defer done()
	d.GitOpsDir, d.Git = g.Dir, g
	if r.PullRequest != nil {
		if r.GitOpsRepository, d.Proposer, err = dl.ProposerFor(c, src.Repo, host, env.Get(env.GitToken, "")); err != nil {
			return dl.Result{}, s, fmt.Errorf("deliver: pull_request: %w", err)
		}
	}
	res, err := dl.Run(ctx, entry, *r, d, p)
	return res, s, err
}

// runner runs the tests, reporting to the CI; the repositories they check
// out are cloned by Check and removed by close.
type runner struct {
	root, service string
	toolchain     build.Toolchain
	c             ci.Context
	out           io.Writer
	git           tests.Git
	checkouts     tests.Checkouts
	done          func()
}

var (
	_ dl.Tester  = (*runner)(nil)
	_ dl.Builder = build.Docker{}
)

func (t *runner) Check(ctx context.Context, all []services.Test) error {
	checkouts, done, err := tests.Clone(ctx, all, t.git)
	if err != nil {
		return err
	}
	t.checkouts, t.done = checkouts, done
	return tests.Check(tests.Options{Root: t.root, Checkouts: t.checkouts, Toolchain: t.toolchain}, all)
}

func (t *runner) Run(ctx context.Context, ts []services.Test, p services.Phase, image string) error {
	return runTests(ctx, t.c, ts, tests.Options{Root: t.root, Checkouts: t.checkouts, Phase: p, Service: t.service,
		Image: image, Toolchain: t.toolchain, Jig: "jig", Out: t.out})
}

func (t *runner) close() {
	if t.done != nil {
		t.done()
	}
}
