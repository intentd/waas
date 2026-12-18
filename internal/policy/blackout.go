package policy

import (
	"fmt"
	"time"
)

// Validate checks that blackout dates are valid and their end dates do not
// precede their start dates.
func (r *BlackoutRule) Validate() error {
	if r == nil {
		return nil
	}

	if len(r.Dates) == 0 {
		return fmt.Errorf("blackout.dates must not be empty")
	}

	for i, date := range r.Dates {
		from, err := ParseDate(date.From)
		if err != nil {
			return fmt.Errorf("blackout.dates[%d].from: %w", i, err)
		}

		if date.Until == "" {
			continue
		}

		until, err := ParseDate(date.Until)
		if err != nil {
			return fmt.Errorf("blackout.dates[%d].until: %w", i, err)
		}

		if until.Before(from) {
			return fmt.Errorf("blackout.dates[%d].until must not be before from", i)
		}
	}

	if r.Timezone != "" {
		if _, err := time.LoadLocation(r.Timezone); err != nil {
			return fmt.Errorf("blackout.timezone: invalid time zone %q", r.Timezone)
		}
	}

	return nil
}

// Warnings reports blackout dates that have already expired.
func (r *BlackoutRule) Warnings() []string {
	if r == nil {
		return nil
	}

	loc, err := r.location()
	if err != nil {
		return nil
	}

	today := time.Now().In(loc).Format(DateLayout)
	var warnings []string

	for i, date := range r.Dates {
		until := date.Until
		if until == "" {
			until = date.From
		}

		if _, err := ParseDate(until); err != nil {
			continue
		}

		if until < today {
			warnings = append(warnings, fmt.Sprintf(
				"blackout.dates[%d] (%s to %s) has expired",
				i, date.From, until,
			))
		}
	}

	return warnings
}

// PrintWarnings prints warnings for expired blackout dates.
func (r *BlackoutRule) PrintWarnings() {
	warnings := r.Warnings()
	if len(warnings) == 0 {
		return
	}

	label := "Warnings"
	if len(warnings) == 1 {
		label = "Warning"
	}

	fmt.Printf("⚠️  %s:\n", label)
	for _, warning := range warnings {
		fmt.Printf("  - %s\n", warning)
	}
}

func (r *BlackoutRule) check(now time.Time) []string {
	loc, err := r.location()
	if err != nil {
		return []string{err.Error()}
	}

	day := now.In(loc).Format(DateLayout)

	for _, date := range r.Dates {
		from := date.From
		until := date.Until
		if until == "" {
			until = from
		}

		if day >= from && day <= until {
			message := r.Message
			if message == "" {
				message = fmt.Sprintf("delivery is prohibited between %s and %s", from, until)
			}
			return []string{message}
		}
	}

	return nil
}

func (r *BlackoutRule) location() (*time.Location, error) {
	if r.Timezone == "" {
		return time.UTC, nil
	}

	loc, err := time.LoadLocation(r.Timezone)
	if err != nil {
		return nil, fmt.Errorf("blackout.timezone %q: %w", r.Timezone, err)
	}

	return loc, nil
}
