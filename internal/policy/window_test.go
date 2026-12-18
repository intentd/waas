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
				Schedule: "0 17 * * 1-5",
				Duration: "2h",
				Timezone: "Africa/Lagos",
			},
		},
		{
			name:    "nil rule",
			rule:    nil,
			wantErr: "",
		},
		{
			name: "missing schedule",
			rule: &DeliveryWindowRule{
				Duration: "2h",
			},
			wantErr: "delivery_window.schedule is required",
		},
		{
			name: "invalid schedule",
			rule: &DeliveryWindowRule{
				Schedule: "invalid",
				Duration: "2h",
			},
			wantErr: "delivery_window.schedule",
		},
		{
			name: "missing duration",
			rule: &DeliveryWindowRule{
				Schedule: "0 17 * * 1-5",
			},
			wantErr: "delivery_window.duration is required",
		},
		{
			name: "invalid duration",
			rule: &DeliveryWindowRule{
				Schedule: "0 17 * * 1-5",
				Duration: "invalid",
			},
			wantErr: "delivery_window.duration",
		},
		{
			name: "zero duration",
			rule: &DeliveryWindowRule{
				Schedule: "0 17 * * 1-5",
				Duration: "0s",
			},
			wantErr: "delivery_window.duration must be greater than zero",
		},
		{
			name: "negative duration",
			rule: &DeliveryWindowRule{
				Schedule: "0 17 * * 1-5",
				Duration: "-1h",
			},
			wantErr: "delivery_window.duration must be greater than zero",
		},
		{
			name: "invalid time zone",
			rule: &DeliveryWindowRule{
				Schedule: "0 17 * * 1-5",
				Duration: "2h",
				Timezone: "Invalid/Zone",
			},
			wantErr: "delivery_window.timezone",
		},
		{
			name: "UTC default",
			rule: &DeliveryWindowRule{
				Schedule: "0 17 * * 1-5",
				Duration: "2h",
			},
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

func TestDeliveryWindowRuleCheck(t *testing.T) {
	// Monday, 17:00 UTC.
	start := time.Date(2025, time.January, 6, 17, 0, 0, 0, time.UTC)

	rule := &DeliveryWindowRule{
		Schedule: "0 17 * * 1-5",
		Duration: "2h",
		Timezone: "UTC",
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
			findings := rule.check(tt.now)

			if tt.wantErr && len(findings) == 0 {
				t.Fatal("check() returned no findings, want a finding")
			}
			if !tt.wantErr && len(findings) != 0 {
				t.Fatalf("check() returned findings %v, want none", findings)
			}
		})
	}
}

func TestDeliveryWindowRuleCheckDefaultsToUTC(t *testing.T) {
	rule := &DeliveryWindowRule{
		Schedule: "0 17 * * 1-5",
		Duration: "2h",
	}

	// 20:00 at UTC+3 is 17:00 UTC.
	now := time.Date(2025, time.January, 6, 20, 0, 0, 0, time.FixedZone("offset", 3*60*60))

	if findings := rule.check(now); len(findings) != 0 {
		t.Fatalf("check() returned findings %v, want none", findings)
	}
}

func TestDeliveryWindowRuleCheckInvalidRule(t *testing.T) {
	tests := []struct {
		name string
		rule *DeliveryWindowRule
	}{
		{
			name: "invalid time zone",
			rule: &DeliveryWindowRule{
				Schedule: "0 17 * * 1-5",
				Duration: "2h",
				Timezone: "Invalid/Zone",
			},
		},
		{
			name: "invalid duration",
			rule: &DeliveryWindowRule{
				Schedule: "0 17 * * 1-5",
				Duration: "invalid",
			},
		},
		{
			name: "invalid schedule",
			rule: &DeliveryWindowRule{
				Schedule: "invalid",
				Duration: "2h",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			findings := tt.rule.check(time.Now())
			if len(findings) == 0 {
				t.Fatal("check() returned no findings, want a finding")
			}
		})
	}
}

func TestDeliveryWindowRuleCheckOverlappingWindows(t *testing.T) {
	// Every hour, each window lasts 90 minutes.
	rule := &DeliveryWindowRule{
		Schedule: "0 * * * *",
		Duration: "90m",
		Timezone: "UTC",
	}

	// At 12:15, the 11:00 window is still open (until 12:30),
	// even though the 10:00 window has expired (at 11:30).
	now := time.Date(2025, time.January, 6, 12, 15, 0, 0, time.UTC)

	if findings := rule.check(now); len(findings) != 0 {
		t.Fatalf("check() returned findings %v, want none", findings)
	}
}

func TestDeliveryWindowRuleCheckMessage(t *testing.T) {
	rule := &DeliveryWindowRule{
		Schedule: "0 17 * * 1-5",
		Duration: "2h",
		Timezone: "UTC",
		Message:  "Production is in maintenance.",
	}

	got := rule.check(time.Date(2026, 12, 18, 16, 0, 0, 0, time.UTC))

	want := []string{"Production is in maintenance."}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("check() = %v, want %v", got, want)
	}
}
