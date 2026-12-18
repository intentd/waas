package policy

import (
	"fmt"
	"strings"
)

// listed are the vulnerabilities a summary's table lists; the rest are
// counted.
const listed = 50

// Summary is fs as a "Policy" section of a run's summary, in Markdown: a
// line each, a warning ⚠️ and a denial ❌, and an image scan's
// vulnerabilities in a table under it. None, "".
func Summary(fs []Finding) string {
	if len(fs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("### Policy\n\n")
	for _, f := range fs {
		mark := "⚠️"
		if f.OnViolation == Deny {
			mark = "❌"
		}
		fmt.Fprintf(&b, "%s `%s` %s\n\n", mark, f.Rule, f.Message)
		if len(f.Vulnerabilities) == 0 {
			continue
		}
		b.WriteString("| Severity | Vulnerability | Package | Installed | Fixed in |\n|---|---|---|---|---|\n")
		for _, v := range f.Vulnerabilities[:min(len(f.Vulnerabilities), listed)] {
			id := cell(v.ID)
			if v.URL != "" {
				id = "[" + id + "](" + v.URL + ")"
			}
			fixed := cell(v.Fixed)
			if fixed == "" {
				fixed = "no fix yet"
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", cell(v.Severity), id, cell(v.Package), cell(v.Installed), fixed)
		}
		if more := len(f.Vulnerabilities) - listed; more > 0 {
			fmt.Fprintf(&b, "\nand %d more.\n", more)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// cell is s for a table's cell: its pipes escaped, on one line.
func cell(s string) string {
	return strings.NewReplacer("|", `\|`, "\n", " ").Replace(s)
}
