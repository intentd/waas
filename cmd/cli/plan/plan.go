// Package plan is waas plan: what a push delivers.
package plan

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/intentd/waas/cmd/cli/cmdutil"
	"github.com/intentd/waas/internal/ci"
	"github.com/intentd/waas/internal/config"
	dl "github.com/intentd/waas/internal/deliver"
	"github.com/intentd/waas/internal/env"
	"github.com/intentd/waas/internal/gitops"
	pl "github.com/intentd/waas/internal/pipeline"
	"github.com/intentd/waas/internal/policy"
	"github.com/intentd/waas/internal/registry"
	"github.com/intentd/waas/internal/services"
	"github.com/intentd/waas/internal/source"
)

// onlineFlags are what an online plan reaches beyond the settings: the
// GitOps repository's checkout, the run's tag and commit, and plain HTTP.
type onlineFlags struct {
	offline, insecure bool
	gitopsDir         string
	tag, commit       string
}

// Command is waas plan. getCI is the CI the run is in.
func Command(getCI func() ci.Context) *cobra.Command {
	var byName, forBuild bool
	var branch, merged, output string
	var o onlineFlags
	cmd := &cobra.Command{
		Use:   "plan",
		Short: "what a push delivers: its branch's environment, and what each service there will do",
		Long: `Plans a push, as terraform plan does: the environment its branch delivers
to, and what each service there will do: stay unchanged, be promoted or be
built. Online (the default), it reads the GitOps repository and the registry,
and checks both take pushes before any delivery starts.`,
		Example: `  waas plan -o plan.json
  waas plan --offline --set services.file=services`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			l, err := cmdutil.Layers(cmd)
			if err != nil {
				return err
			}
			c := getCI()
			s := l.Merged()
			if branch == "" {
				branch = c.Branch()
			}
			// The services file: in this repository, or in the GitOps
			// repository, cloned once for the plan to read too.
			src := gitopsSource(c, s, o.gitopsDir, forBuild)
			// Run in the GitOps repository itself, with no repository named,
			// it plans every service of its catalog.
			whole := s.Services.EffectiveServiceFrom() == services.FromGitOps && inWorkingDir(src.Dir) &&
				s.Services.File == "" && s.Repository.Name == "" && s.Repository.Service == "" && env.Get(env.Repository, "") == ""
			from, base, reachable := s.Services.EffectiveServiceFrom(), ".", true
			switch from {
			case services.FromRepository:
			case services.FromGitOps:
				src.Token = env.Get(env.GitToken, "")
				if reachable = src.Dir != "" || src.Token != ""; reachable {
					g, done, err := gitops.Checkout(cmd.Context(), src)
					if err != nil {
						return fmt.Errorf("plan: the services file: %w", err)
					}
					defer done()
					src.Dir, base = g.Dir, g.Dir
					if l.GitOps, err = gitopsConfig(g.Dir); err != nil {
						return err
					}
					s = l.Merged()
				}
			default:
				return fmt.Errorf("services.from %q: %s or %s", from, services.FromRepository, services.FromGitOps)
			}
			r := request(s, byName)
			if !r.Monorepo && r.Service == "" {
				return errors.New("plan: a polyrepo (repository.monorepo: false) needs repository.service")
			}
			cmdutil.Fill(&r, c)
			if whole {
				r.Whole, r.Repository, r.Monorepo = true, "", true
				fmt.Fprintln(cmd.ErrOrStderr(), "ℹ️ Planning every service of the catalog: no repository named (--set repository.name=… for one)")
			}
			if forBuild && !reachable {
				// A pull request may read a public GitOps repository.
				reachable = src.Repo != ""
			}
			r, err = r.Reach(from, base, s.Services.Dir, reachable)
			if err != nil {
				return err
			}
			sg := s.Deliver.Signing
			if r.Signing, err = services.NewSigning(sg.Key, *sg.Keyless.Enabled, sg.Keyless.Identity, sg.Keyless.Issuer, *sg.SBOM); err != nil {
				return fmt.Errorf("plan: %w", err)
			}
			if r.ByName {
				fmt.Fprintf(cmd.ErrOrStderr(), "ℹ️ No services file to read: delivering %s by its name\n", r.Service)
			}
			p, err := services.PlanPush(r, branch)
			if err != nil {
				return err
			}
			p.Config = l.GitOps
			if forBuild {
				// A pull request: nothing is pushed yet for deliver_on to
				// match, and nothing delivers, so the clock doesn't apply.
				o.offline, p.BuildOnly = true, true
				if p.Policy != nil {
					pol := *p.Policy
					pol.Blackout, pol.DeliveryWindows = nil, nil
					p.Policy = &pol
				}
			} else if err := p.Admit(commitOf(cmd, c, merged)); err != nil {
				return err
			}
			if !o.offline && p.Deliver && !p.Writes() {
				// Nothing is written to GitOps, and a delivery checks its
				// own image: there is nothing to compare, so no credentials.
				o.offline = true
				fmt.Fprintln(cmd.ErrOrStderr(), "ℹ️ No service writes to GitOps: planned offline, every service delivers")
			}
			if !o.offline && p.Deliver {
				if err := planOnline(cmd, c, p, &l, src, &o); err != nil {
					return err
				}
				s = l.Merged()
			}
			// The platform's rules, on what changes: a denial stops the
			// whole run.
			findings := dl.CheckPolicy(p, ".", time.Now())
			if err := findings.Report(c); err != nil {
				return err
			}
			if findings.Denied() {
				return fmt.Errorf("plan: the policy denies this run (%d denied, see the Policy section); nothing delivers", policy.Count(findings, policy.Deny))
			}
			work := p.Work()
			list, _ := json.Marshal(p.JobMatrix())
			promoteFrom := services.Environment{}
			if p.PromoteFrom != nil {
				promoteFrom = *p.PromoteFrom
			}
			outs := append(matrixOutputs(p.Matrix),
				[2]string{"deliver", strconv.FormatBool(p.Deliver && len(work) > 0)},
				[2]string{"changes", strconv.Itoa(len(work))},
				[2]string{"environment", p.Name},
				[2]string{"trigger", p.Trigger},
				[2]string{"domain", p.Domain},
				[2]string{"matrix", string(list)},
				[2]string{"promote_from_environment", promoteFrom.Name},
				[2]string{"promote_from_domain", promoteFrom.Domain},
				[2]string{"policy_warnings", strconv.Itoa(policy.Count(findings, policy.Warn))},
			)
			outs = append(outs, signingOutputs(p.Signing)...)
			if err := c.Output(outs...); err != nil {
				return err
			}
			if err := c.Summary(planSummary(branch, p)); err != nil {
				return err
			}
			if p.Online {
				fmt.Fprint(cmd.ErrOrStderr(), planChanges(p))
			}
			if g := s.GitLab; g != nil && g.Pipeline != "" && !forBuild {
				out, err := pl.GitLab(*p, g.Include)
				if err != nil {
					return err
				}
				if err := os.WriteFile(g.Pipeline, []byte(out), 0o644); err != nil {
					return err
				}
			}
			if output == "" {
				output = s.Plan
			}
			if output == "" {
				return cmdutil.PrintJSON(cmd.OutOrStdout(), p)
			}
			return cmdutil.WriteJSON(output, p)
		},
	}
	fs := cmd.Flags()
	fs.BoolVar(&byName, "by-name", false, "skip the files: deliver repository.service by its name alone")
	fs.StringVar(&branch, "branch", "", "the branch pushed to (default: the CI's, else git's current branch)")
	mergedFlag(fs, &merged)
	fs.BoolVar(&forBuild, "build", false, "plan for waas build, as on a pull request: --branch is its target; every service there, offline, no time rules")
	fs.BoolVar(&o.offline, "offline", false, "plan from the services file alone: no GitOps repository, registry or credentials; every service delivers")
	fs.StringVar(&o.gitopsDir, "gitops-dir", "", "a checkout of the GitOps repository, instead of cloning gitops.repo")
	fs.StringVar(&o.tag, "tag", "", "this run's image tag (default: build-<run>-sha-<commit>, as waas deliver makes it)")
	fs.StringVar(&o.commit, "commit", "", "the commit delivered (default: the CI's)")
	fs.BoolVar(&o.insecure, "insecure", false, "allow plain HTTP, for a local registry")
	fs.StringVarP(&output, "output", "o", "", "write the plan to this file, for deliver --plan (default: waas.yaml's plan, else stdout)")
	return cmd
}

// request is what the settings s ask to deliver.
func request(s *config.Config, byName bool) services.Request {
	return services.Request{File: s.Services.File, Catalog: s.Services.Catalog, Local: s.Services.Local, Repository: s.Repository.Name,
		Service: s.Repository.Service, Monorepo: *s.Repository.Monorepo, ByName: byName}
}

// gitopsSource returns the GitOps repository source or checkout directory.
func gitopsSource(c ci.Context, s *config.Config, dir string, forBuild bool) gitops.Source {
	g := s.GitOps
	// With no GitOps repository named, a build reads the one it runs in.
	if forBuild && dir == "" && g.Repo == "" {
		dir = "."
	}
	host, user := ci.GitDefaults(c, g.Host, g.User)
	return gitops.Source{Dir: dir, Repo: g.Repo, Host: host, Ref: g.Ref, User: user}
}

// planOnline wires o's systems and decides p's services with them. The
// GitOps repository's waas.yaml joins l when the services file didn't
// read it.
func planOnline(cmd *cobra.Command, c ci.Context, p *services.Plan, l *config.Layers, src gitops.Source, o *onlineFlags) error {
	src.Token = env.Get(env.GitToken, "")
	g, done, err := gitops.Checkout(cmd.Context(), src)
	if err != nil {
		return fmt.Errorf("plan: %w (or --offline)", err)
	}
	defer done()
	if p.Config == nil {
		if p.Config, err = gitopsConfig(g.Dir); err != nil {
			return err
		}
		l.GitOps = p.Config
	}
	s := l.Merged()
	for _, e := range p.Work() {
		if s.Registry == "" && e.Registry() == "" {
			return fmt.Errorf("plan: %s has no registry: in waas.yaml, or --set registry=…, or $%s, or the services file's, or --offline", e.Name(), env.ArtifactRegistry)
		}
	}
	if o.commit == "" {
		o.commit = c.Commit()
	}
	if o.tag == "" {
		tag, err := dl.Tag(c.Run(), o.commit)
		if err != nil {
			return fmt.Errorf("plan: %w", err)
		}
		o.tag = tag
	}
	d := dl.Deps{GitOpsDir: g.Dir, Git: g, Registry: registry.Remote{Insecure: o.insecure}}
	if p.Compares() {
		if d.Compare, err = source.For(c, s.Deliver.Compare, "", env.Get(env.GitHubToken, ""), ""); err != nil {
			return err
		}
	}
	on := dl.Online{Registry: s.Registry, Tag: o.tag, Commit: o.commit, Deps: d, GitRef: s.GitOps.Ref}
	if p.Proposes() {
		if on.GitOpsRepository, on.Deps.Proposer, err = dl.ProposerFor(c, s.GitOps.Repo, src.Host, src.Token); err != nil {
			return fmt.Errorf("plan: pull_request: %w", err)
		}
	}
	return dl.PlanOnline(cmd.Context(), p, on)
}

// mergedFlag is --merged, defaulted from $WAAS_MERGED.
func mergedFlag(fs *pflag.FlagSet, merged *string) {
	fs.StringVar(merged, "merged", env.Get(env.Merged, ""),
		"true or false: whether the push is a merged pull or merge request's, instead of asking the CI (default: $WAAS_MERGED)")
}

// commitOf is the commit pushed, as the CI says: its message, and whether
// it merged a request (flag when given).
func commitOf(cmd *cobra.Command, c ci.Context, flag string) services.Commit {
	return services.Commit{Message: c.Event().Message, Merged: func() (bool, error) {
		if flag != "" {
			ok, err := strconv.ParseBool(flag)
			if err != nil {
				return false, fmt.Errorf("--merged %q: true or false", flag)
			}
			return ok, nil
		}
		return c.Merged(cmd.Context())
	}}
}

// gitopsConfig is the GitOps repository's waas.yaml, in its checkout dir;
// nil when it has none.
func gitopsConfig(dir string) (*config.Config, error) {
	c, err := config.FromGitOps(dir)
	if err != nil {
		return nil, fmt.Errorf("plan: %w", err)
	}
	return c, nil
}

// inWorkingDir says dir, a local GitOps checkout, is the working directory:
// the repository waas runs in is the GitOps repository.
func inWorkingDir(dir string) bool {
	if dir == "" {
		return false
	}
	a, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	wd, err := os.Getwd()
	if err != nil {
		return false
	}
	b, err := filepath.EvalSymlinks(wd)
	if err != nil {
		return false
	}
	a, _ = filepath.Abs(a)
	return a == b
}
