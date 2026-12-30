package deliver

import (
	"errors"
	"os"

	"github.com/spf13/cobra"

	"github.com/intentd/waas/cmd/cli/cmdutil"
	"github.com/intentd/waas/internal/build"
	"github.com/intentd/waas/internal/ci"
	dl "github.com/intentd/waas/internal/deliver"
	"github.com/intentd/waas/internal/env"
	"github.com/intentd/waas/internal/registry"
	"github.com/intentd/waas/internal/scan"
	"github.com/intentd/waas/internal/tests"
)

// BuildCommand is waas build: deliver's checks, publishing nothing.
func BuildCommand(getCI func() ci.Context) *cobra.Command {
	var plan, service string
	cmd := &cobra.Command{
		Use:   "build",
		Short: "test, build and scan one service of a plan, publishing nothing",
		Long: `Runs one service's pre_build tests, build, post_build tests and image scan,
as waas deliver would, and stops: nothing is pushed, signed or written.`,
		Example: `  waas plan --build --branch main -o plan.json
  waas build --plan plan.json --service api`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c := getCI()
			l, err := cmdutil.Layers(cmd)
			if err != nil {
				return err
			}
			s := l.Merged()
			if plan == "" {
				plan = s.Plan
			}
			if plan == "" || service == "" {
				return errors.New("build: --plan and --service")
			}
			p, entry, err := readPlan(plan, service)
			if err != nil {
				return err
			}
			l.GitOps = p.Config
			s = l.Merged()
			// The name only tags the local image: no registry is needed.
			if s.Registry == "" {
				s.Registry = "localhost/waas"
			}
			// Nothing is delivered, so there is nothing to wait for.
			delete(entry, "needs")
			r, err := request(c, p, entry, service, s)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			testHost, testUser := ci.GitDefaults(c, "", "")
			tr := &runner{root: ".", service: r.Service, toolchain: r.Project.Toolchain(), c: c, out: out,
				git: tests.Git{Host: testHost, User: testUser, Getenv: os.Getenv}}
			defer tr.close()
			res, err := dl.Build(cmd.Context(), r, dl.Deps{Registry: registry.Remote{}, Builder: build.Docker{},
				Out: out, Tests: tr, Scanner: scan.Trivy{CacheDir: env.Get(env.TrivyCache, "")}})
			if perr := res.Findings.Report(c); perr != nil {
				err = errors.Join(err, perr)
			}
			if err != nil {
				return failure(c, "Build of "+r.Service, err, nil)
			}
			return nil
		},
	}
	fs := cmd.Flags()
	fs.StringVarP(&plan, "plan", "p", "", "the plan file, as waas plan writes it (default: waas.yaml's plan)")
	fs.StringVarP(&service, "service", "s", "", "the service's name in the plan")
	return cmd
}
