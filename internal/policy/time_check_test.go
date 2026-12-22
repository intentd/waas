package policy

import (
	"testing"
	"time"
)

func TestDeliveryWindows_Check(t *testing.T) {
	windows := DeliveryWindows{
		{
			Schedule: "0 9 * * *",
			Duration: "2h",
			Timezone: "UTC",
			Message:  "Morning window.",
		},
		{
			Schedule: "0 17 * * *",
			Duration: "2h",
			Timezone: "UTC",
			Message:  "Evening window.",
		},
	}

	tests := []struct {
		name string
		now  time.Time
		want bool // true means delivery is allowed
	}{
		{
			name: "first window open, second closed",
			now:  time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC),
			want: true,
		},
		{
			name: "first window closed, second open",
			now:  time.Date(2026, 1, 5, 18, 0, 0, 0, time.UTC),
			want: true,
		},
		{
			name: "both windows closed",
			now:  time.Date(2026, 1, 5, 13, 0, 0, 0, time.UTC),
			want: false,
		},
		{
			name: "after both windows closed",
			now:  time.Date(2026, 1, 5, 20, 0, 0, 0, time.UTC),
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := windows.Check(tt.now)
			allowed := len(got) == 0

			if allowed != tt.want {
				t.Fatalf("Check() = %v, want allowed = %v; findings: %v",
					allowed, tt.want, got)
			}
		})
	}
}

func TestDeliveryWindows_Check_Week(t *testing.T) {
	windows := DeliveryWindows{
		{
			Schedule: "0 11 * * 1-5",
			Duration: "2h",
			Timezone: "UTC",
		},
		{
			Schedule: "0 21 * * 1-5",
			Duration: "2h",
			Timezone: "UTC",
		},
	}

	tests := []struct {
		name string
		now  time.Time
		want bool
	}{
		// Monday
		{"Monday 10:00", time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC), false},
		{"Monday 12:00", time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC), true},
		{"Monday 15:00", time.Date(2026, 1, 5, 15, 0, 0, 0, time.UTC), false},
		{"Monday 22:00", time.Date(2026, 1, 5, 22, 0, 0, 0, time.UTC), true},
		{"Monday 23:00", time.Date(2026, 1, 5, 23, 0, 0, 0, time.UTC), false},

		// Tuesday
		{"Tuesday 10:00", time.Date(2026, 1, 6, 10, 0, 0, 0, time.UTC), false},
		{"Tuesday 12:00", time.Date(2026, 1, 6, 12, 0, 0, 0, time.UTC), true},
		{"Tuesday 15:00", time.Date(2026, 1, 6, 15, 0, 0, 0, time.UTC), false},
		{"Tuesday 22:00", time.Date(2026, 1, 6, 22, 0, 0, 0, time.UTC), true},
		{"Tuesday 23:00", time.Date(2026, 1, 6, 23, 0, 0, 0, time.UTC), false},

		// Wednesday
		{"Wednesday 10:00", time.Date(2026, 1, 7, 10, 0, 0, 0, time.UTC), false},
		{"Wednesday 12:00", time.Date(2026, 1, 7, 12, 0, 0, 0, time.UTC), true},
		{"Wednesday 15:00", time.Date(2026, 1, 7, 15, 0, 0, 0, time.UTC), false},
		{"Wednesday 22:00", time.Date(2026, 1, 7, 22, 0, 0, 0, time.UTC), true},
		{"Wednesday 23:00", time.Date(2026, 1, 7, 23, 0, 0, 0, time.UTC), false},

		// Thursday
		{"Thursday 10:00", time.Date(2026, 1, 8, 10, 0, 0, 0, time.UTC), false},
		{"Thursday 12:00", time.Date(2026, 1, 8, 12, 0, 0, 0, time.UTC), true},
		{"Thursday 15:00", time.Date(2026, 1, 8, 15, 0, 0, 0, time.UTC), false},
		{"Thursday 22:00", time.Date(2026, 1, 8, 22, 0, 0, 0, time.UTC), true},
		{"Thursday 23:00", time.Date(2026, 1, 8, 23, 0, 0, 0, time.UTC), false},

		// Friday
		{"Friday 10:00", time.Date(2026, 1, 9, 10, 0, 0, 0, time.UTC), false},
		{"Friday 12:00", time.Date(2026, 1, 9, 12, 0, 0, 0, time.UTC), true},
		{"Friday 15:00", time.Date(2026, 1, 9, 15, 0, 0, 0, time.UTC), false},
		{"Friday 22:00", time.Date(2026, 1, 9, 22, 0, 0, 0, time.UTC), true},
		{"Friday 23:00", time.Date(2026, 1, 9, 23, 0, 0, 0, time.UTC), false},

		// Saturday
		{"Saturday 10:00", time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC), false},
		{"Saturday 12:00", time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC), false},
		{"Saturday 15:00", time.Date(2026, 1, 10, 15, 0, 0, 0, time.UTC), false},
		{"Saturday 22:00", time.Date(2026, 1, 10, 22, 0, 0, 0, time.UTC), false},
		{"Saturday 23:00", time.Date(2026, 1, 10, 23, 0, 0, 0, time.UTC), false},

		// Sunday
		{"Sunday 10:00", time.Date(2026, 1, 11, 10, 0, 0, 0, time.UTC), false},
		{"Sunday 12:00", time.Date(2026, 1, 11, 12, 0, 0, 0, time.UTC), false},
		{"Sunday 15:00", time.Date(2026, 1, 11, 15, 0, 0, 0, time.UTC), false},
		{"Sunday 22:00", time.Date(2026, 1, 11, 22, 0, 0, 0, time.UTC), false},
		{"Sunday 23:00", time.Date(2026, 1, 11, 23, 0, 0, 0, time.UTC), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := windows.Check(tt.now)
			allowed := len(got) == 0

			if allowed != tt.want {
				t.Fatalf("Check() allowed = %v, want %v; findings: %v",
					allowed, tt.want, got)
			}
		})
	}
}

func TestDeliveryWindows_Check_BothOpen(t *testing.T) {
	windows := DeliveryWindows{
		{
			Schedule: "0 9 * * *",
			Duration: "3h",
			Timezone: "UTC",
		},
		{
			Schedule: "0 10 * * *",
			Duration: "3h",
			Timezone: "UTC",
		},
	}

	now := time.Date(2026, 1, 5, 11, 0, 0, 0, time.UTC)

	if got := windows.Check(now); len(got) != 0 {
		t.Fatalf("Check() = %v, want no findings when both windows are open", got)
	}
}

func TestDeliveryWindow_Check_Boundaries(t *testing.T) {
	window := DeliveryWindow{
		Schedule: "0 9 * * *",
		Duration: "2h",
		Timezone: "UTC",
	}

	tests := []struct {
		name string
		now  time.Time
		want bool
	}{
		{
			name: "at start",
			now:  time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC),
			want: true,
		},
		{
			name: "just before end",
			now:  time.Date(2026, 1, 5, 10, 59, 59, 0, time.UTC),
			want: true,
		},
		{
			name: "at end",
			now:  time.Date(2026, 1, 5, 11, 0, 0, 0, time.UTC),
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := window.check(tt.now)
			allowed := len(got) == 0

			if allowed != tt.want {
				t.Fatalf("check() = %v, want allowed = %v; findings: %v",
					allowed, tt.want, got)
			}
		})
	}
}
