package policy

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestBlackoutRuleValidate(t *testing.T) {
	tests := []struct {
		name    string
		rule    *BlackoutRule
		wantErr string
	}{
		{
			name: "valid range",
			rule: &BlackoutRule{
				Dates: []DateRange{
					{From: "2026-12-24", Until: "2027-01-04"},
				},
			},
		},
		{
			name: "nil rule",
			rule: nil,
		},
		{
			name:    "missing dates",
			rule:    &BlackoutRule{},
			wantErr: "blackout.dates",
		},
		{
			name: "missing from",
			rule: &BlackoutRule{
				Dates: []DateRange{
					{Until: "2027-01-04"},
				},
			},
			wantErr: "blackout.dates[0].from",
		},
		{
			name: "invalid from",
			rule: &BlackoutRule{
				Dates: []DateRange{
					{From: "not-a-date", Until: "2027-01-04"},
				},
			},
			wantErr: `"not-a-date" is not a date`,
		},
		{
			name: "single day",
			rule: &BlackoutRule{
				Dates: []DateRange{
					{From: "2026-12-25"},
				},
			},
		},
		{
			name: "invalid until",
			rule: &BlackoutRule{
				Dates: []DateRange{
					{From: "2026-12-24", Until: "next-year"},
				},
			},
			wantErr: `"next-year" is not a date`,
		},
		{
			name: "until before from",
			rule: &BlackoutRule{
				Dates: []DateRange{
					{From: "2027-01-04", Until: "2026-12-24"},
				},
			},
			wantErr: "blackout.dates[0].until must not be before from",
		},
		{
			name: "same from and until",
			rule: &BlackoutRule{
				Dates: []DateRange{
					{From: "2026-12-25", Until: "2026-12-25"},
				},
			},
		},
		{
			name: "leap day",
			rule: &BlackoutRule{
				Dates: []DateRange{
					{From: "2028-02-29"},
				},
			},
		},
		{
			name: "invalid leap day",
			rule: &BlackoutRule{
				Dates: []DateRange{
					{From: "2027-02-29"},
				},
			},
			wantErr: `"2027-02-29" is not a date`,
		},
		{
			name: "multiple ranges",
			rule: &BlackoutRule{
				Dates: []DateRange{
					{From: "2026-12-24", Until: "2027-01-04"},
					{From: "2027-03-01", Until: "2027-03-05"},
				},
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

func TestBlackoutRuleCheck(t *testing.T) {
	tests := []struct {
		name    string
		rule    *BlackoutRule
		now     time.Time
		wantErr bool
	}{
		{
			name: "before blackout",
			rule: &BlackoutRule{
				Dates: []DateRange{{From: "2026-12-24", Until: "2027-01-04"}},
			},
			now: time.Date(2026, 12, 23, 23, 59, 59, 0, time.UTC),
		},
		{
			name: "at blackout start",
			rule: &BlackoutRule{
				Dates: []DateRange{{From: "2026-12-24", Until: "2027-01-04"}},
			},
			now:     time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC),
			wantErr: true,
		},
		{
			name: "inside blackout",
			rule: &BlackoutRule{
				Dates: []DateRange{{From: "2026-12-24", Until: "2027-01-04"}},
			},
			now:     time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC),
			wantErr: true,
		},
		{
			name: "at blackout end",
			rule: &BlackoutRule{
				Dates: []DateRange{{From: "2026-12-24", Until: "2027-01-04"}},
			},
			now:     time.Date(2027, 1, 4, 23, 59, 59, 0, time.UTC),
			wantErr: true,
		},
		{
			name: "after blackout",
			rule: &BlackoutRule{
				Dates: []DateRange{{From: "2026-12-24", Until: "2027-01-04"}},
			},
			now: time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC),
		},
		{
			name: "single day at start",
			rule: &BlackoutRule{
				Dates: []DateRange{{From: "2026-12-25"}},
			},
			now:     time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC),
			wantErr: true,
		},
		{
			name: "single day during day",
			rule: &BlackoutRule{
				Dates: []DateRange{{From: "2026-12-25"}},
			},
			now:     time.Date(2026, 12, 25, 23, 59, 59, 0, time.UTC),
			wantErr: true,
		},
		{
			name: "single day after",
			rule: &BlackoutRule{
				Dates: []DateRange{{From: "2026-12-25"}},
			},
			now: time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC),
		},
		{
			name: "year boundary",
			rule: &BlackoutRule{
				Dates: []DateRange{{From: "2026-12-31", Until: "2027-01-01"}},
			},
			now:     time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC),
			wantErr: true,
		},
		{
			name: "leap day",
			rule: &BlackoutRule{
				Dates: []DateRange{{From: "2028-02-29"}},
			},
			now:     time.Date(2028, 2, 29, 12, 0, 0, 0, time.UTC),
			wantErr: true,
		},
		{
			name: "inside second blackout",
			rule: &BlackoutRule{
				Dates: []DateRange{
					{From: "2026-12-24", Until: "2027-01-04"},
					{From: "2027-03-01", Until: "2027-03-05"},
				},
			},
			now:     time.Date(2027, 3, 3, 12, 0, 0, 0, time.UTC),
			wantErr: true,
		},
		{
			name: "between blackouts",
			rule: &BlackoutRule{
				Dates: []DateRange{
					{From: "2026-12-24", Until: "2027-01-04"},
					{From: "2027-03-01", Until: "2027-03-05"},
				},
			},
			now: time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC),
		},
		{
			name: "empty dates",
			rule: &BlackoutRule{},
			now:  time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			findings := tt.rule.check(tt.now)

			if tt.wantErr && len(findings) == 0 {
				t.Fatal("check() returned no findings, want a finding")
			}
			if !tt.wantErr && len(findings) != 0 {
				t.Fatalf("check() returned findings %v, want none", findings)
			}
		})
	}
}

func TestBlackoutRuleCheckTimezone(t *testing.T) {
	now := time.Date(2026, 12, 24, 23, 30, 0, 0, time.UTC)
	from := "2026-12-24"

	tests := []struct {
		name     string
		timezone string
		wantErr  bool
	}{
		{
			name:     "UTC",
			timezone: "UTC",
			wantErr:  true,
		},
		{
			name:     "Africa/Lagos",
			timezone: "Africa/Lagos",
			wantErr:  false,
		},
		{
			name:     "America/New_York",
			timezone: "America/New_York",
			wantErr:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rule := &BlackoutRule{
				Dates: []DateRange{
					{From: from},
				},
				Timezone: tt.timezone,
			}

			findings := rule.check(now)

			if tt.wantErr && len(findings) == 0 {
				t.Fatal("check() returned no findings, want a finding")
			}
			if !tt.wantErr && len(findings) != 0 {
				t.Fatalf("check() returned findings %v, want none", findings)
			}
		})
	}
}

func TestBlackoutRuleCheckMessage(t *testing.T) {
	rule := &BlackoutRule{
		Dates: []DateRange{
			{From: "2026-12-24", Until: "2027-01-04"},
		},
		Message: "Deliveries are suspended for the holiday release freeze.",
	}

	got := rule.check(time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC))

	want := []string{"Deliveries are suspended for the holiday release freeze."}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("check() = %v, want %v", got, want)
	}
}

func TestBlackoutRuleCheckDefaultsToUTC(t *testing.T) {
	rule := &BlackoutRule{
		Dates: []DateRange{
			{From: "2026-12-24"},
		},
	}

	// 23:00 at UTC+3 is still December 24 in UTC.
	now := time.Date(2026, 12, 24, 23, 0, 0, 0, time.FixedZone("UTC+3", 3*60*60))

	if findings := rule.check(now); len(findings) == 0 {
		t.Fatal("check() returned no findings, want a finding")
	}
}
