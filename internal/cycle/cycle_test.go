package cycle

import (
	"testing"
)

func TestOccurrenceAt(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		anchor   string
		unit     string
		interval int
		monthEnd bool
		k        int
		want     string
	}{
		{"month end clamps to february", "2026-01-31", "month", 1, false, 1, "2026-02-28"},
		{"month end returns to 31", "2026-01-31", "month", 1, false, 2, "2026-03-31"},
		{"month end skips 30-day month", "2026-01-31", "month", 1, false, 3, "2026-04-30"},
		{"leap day yearly 2025", "2024-02-29", "year", 1, false, 1, "2025-02-28"},
		{"leap day yearly 2028", "2024-02-29", "year", 1, false, 4, "2028-02-29"},
		{"month end anchor 28th", "2026-02-28", "month", 1, true, 1, "2026-03-31"},
		{"month end anchor 28th april", "2026-02-28", "month", 1, true, 2, "2026-04-30"},
		{"quarterly across year", "2026-11-30", "month", 3, false, 1, "2027-02-28"},
		{"every two months", "2026-01-15", "month", 2, false, 1, "2026-03-15"},
		{"28 day cycle", "2026-01-01", "day", 28, false, 1, "2026-01-29"},
		{"28 day cycle second", "2026-01-01", "day", 28, false, 2, "2026-02-26"},
		{"weekly", "2026-01-01", "week", 1, false, 3, "2026-01-22"},
		{"yearly dec 31", "2026-12-31", "year", 1, false, 1, "2027-12-31"},
		{"no drift over 12 months", "2026-01-31", "month", 1, false, 12, "2027-01-31"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := OccurrenceAt(MustParse(tc.anchor), tc.unit, tc.interval, tc.monthEnd, tc.k)
			if err != nil {
				t.Fatalf("OccurrenceAt: %v", err)
			}
			if got.String() != tc.want {
				t.Fatalf("got %s, want %s", got.String(), tc.want)
			}
		})
	}
}

func TestNextOnOrAfter(t *testing.T) {
	t.Parallel()
	anchor := MustParse("2026-01-31")
	got, err := NextOnOrAfter(anchor, "month", 1, false, MustParse("2026-02-01"))
	if err != nil {
		t.Fatalf("next: %v", err)
	}
	if got.String() != "2026-02-28" {
		t.Fatalf("got %s, want 2026-02-28", got.String())
	}

	got, err = NextOnOrAfter(anchor, "month", 1, false, MustParse("2026-02-28"))
	if err != nil {
		t.Fatalf("next on due date: %v", err)
	}
	if got.String() != "2026-02-28" {
		t.Fatalf("due date must be inclusive, got %s", got.String())
	}
}

func TestPreview(t *testing.T) {
	t.Parallel()
	dates, err := Preview(MustParse("2026-01-31"), "month", 1, false, MustParse("2026-02-01"), 3)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	want := []string{"2026-02-28", "2026-03-31", "2026-04-30"}
	if len(dates) != len(want) {
		t.Fatalf("len %d, want %d", len(dates), len(want))
	}
	for i := range want {
		if dates[i].String() != want[i] {
			t.Fatalf("index %d: got %s want %s", i, dates[i].String(), want[i])
		}
	}
}

func TestParseRejectsInvalidDates(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"2026-02-29", "2026-13-01", "2026-1-1", "not-a-date", ""} {
		if _, err := Parse(raw); err == nil {
			t.Fatalf("expected error for %q", raw)
		}
	}
}

func TestIsMonthEnd(t *testing.T) {
	t.Parallel()
	if !IsMonthEnd(MustParse("2026-04-30")) {
		t.Fatal("april 30 should be month end")
	}
	if IsMonthEnd(MustParse("2026-04-29")) {
		t.Fatal("april 29 should not be month end")
	}
	if !IsMonthEnd(MustParse("2024-02-29")) {
		t.Fatal("leap february 29 should be month end")
	}
}

func TestOccurrenceAtRejectsInvalidInput(t *testing.T) {
	t.Parallel()
	anchor := MustParse("2026-01-31")
	cases := []struct {
		name     string
		unit     string
		interval int
		k        int
	}{
		{"unknown unit", "quarter", 1, 0},
		{"zero interval", "month", 0, 0},
		{"negative k", "month", 1, -1},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := OccurrenceAt(anchor, tc.unit, tc.interval, false, tc.k); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}
