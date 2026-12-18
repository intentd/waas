// Package notify is waas notify: telling people how a run went.
package notify

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/intentd/waas/cmd/cli/cmdutil"
	"github.com/intentd/waas/internal/ci"
	"github.com/intentd/waas/internal/env"
	"github.com/intentd/waas/internal/notify"
)

// Command is waas notify. getCI is the CI the run is in.
func Command(getCI func() ci.Context) *cobra.Command {
	var m notify.Message
	var kind, status, results string
	var expect []string
	cmd := &cobra.Command{
		Use:   "notify",
		Short: "tell a Slack channel how a run went",
		Long: `Posts how a run went to the Slack incoming webhook $SLACK_WEBHOOK_URL. With
--results, the notice is the run's: a line for each delivery, sent only when
something changed or failed, unless waas.yaml's notify.always says always.`,
		Example: `  waas notify --kind image-security-scan --status failure
  waas notify --kind workload --results results/ --status "$DELIVER_RESULT" --set notify.mention=@channel`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			l, err := cmdutil.Layers(cmd)
			if err != nil {
				return err
			}
			s := l.Merged()
			m.Mention = s.Notify.Mention
			c := getCI()
			out := cmd.OutOrStdout()
			if m.Title == "" {
				m.Title = notify.Title(kind)
			}
			m.Status = notify.Normal(status)
			if results != "" {
				rs, err := notify.Read(results)
				if err != nil {
					return err
				}
				run := notify.Overall(notify.Expect(rs, expect), status)
				m.Status, m.Services, m.PolicyWarnings = run.Status, run.Lines, run.PolicyWarnings
				if m.Environment == "" {
					m.Environment = run.Environment
				}
				if !run.Notify && !*s.Notify.Always {
					fmt.Fprintln(out, "ℹ️ Nothing changed and nothing failed: no notice")
					return c.Output([2]string{"notification_sent", "false"})
				}
			}
			if m.Service == "" {
				m.Service = c.Repository()
			}
			e := c.Event()
			m.Actor, m.RunURL, m.Commit, m.CommitURL = e.Actor, e.URL, c.Commit(), e.CommitURL
			var n notify.Notifier = notify.None{}
			if webhook := env.Get(env.SlackWebhook, ""); webhook != "" {
				n = notify.Slack{Webhook: webhook}
			}
			if _, off := n.(notify.None); off {
				fmt.Fprintln(out, "ℹ️ No webhook set: no notice sent")
				return c.Output([2]string{"notification_sent", "false"})
			}
			if err := n.Notify(cmd.Context(), m); err != nil {
				return err
			}
			fmt.Fprintln(out, "📣 Sent:", m.Headline())
			return c.Output([2]string{"notification_sent", "true"})
		},
	}
	f := cmd.Flags()
	f.StringVar(&kind, "kind", "", "what ran, for the title: workload, image-security-scan, static-code-analysis or quality-gate (others: Workflow)")
	f.StringVar(&m.Title, "title", "", "the title, over --kind's")
	f.StringVar(&status, "status", "", "how it ended: success, failure or cancelled; with --results, the delivery job's result")
	f.StringVar(&m.Service, "service", "", "the service (default: the repository's name)")
	f.StringVar(&m.Environment, "environment", "", "the environment (default with --results: the deliveries', when they share one)")
	f.StringVar(&results, "results", "", "a directory of delivery results: notify for the whole run")
	f.StringSliceVar(&expect, "expect", nil, "with --results: the services that deliver; one without a result failed (for a CI that can't say a job failed)")
	return cmd
}
