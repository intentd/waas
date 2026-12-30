package deliver

import (
	"fmt"
	"strings"

	"github.com/intentd/waas/internal/dashboard"
	"github.com/intentd/waas/internal/policy"
)

// Row is a delivery, as its summary shows it.
type Row struct {
	Service, Environment string
	// Image is the image as the target writes it.
	Image  string
	Commit string
	// Result is how it went: built and signed, unchanged, ….
	Result string
	// File is the values file; "" when nothing was written.
	File string
	// Links are the dashboards' links to it, each a line under the table.
	Links []dashboard.Link
}

// Summary is r as a small table, then each of its dashboards' links.
func Summary(r Row) string {
	commit := r.Commit
	if len(commit) > 7 {
		commit = commit[:7]
	}
	var b strings.Builder
	b.WriteString("## Deliver\n\n| | |\n|---|---|\n")
	rows := [][2]string{
		{"Service", "`" + r.Service + "`"},
		{"Environment", r.Environment},
		{"Image", "`" + r.Image + "`"},
		{"Commit", "`" + commit + "`"},
		{"Result", r.Result},
	}
	if r.File != "" {
		rows = append(rows, [2]string{"GitOps", "`" + r.File + "`"})
	}
	for _, row := range rows {
		fmt.Fprintf(&b, "| %s | %s |\n", row[0], row[1])
	}
	b.WriteString(Links(r.Links))
	return b.String()
}

// maxBody is the most a pull request's body holds: GitHub takes 65536
// characters, and a body near it is cut, with the run linked.
const maxBody = 60000

// PullRequestBody is a proposed delivery's pull request: description, else
// what happened (DefaultDescription), then the delivery's summary and its
// policy's findings, the image scan's among them; cut to maxBody, pointing
// at runURL for the rest.
func PullRequestBody(description string, r Row, findings []policy.Finding, runURL string) string {
	if description == "" {
		description = DefaultDescription(r)
	}
	var b strings.Builder
	b.WriteString(description)
	b.WriteString("\n\n")
	b.WriteString(Summary(r))
	if s := policy.Summary(findings); s != "" {
		b.WriteString("\n")
		b.WriteString(s)
	}
	body := b.String()
	if len(body) <= maxBody {
		return body
	}
	more := "\n\n…cut: the run's summary has the rest."
	if runURL != "" {
		more = "\n\n…cut: [the run's summary](" + runURL + ") has the rest."
	}
	return body[:strings.LastIndex(body[:maxBody], "\n")] + more
}

// DefaultDescription is a pull request's description when none is set: how
// the image came, built, promoted or imported, and the image: "Built and
// signed `reg/api-production:build-9-sha-0bf6e22`."
func DefaultDescription(r Row) string {
	how := r.Result
	if how == "" {
		return "`" + r.Image + "`"
	}
	return strings.ToUpper(how[:1]) + how[1:] + " `" + r.Image + "`."
}

// Links are links as summary lines, **<label>:** [<text>](<url>), after a
// blank line; "" for none.
func Links(links []dashboard.Link) string {
	if len(links) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n")
	for _, l := range links {
		fmt.Fprintf(&b, "**%s:** [%s](%s)  \n", l.Label, l.Text, l.URL)
	}
	return b.String()
}
