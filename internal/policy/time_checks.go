package policy

import "time"

// CheckTime is the findings of the rules whose answer changes with the
// clock: blackout and delivery_window.
func (p *Policy) CheckTime(s Subject, now time.Time) Findings {
	var out Findings

	if r := p.Blackout; r != nil {
		out = append(out, p.rule(Blackout, r.Rule, s, now, func() []string {
			return r.check(now)
		})...)
	}
	if r := p.DeliveryWindow; r != nil {
		out = append(out, p.rule(DeliveryWindow, r.Rule, s, now, func() []string {
			return r.check(now)
		})...)
	}

	return out
}
