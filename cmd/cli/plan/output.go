package plan

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/intentd/waas/cmd/cli/cmdutil"
	"github.com/intentd/waas/internal/services"
)

// signingOutputs say how images are signed: signing_key for a key;
// signing_keyless "true", with signing_identity and signing_issuer, for
// keyless; all empty, not at all.
func signingOutputs(s *services.Signing) [][2]string {
	var key, keyless, identity, issuer string
	switch {
	case s == nil:
	case s.Key != "":
		key = s.Key
	case s.Keyless != nil:
		keyless, identity, issuer = "true", s.Keyless.Identity, s.Keyless.Issuer
	}
	return [][2]string{{"signing_key", key}, {"signing_keyless", keyless}, {"signing_identity", identity}, {"signing_issuer", issuer}}
}

// matrixOutputs are matrix's step outputs: whether it is a monorepo, its
// service, and its services, all and per environment.
func matrixOutputs(m *services.Matrix) [][2]string {
	all, _ := json.Marshal(m.All)
	outs := [][2]string{
		{"monorepo", strconv.FormatBool(m.Monorepo)},
		{"service", m.Service},
		{"all-services", string(all)},
	}
	for _, env := range sortedKeys(m.Environments) {
		list, _ := json.Marshal(m.Environments[env])
		outs = append(outs, [2]string{env + "-services", string(list)})
	}
	return outs
}

// planSummary is the plan as a small table: where the branch delivers, what,
// and how the images are signed.
func planSummary(branch string, p *services.Plan) string {
	if !p.Deliver {
		why := "no environment takes this branch"
		if p.Trigger != "" {
			why = p.Trigger
		}
		return fmt.Sprintf("## Plan\n\n`%s` delivers nowhere: %s.\n", branch, why)
	}
	names := make([]string, 0, len(p.Services))
	for _, e := range p.Services {
		names = append(names, "`"+e.Name()+"`")
	}
	promote := "none"
	if p.PromoteFrom != nil {
		promote = p.PromoteFrom.Name
	}
	signing := "not signed"
	switch {
	case p.Signing == nil:
	case p.Signing.Key != "":
		signing = "signed with a key"
	default:
		signing = "signed keyless"
	}
	rows := [][2]string{
		{"Branch", "`" + branch + "`"},
		{"Environment", p.Name},
		{"Delivers on", p.Trigger},
		{"Domain", "`" + p.Domain + "`"},
		{cmdutil.Count(len(p.Services), "service"), strings.Join(names, ", ")},
		{"Promotes from", promote},
		{"Images", signing},
		{"Services file", "`" + cmdutil.SourceOf(p.Matrix) + "`"},
	}
	var b strings.Builder
	b.WriteString("## Plan\n\n| | |\n|---|---|\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "| %s | %s |\n", r[0], r[1])
	}
	if p.Online {
		b.WriteString(changesSummary(p))
	}
	b.WriteString(gitopsSummary(p.Services))
	return b.String()
}

// marks are how a plan shows each action, as terraform plan marks its
// resources.
var marks = map[string]string{services.Build: "+", services.Import: "+", services.Promote: "~", services.Unchanged: "="}

// totalsLine is "1 to build, 0 to promote, 2 unchanged".
func totalsLine(p *services.Plan) string {
	var parts []string
	for _, t := range p.Totals() {
		if t.Action == services.Unchanged {
			parts = append(parts, fmt.Sprintf("%d unchanged", t.N))
		} else {
			parts = append(parts, fmt.Sprintf("%d to %s", t.N, t.Action))
		}
	}
	return strings.Join(parts, ", ")
}

// change is one service's line: what it holds now, what it will hold, and
// how. An unchanged one holds what it holds, unless a pull request proposes
// its next image already: then that, and the pull request.
func change(e services.Entry) (action, now, then, waiting string) {
	c := e.Change()
	action, now, then, waiting = c.Action, c.Current, c.Next, c.PullRequest
	if now == "" {
		now = "nothing"
	}
	if action == services.Unchanged && waiting == "" {
		then = ""
	}
	return action, now, then, waiting
}

// planChanges is an online plan for the log: a line per service, marked +
// (build), ~ (promote) or = (unchanged), then the totals.
func planChanges(p *services.Plan) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\nPlan for %s:\n", p.Name)
	for _, e := range p.Services {
		action, now, then, waiting := change(e)
		how := action
		if from, _ := e.PromotesFrom(); action == services.Promote && from != nil {
			how += " from " + from.Environment
		}
		if waiting != "" {
			how += ", proposed: " + waiting
		}
		if then == "" {
			fmt.Fprintf(&b, "  %s %s: %s (%s)\n", marks[action], e.Name(), now, how)
		} else {
			fmt.Fprintf(&b, "  %s %s: %s → %s (%s)\n", marks[action], e.Name(), now, then, how)
		}
	}
	if len(p.Work()) == 0 {
		fmt.Fprintf(&b, "\nNo changes: %s.\n", p.Unchanged())
		return b.String()
	}
	fmt.Fprintf(&b, "\nPlan: %s.\n", totalsLine(p))
	return b.String()
}

// changesSummary is an online plan's changes as a table, for the run's
// summary.
func changesSummary(p *services.Plan) string {
	if len(p.Services) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n### Changes\n\n| Status | Service | Now | Then |\n|---|---|---|---|\n")
	for _, e := range p.Services {
		action, now, then, waiting := change(e)
		if then == "" {
			then = now // unchanged: it runs what it runs now
		}
		if waiting != "" {
			action = "[proposed](" + waiting + ")"
		}
		cell := func(s string) string {
			if s == "" {
				return ""
			}
			return "`" + s + "`"
		}
		fmt.Fprintf(&b, "| %s | `%s` | %s | %s |\n", action, e.Name(), cell(now), cell(then))
	}
	if len(p.Work()) == 0 {
		fmt.Fprintf(&b, "\n**No changes:** %s.\n", p.Unchanged())
	} else {
		fmt.Fprintf(&b, "\n**Plan:** %s.\n", totalsLine(p))
	}
	return b.String()
}

// gitopsSummary is where each service's image is written: the values file
// (or the directory it is found in), the service's key, the fields, and
// its delivery dependencies; nothing for one that sets write: false.
// "" when no service delivers.
func gitopsSummary(entries services.Entries) string {
	if len(entries) == 0 {
		return ""
	}

	var b strings.Builder
	b.WriteString("\n### GitOps\n\n| Service | Values | Key | Writes | Needs |\n|---|---|---|---|---|\n")

	for _, e := range entries {
		needs, _ := e.Needs()

		dependencies := "—"
		if needs != nil && len(needs.Dependencies) > 0 {
			names := make([]string, 0, len(needs.Dependencies))
			for name, dependency := range needs.Dependencies {
				if dependency.Repository != "" && dependency.Repository != e.Repository() {
					name = dependency.Repository + "/" + name
				}
				names = append(names, name)
			}
			slices.Sort(names)
			dependencies = strings.Join(names, ", ")
		}

		if !e.Writes() {
			fmt.Fprintf(&b, "| `%s` | | | nothing: write: false | %s |\n", e.Name(), dependencies)
			continue
		}

		t, err := e.GitOps()
		if err != nil {
			continue
		}

		how := writes(t)
		if pr, _ := e.PullRequest(); pr != nil {
			how += ", in a pull request"
		}

		fmt.Fprintf(&b, "| `%s` | `%s` | `%s` | %s | %s |\n",
			e.Name(), t.Path, dotted(t.Key), how, dependencies)
	}
	return b.String()
}

// writes says which image fields t writes: "tag", "repository and tag" or
// "full image", with the digest listed last when it writes that too.
func writes(t services.Target) string {
	var parts []string
	switch {
	case t.Ref != "":
		parts = append(parts, "full image")
	case t.Repository != "":
		parts = append(parts, "repository", "tag")
	case t.Tag != "":
		parts = append(parts, "tag")
	}
	if t.Digest != "" {
		parts = append(parts, "digest")
	}
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

// dotted is a yq path as the services file writes it:
// ."services"."api-staging" is services.api-staging.
func dotted(yq string) string {
	return strings.ReplaceAll(strings.Trim(strings.TrimPrefix(yq, "."), `"`), `"."`, ".")
}

func sortedKeys(m map[string]services.Entries) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
