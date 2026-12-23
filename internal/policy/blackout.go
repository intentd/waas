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

	if err := validateDates("blackout.dates", r.Dates); err != nil {
		return err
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

	return expiredDates("blackout.dates", r.Dates, time.Now().In(loc).Format(DateLayout))
}

// PrintWarnings prints warnings for expired blackout dates.
func (r *BlackoutRule) PrintWarnings() {
	printWarnings(r.Warnings())
}

// printWarnings prints warnings, under one heading.
func printWarnings(warnings []string) {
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

	if date, ok := inDates(day, r.Dates); ok {
		message := r.Message
		if message == "" {
			message = fmt.Sprintf("delivery is prohibited between %s and %s", date.From, date.Until)
		}
		return []string{message}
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

// validateDates checks that each of dates, named at in an error, has a valid
// from and, when set, an until that isn't before it.
func validateDates(at string, dates []DateRange) error {
	for i, date := range dates {
		from, err := ParseDate(date.From)
		if err != nil {
			return fmt.Errorf("%s[%d].from: %w", at, i, err)
		}

		if date.Until == "" {
			continue
		}

		until, err := ParseDate(date.Until)
		if err != nil {
			return fmt.Errorf("%s[%d].until: %w", at, i, err)
		}

		if until.Before(from) {
			return fmt.Errorf("%s[%d].until must not be before from", at, i)
		}
	}

	return nil
}

// inDates is the range of dates that day (YYYY-MM-DD) is in, from and until
// inclusive; an until left out is the day of from.
func inDates(day string, dates []DateRange) (DateRange, bool) {
	for _, date := range dates {
		if date.Until == "" {
			date.Until = date.From
		}
		if day >= date.From && day <= date.Until {
			return date, true
		}
	}

	return DateRange{}, false
}

// expiredDates reports each of dates, named at, that ended before today.
func expiredDates(at string, dates []DateRange, today string) []string {
	var warnings []string

	for i, date := range dates {
		until := date.Until
		if until == "" {
			until = date.From
		}

		if _, err := ParseDate(until); err != nil {
			continue
		}

		if until < today {
			warnings = append(warnings, fmt.Sprintf("%s[%d] (%s to %s) has expired", at, i, date.From, until))
		}
	}

	return warnings
}
