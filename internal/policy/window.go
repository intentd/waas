package policy

import (
	"fmt"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// Validate checks that the delivery window's schedule, duration and time
// zone are valid.
func (r *DeliveryWindowRule) Validate() error {
	if r == nil {
		return nil
	}

	if strings.TrimSpace(r.Schedule) == "" {
		return fmt.Errorf("delivery_window.schedule is required")
	}

	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	if _, err := parser.Parse(r.Schedule); err != nil {
		return fmt.Errorf("delivery_window.schedule %q: %w", r.Schedule, err)
	}

	if strings.TrimSpace(r.Duration) == "" {
		return fmt.Errorf("delivery_window.duration is required")
	}

	duration, err := time.ParseDuration(r.Duration)
	if err != nil {
		return fmt.Errorf("delivery_window.duration %q: %w", r.Duration, err)
	}
	if duration <= 0 {
		return fmt.Errorf("delivery_window.duration must be greater than zero")
	}

	if _, err := r.location(); err != nil {
		return err
	}

	return nil
}

// check says whether now is inside a scheduled delivery window.
func (r *DeliveryWindowRule) check(now time.Time) []string {
	loc, err := r.location()
	if err != nil {
		return []string{err.Error()}
	}

	duration, err := time.ParseDuration(r.Duration)
	if err != nil || duration <= 0 {
		return []string{fmt.Sprintf("invalid delivery window duration %q", r.Duration)}
	}

	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	schedule, err := parser.Parse(r.Schedule)
	if err != nil {
		return []string{fmt.Sprintf("invalid delivery window schedule %q: %v", r.Schedule, err)}
	}

	localNow := now.In(loc)
	start := schedule.Next(localNow.Add(-duration - time.Nanosecond))
	for next := schedule.Next(start); !next.After(localNow); next = schedule.Next(next) {
		start = next
	}

	if !start.After(localNow) && localNow.Before(start.Add(duration)) {
		return nil
	}

	message := r.Message
	if message == "" {
		message = fmt.Sprintf(
			"delivery is outside its allowed window (%s, %s, %s)",
			r.Schedule, r.Duration, r.Timezone,
		)
	}
	return []string{message}
}

// location returns the delivery window's time zone, defaulting to UTC.
func (r *DeliveryWindowRule) location() (*time.Location, error) {
	if r.Timezone == "" {
		return time.UTC, nil
	}
	loc, err := time.LoadLocation(r.Timezone)
	if err != nil {
		return nil, fmt.Errorf("delivery_window.timezone %q: %w", r.Timezone, err)
	}
	return loc, nil
}
