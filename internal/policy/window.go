package policy

import (
	"fmt"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// Validate checks that every delivery window has a valid schedule, duration
// and time zone.
func (r *DeliveryWindowRule) Validate() error {
	if r == nil {
		return nil
	}

	if len(r.Windows) == 0 {
		return fmt.Errorf("windows.windows must contain at least one delivery window")
	}

	return r.Windows.Validate()
}

// Validate checks that every delivery window is valid.
func (ws DeliveryWindows) Validate() error {
	for i, w := range ws {
		if err := w.Validate(); err != nil {
			return fmt.Errorf("windows[%d]: %w", i, err)
		}
	}

	return nil
}

// Validate checks that a delivery window's schedule, duration and time zone
// are valid.
func (w DeliveryWindow) Validate() error {
	if strings.TrimSpace(w.Schedule) == "" {
		return fmt.Errorf("schedule is required")
	}

	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	if _, err := parser.Parse(w.Schedule); err != nil {
		return fmt.Errorf("schedule %q: %w", w.Schedule, err)
	}

	if strings.TrimSpace(w.Duration) == "" {
		return fmt.Errorf("duration is required")
	}

	duration, err := time.ParseDuration(w.Duration)
	if err != nil {
		return fmt.Errorf("duration %q: %w", w.Duration, err)
	}
	if duration <= 0 {
		return fmt.Errorf("duration must be greater than zero")
	}

	if _, err := w.location(); err != nil {
		return err
	}

	return validateDates("dates", w.Dates)
}

// PrintWarnings prints warnings for expired window dates.
func (r *DeliveryWindowRule) PrintWarnings() {
	printWarnings(r.Warnings())
}

// Warnings reports window dates that have already expired.
func (r *DeliveryWindowRule) Warnings() []string {
	if r == nil {
		return nil
	}

	var warnings []string
	for i, w := range r.Windows {
		loc, err := w.location()
		if err != nil {
			continue
		}
		at := fmt.Sprintf("delivery_windows.windows[%d].dates", i)
		warnings = append(warnings, expiredDates(at, w.Dates, time.Now().In(loc).Format(DateLayout))...)
	}

	return warnings
}

// Check returns whether at least one delivery window is currently open.
// Overlapping windows are permitted.
func (ws DeliveryWindows) Check(now time.Time) []string {
	var messages []string

	for _, w := range ws {
		if violations := w.check(now); len(violations) == 0 {
			return nil
		} else {
			messages = append(messages, violations...)
		}
	}

	return messages
}

// check says whether now is inside this scheduled delivery window.
func (w DeliveryWindow) check(now time.Time) []string {
	loc, err := w.location()
	if err != nil {
		return []string{err.Error()}
	}

	duration, err := time.ParseDuration(w.Duration)
	if err != nil || duration <= 0 {
		return []string{fmt.Sprintf("invalid delivery window duration %q", w.Duration)}
	}

	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	schedule, err := parser.Parse(w.Schedule)
	if err != nil {
		return []string{fmt.Sprintf("invalid delivery window schedule %q: %v", w.Schedule, err)}
	}

	// Open when it opened within its duration, on a day it applies on.
	localNow := now.In(loc)
	for start := schedule.Next(localNow.Add(-duration - time.Nanosecond)); !start.After(localNow); start = schedule.Next(start) {
		if _, ok := w.onDate(start); localNow.Before(start.Add(duration)) && ok {
			return nil
		}
	}

	message := w.Message
	if message == "" {
		message = fmt.Sprintf(
			"delivery is outside its allowed window (%s, %s, %s)",
			w.Schedule, w.Duration, w.Timezone,
		)
	}

	return []string{message}
}

// location returns the delivery window's time zone, defaulting to UTC.
func (w DeliveryWindow) location() (*time.Location, error) {
	if w.Timezone == "" {
		return time.UTC, nil
	}

	loc, err := time.LoadLocation(w.Timezone)
	if err != nil {
		return nil, fmt.Errorf("timezone %q: %w", w.Timezone, err)
	}

	return loc, nil
}

// onDate says the window may open at start: no dates are set, or its day is
// in them.
func (w DeliveryWindow) onDate(start time.Time) (DateRange, bool) {
	if len(w.Dates) == 0 {
		return DateRange{}, true
	}

	return inDates(start.Format(DateLayout), w.Dates)
}
