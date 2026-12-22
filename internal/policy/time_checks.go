package policy

import "time"

// CheckTime is the findings of the rules whose answer changes with the
// clock: blackout and delivery windows.
func (p *Policy) CheckTime(s Subject, now time.Time) Findings {
	var out Findings

	if r := p.Blackout; r != nil {
		out = append(out, p.rule(Blackout, r.Rule, s, now, func() []string {
			return r.check(now)
		})...)
	}

	if r := p.DeliveryWindows; r != nil {
		out = append(out, p.rule(Windows, r.Rule, s, now, func() []string {
			return r.Windows.Check(now)
		})...)
	}

	return out
}
