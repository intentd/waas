package policy

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDeliveryWindowRuleValidate(t *testing.T) {
	tests := []struct {
		name    string
		rule    *DeliveryWindowRule
		wantErr string
	}{
		{
			name: "valid",
			rule: &DeliveryWindowRule{
				Windows: DeliveryWindows{
					{
						Schedule: "0 17 * * 1-5",
						Duration: "2h",
						Timezone: "Africa/Lagos",
					},
				},
			},
		},
		{
			name:    "nil rule",
			rule:    nil,
			wantErr: "",
		},
		{
			name:    "no windows",
			rule:    &DeliveryWindowRule{},
			wantErr: "windows.windows must contain at least one delivery window",
		},
		{
			name: "invalid window",
			rule: &DeliveryWindowRule{
				Windows: DeliveryWindows{
					{
						Schedule: "invalid",
						Duration: "2h",
					},
				},
			},
			wantErr: "windows[0]: schedule",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.rule.Validate()

			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() error = %v, want nil", err)
				}
				return
			}

			if err == nil {
				t.Fatalf("Validate() error = nil, want error containing %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Validate() error = %q, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestDeliveryWindowsValidate(t *testing.T) {
	tests := []struct {
		name    string
		windows DeliveryWindows
		wantErr string
	}{
		{
			name: "valid",
			windows: DeliveryWindows{
				{
					Schedule: "0 17 * * 1-5",
					Duration: "2h",
					Timezone: "Africa/Lagos",
				},
				{
					Schedule: "0 9 * * 6",
					Duration: "3h",
				},
			},
		},
		{
			name: "missing schedule",
			windows: DeliveryWindows{
				{Duration: "2h"},
			},
			wantErr: "windows[0]: schedule is required",
		},
		{
			name: "invalid schedule",
			windows: DeliveryWindows{
				{Schedule: "invalid", Duration: "2h"},
			},
			wantErr: "windows[0]: schedule",
		},
		{
			name: "missing duration",
			windows: DeliveryWindows{
				{Schedule: "0 17 * * 1-5"},
			},
			wantErr: "windows[0]: duration is required",
		},
		{
			name: "invalid duration",
			windows: DeliveryWindows{
				{Schedule: "0 17 * * 1-5", Duration: "invalid"},
			},
			wantErr: "windows[0]: duration",
		},
		{
			name: "zero duration",
			windows: DeliveryWindows{
				{Schedule: "0 17 * * 1-5", Duration: "0s"},
			},
			wantErr: "windows[0]: duration must be greater than zero",
		},
		{
			name: "negative duration",
			windows: DeliveryWindows{
				{Schedule: "0 17 * * 1-5", Duration: "-1h"},
			},
			wantErr: "windows[0]: duration must be greater than zero",
		},
		{
			name: "invalid time zone",
			windows: DeliveryWindows{
				{
					Schedule: "0 17 * * 1-5",
					Duration: "2h",
					Timezone: "Invalid/Zone",
				},
			},
			wantErr: "windows[0]: timezone",
		},
		{
			name: "invalid second window",
			windows: DeliveryWindows{
				{
					Schedule: "0 17 * * 1-5",
					Duration: "2h",
				},
				{
					Schedule: "invalid",
					Duration: "2h",
				},
			},
			wantErr: "windows[1]: schedule",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.windows.Validate()

			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() error = %v, want nil", err)
				}
				return
			}

			if err == nil {
				t.Fatalf("Validate() error = nil, want error containing %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Validate() error = %q, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestDeliveryWindowsCheck(t *testing.T) {
	// Monday, 17:00 UTC.
	start := time.Date(2025, time.January, 6, 17, 0, 0, 0, time.UTC)

	windows := DeliveryWindows{
		{
			Schedule: "0 17 * * 1-5",
			Duration: "2h",
			Timezone: "UTC",
		},
	}

	tests := []struct {
		name    string
		now     time.Time
		wantErr bool
	}{
		{
			name:    "before window",
			now:     start.Add(-time.Nanosecond),
			wantErr: true,
		},
		{
			name:    "at window start",
			now:     start,
			wantErr: false,
		},
		{
			name:    "inside window",
			now:     start.Add(time.Hour),
			wantErr: false,
		},
		{
			name:    "at window end",
			now:     start.Add(2 * time.Hour),
			wantErr: true,
		},
		{
			name:    "after window",
			now:     start.Add(2*time.Hour + time.Nanosecond),
			wantErr: true,
		},
		{
			name:    "next weekday window",
			now:     start.Add(24 * time.Hour),
			wantErr: false,
		},
		{
			name:    "weekend outside window",
			now:     time.Date(2025, time.January, 11, 17, 30, 0, 0, time.UTC),
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			findings := windows.Check(tt.now)

			if tt.wantErr && len(findings) == 0 {
				t.Fatal("Check() returned no findings, want a finding")
			}
			if !tt.wantErr && len(findings) != 0 {
				t.Fatalf("Check() returned findings %v, want none", findings)
			}
		})
	}
}

func TestDeliveryWindowsCheckDefaultsToUTC(t *testing.T) {
	windows := DeliveryWindows{
		{
			Schedule: "0 17 * * 1-5",
			Duration: "2h",
		},
	}

	// 20:00 at UTC+3 is 17:00 UTC.
	now := time.Date(2025, time.January, 6, 20, 0, 0, 0, time.FixedZone("offset", 3*60*60))

	if findings := windows.Check(now); len(findings) != 0 {
		t.Fatalf("Check() returned findings %v, want none", findings)
	}
}

func TestDeliveryWindowsCheckInvalidWindow(t *testing.T) {
	tests := []struct {
		name    string
		windows DeliveryWindows
	}{
		{
			name: "invalid time zone",
			windows: DeliveryWindows{
				{
					Schedule: "0 17 * * 1-5",
					Duration: "2h",
					Timezone: "Invalid/Zone",
				},
			},
		},
		{
			name: "invalid duration",
			windows: DeliveryWindows{
				{
					Schedule: "0 17 * * 1-5",
					Duration: "invalid",
				},
			},
		},
		{
			name: "invalid schedule",
			windows: DeliveryWindows{
				{
					Schedule: "invalid",
					Duration: "2h",
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			findings := tt.windows.Check(time.Now())
			if len(findings) == 0 {
				t.Fatal("Check() returned no findings, want a finding")
			}
		})
	}
}

func TestDeliveryWindowsCheckMultipleWindows(t *testing.T) {
	// Monday, 17:00 UTC.
	now := time.Date(2025, time.January, 6, 17, 30, 0, 0, time.UTC)

	windows := DeliveryWindows{
		{
			Schedule: "0 9 * * 1-5",
			Duration: "2h",
			Timezone: "UTC",
		},
		{
			Schedule: "0 17 * * 1-5",
			Duration: "2h",
			Timezone: "UTC",
		},
	}

	if findings := windows.Check(now); len(findings) != 0 {
		t.Fatalf("Check() returned findings %v, want none", findings)
	}
}

func TestDeliveryWindowsCheckOverlappingWindows(t *testing.T) {
	// Every hour, each window lasts 90 minutes.
	windows := DeliveryWindows{
		{
			Schedule: "0 * * * *",
			Duration: "90m",
			Timezone: "UTC",
		},
	}

	// At 12:15, the 11:00 window is still open.
	now := time.Date(2025, time.January, 6, 12, 15, 0, 0, time.UTC)

	if findings := windows.Check(now); len(findings) != 0 {
		t.Fatalf("Check() returned findings %v, want none", findings)
	}
}

func TestDeliveryWindowsCheckMessage(t *testing.T) {
	windows := DeliveryWindows{
		{
			Schedule: "0 17 * * 1-5",
			Duration: "2h",
			Timezone: "UTC",
			Message:  "Production is in maintenance.",
		},
	}

	got := windows.Check(time.Date(2026, 12, 18, 16, 0, 0, 0, time.UTC))

	want := []string{"Production is in maintenance."}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Check() = %v, want %v", got, want)
	}
}

func TestDeliveryWindowsCheckReturnsOpenWhenAnyWindowIsOpen(t *testing.T) {
	windows := DeliveryWindows{
		{
			Schedule: "0 9 * * 1-5",
			Duration: "2h",
			Timezone: "UTC",
		},
		{
			Schedule: "0 17 * * 1-5",
			Duration: "2h",
			Timezone: "UTC",
		},
	}

	// Monday, 17:30 UTC. The first window is closed, the second is open.
	now := time.Date(2025, time.January, 6, 17, 30, 0, 0, time.UTC)

	if findings := windows.Check(now); len(findings) != 0 {
		t.Fatalf("Check() returned findings %v, want none", findings)
	}
}

func TestDeliveryWindow_Dates(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Skip("no tz database")
	}
	rule := &DeliveryWindowRule{Rule: Rule{OnViolation: Deny}, Windows: DeliveryWindows{
		{Schedule: "0 11 * * 1-5", Duration: "2h", Timezone: "Europe/London"},
		{Schedule: "0 14 * * *", Duration: "2h", Timezone: "Europe/London", Message: "emergency rollouts for api service",
			Dates: []DateRange{{From: "2026-12-22"}}},
	}}
	if err := rule.Validate(); err != nil {
		t.Fatal(err)
	}
	at := func(day string, hour int) time.Time {
		d, _ := time.ParseInLocation(DateLayout, day, london)
		return d.Add(time.Duration(hour) * time.Hour)
	}
	for name, tc := range map[string]struct {
		now  time.Time
		open bool
	}{
		"the weekday window":                   {at("2026-12-23", 12), true},  // Wednesday 12:00
		"the dated window, on its date":        {at("2026-12-22", 15), true},  // Tuesday 15:00: the dated one, not the weekday one
		"the dated window, on another day":     {at("2026-12-24", 15), false}, // not its date
		"the dated window, the day after":      {at("2026-12-23", 15), false},
		"outside both, on the date":            {at("2026-12-22", 17), false},
		"the dated window's end is exclusive":  {at("2026-12-22", 16), false},
		"the weekday window, no date to be on": {at("2026-12-26", 12), false}, // Saturday
	} {
		got := rule.Windows.Check(tc.now)
		if (len(got) == 0) != tc.open {
			t.Errorf("%s: open %v, want %v (%v)", name, len(got) == 0, tc.open, got)
		}
	}

	bad := DeliveryWindow{Schedule: "0 14 * * *", Duration: "2h", Dates: []DateRange{{From: "2026-12-24", Until: "2026-12-22"}}}
	if err := bad.Validate(); err == nil || !strings.Contains(err.Error(), "until must not be before from") {
		t.Errorf("a window ending before it starts: %v", err)
	}
	old := &DeliveryWindowRule{Windows: DeliveryWindows{{Schedule: "0 14 * * *", Duration: "2h", Dates: []DateRange{{From: "2020-01-01"}}}}}
	if w := old.Warnings(); len(w) != 1 || !strings.Contains(w[0], "delivery_windows.windows[0].dates[0]") {
		t.Errorf("an expired date: %v", w)
	}
}
