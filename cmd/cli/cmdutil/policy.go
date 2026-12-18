package cmdutil

import (
	"github.com/intentd/waas/internal/ci"
	"github.com/intentd/waas/internal/policy"
)

// ReportPolicy shows the policy's findings on c's run: each as an
// annotation, warnings as warnings and denials as errors, and all of them in
// a "Policy" section of the summary. None, nothing.
func ReportPolicy(c ci.Context, fs []policy.Finding) error {
	if len(fs) == 0 {
		return nil
	}
	for _, f := range fs {
		level := ci.Warning
		if f.OnViolation == policy.Deny {
			level = ci.Error
		}
		if err := c.Annotate(level, "Policy: "+f.Rule, f.Message); err != nil {
			return err
		}
	}
	return c.Summary(policy.Summary(fs))
}
