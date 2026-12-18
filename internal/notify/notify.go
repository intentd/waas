// Package notify tells people how a run went: a Message, sent by a Notifier
// (a Slack incoming webhook). A run that delivers several services reports
// once for all of them: each service's delivery writes its Result, and Overall
// works out the run's status from them.
package notify

import (
	"context"
	"fmt"
	"strings"
)

// Statuses a run or a job ends in.
const (
	Success   = "success"
	Failure   = "failure"
	Cancelled = "cancelled"
	Skipped   = "skipped"
)

// Message is one notice.
type Message struct {
	// Title is what ran, such as Delivery.
	Title string
	// Status is success, failure, cancelled or skipped.
	Status      string
	Service     string
	Environment string
	// Services is each service's line, for a run that delivered several.
	Services []Line
	// Actor is who started the run.
	Actor string
	// Commit is the commit, linked to CommitURL; RunURL is the run's page.
	// A URL "" is no link.
	Commit, CommitURL, RunURL string
	// Mention is who is called: @channel, @here, a user id, or "" for no one.
	Mention string
	// PolicyWarnings are how many of the policy's findings warn, for the
	// people reading to see them while a rule only warns.
	PolicyWarnings int
}

// Headline is the status with its mark: ✅ Delivery succeeded.
func (m Message) Headline() string {
	switch m.Status {
	case Success:
		return "✅ " + m.Title + " succeeded"
	case Failure:
		return "❌ " + m.Title + " failed"
	case Cancelled:
		return "🚫 " + m.Title + " cancelled"
	}
	return "⚠️ " + m.Title + " skipped"
}

// Text is the notice's body, each service's links written by link (its
// URL and its text, in the channel's markup).
func (m Message) Text(link func(url, text string) string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s Notification\n\n", m.Title)
	if m.Service != "" {
		fmt.Fprintf(&b, "Service: %s\n", m.Service)
	}
	if m.Environment != "" {
		fmt.Fprintf(&b, "Environment: %s\n", m.Environment)
	}
	fmt.Fprintf(&b, "Status: %s\n", m.Headline())
	for _, s := range m.Services {
		line := s.Text
		for _, l := range s.Links {
			line += " · " + link(l.URL, l.Label)
		}
		fmt.Fprintf(&b, "• %s\n", line)
	}
	if n := m.PolicyWarnings; n > 0 {
		what := "policy warnings"
		if n == 1 {
			what = "policy warning"
		}
		fmt.Fprintf(&b, "⚠️ %d %s: see the run's Policy section\n", n, what)
	}
	if m.Actor != "" {
		fmt.Fprintf(&b, "\nTriggered by: @%s\n", m.Actor)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// Notifier sends a Message.
type Notifier interface {
	Notify(ctx context.Context, m Message) error
}

var (
	_ Notifier = Slack{}
	_ Notifier = None{}
)

// None sends nothing: no channel is set.
type None struct{}

func (None) Notify(context.Context, Message) error { return nil }

// Titles are the titles of the kinds of run waas's workflows notify about;
// any other kind is Workflow.
var Titles = map[string]string{
	"workload":             "Delivery",
	"image-security-scan":  "Image Security Scan",
	"static-code-analysis": "Static Code Analysis",
	"quality-gate":         "Quality Gate Report",
}

// Title is kind's title.
func Title(kind string) string {
	if t, ok := Titles[kind]; ok {
		return t
	}
	return "Workflow"
}

// Normal is status as a Message's: success, failure and cancelled as they
// are, anything else skipped.
func Normal(status string) string {
	switch status {
	case Success, Failure, Cancelled:
		return status
	}
	return Skipped
}
