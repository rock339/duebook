// Package cycle implements calendar arithmetic for recurring plans.
// Every occurrence is derived from the anchor date, never from the previous
// occurrence, so month-end clamping cannot drift.
package cycle

import (
	"errors"
	"fmt"
	"time"
)

// Date is a timezone-free calendar date.
type Date struct {
	Y int
	M time.Month
	D int
}

// ErrInvalidDate is returned for malformed or out-of-range dates.
var ErrInvalidDate = errors.New("invalid date")

// Parse parses a YYYY-MM-DD date.
func Parse(s string) (Date, error) {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return Date{}, fmt.Errorf("%w: %q", ErrInvalidDate, s)
	}
	return Date{Y: t.Year(), M: t.Month(), D: t.Day()}, nil
}

// MustParse is Parse for constants and tests.
func MustParse(s string) Date {
	d, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return d
}

// Time converts the date to midnight UTC.
func (d Date) Time() time.Time {
	return time.Date(d.Y, d.M, d.D, 0, 0, 0, 0, time.UTC)
}

// String formats the date as YYYY-MM-DD.
func (d Date) String() string {
	return d.Time().Format("2006-01-02")
}

// Valid reports whether the date exists on the calendar.
func (d Date) Valid() bool {
	if d.Y < 1 || d.Y > 9999 {
		return false
	}
	return d.D >= 1 && d.D <= DaysIn(d.Y, d.M)
}

// Compare returns -1, 0 or 1.
func (d Date) Compare(o Date) int {
	switch {
	case d.Y != o.Y:
		return sign(d.Y - o.Y)
	case d.M != o.M:
		return sign(int(d.M) - int(o.M))
	case d.D != o.D:
		return sign(d.D - o.D)
	default:
		return 0
	}
}

// Before reports d < o.
func (d Date) Before(o Date) bool { return d.Compare(o) < 0 }

// After reports d > o.
func (d Date) After(o Date) bool { return d.Compare(o) > 0 }

// DaysIn returns the number of days in the given month.
func DaysIn(y int, m time.Month) int {
	return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// IsMonthEnd reports whether the date is the last day of its month.
func IsMonthEnd(d Date) bool {
	return d.D == DaysIn(d.Y, d.M)
}

// AddDays returns the date shifted by n calendar days.
func (d Date) AddDays(n int) Date {
	t := d.Time().AddDate(0, 0, n)
	return Date{Y: t.Year(), M: t.Month(), D: t.Day()}
}

// AddMonthsClamped shifts by months, clamping the day to the target month.
// When monthEnd is true the result is always the last day of the target month.
func (d Date) AddMonthsClamped(months int, monthEnd bool) Date {
	total := d.Y*12 + int(d.M) - 1 + months
	y := total / 12
	m := total % 12
	if m < 0 {
		m += 12
		y--
	}
	month := time.Month(m + 1)
	day := d.D
	if monthEnd {
		day = DaysIn(y, month)
	} else if max := DaysIn(y, month); day > max {
		day = max
	}
	return Date{Y: y, M: month, D: day}
}

// OccurrenceAt returns the k-th occurrence of a plan anchored at anchor.
func OccurrenceAt(anchor Date, unit string, interval int, monthEnd bool, k int) (Date, error) {
	if !anchor.Valid() {
		return Date{}, fmt.Errorf("%w: anchor %s", ErrInvalidDate, anchor)
	}
	if interval < 1 {
		return Date{}, fmt.Errorf("%w: interval must be >= 1", ErrInvalidDate)
	}
	if k < 0 {
		return Date{}, fmt.Errorf("%w: k must be >= 0", ErrInvalidDate)
	}
	switch unit {
	case "day":
		return anchor.AddDays(k * interval), nil
	case "week":
		return anchor.AddDays(k * interval * 7), nil
	case "month":
		return anchor.AddMonthsClamped(k*interval, monthEnd), nil
	case "year":
		return anchor.AddMonthsClamped(k*interval*12, monthEnd), nil
	default:
		return Date{}, fmt.Errorf("%w: unit %q", ErrInvalidDate, unit)
	}
}

const maxSearch = 100000

// EstimateIndex returns a lower-bound k such that OccurrenceAt(k) is at or
// before the first occurrence on or after from. Starting a scan here keeps
// day/week subscriptions with old anchors O(1) instead of O(elapsed periods).
func EstimateIndex(anchor Date, unit string, interval int, from Date) int {
	if interval < 1 {
		return 0
	}
	var index int
	switch unit {
	case "day":
		index = int(from.Time().Sub(anchor.Time()).Hours()/24) / interval
	case "week":
		index = int(from.Time().Sub(anchor.Time()).Hours()/24) / (7 * interval)
	case "month":
		index = ((from.Y-anchor.Y)*12 + int(from.M) - int(anchor.M)) / interval
	case "year":
		index = ((from.Y-anchor.Y)*12 + int(from.M) - int(anchor.M)) / (12 * interval)
	default:
		return 0
	}
	if index < 0 {
		return 0
	}
	return index
}

// NextOnOrAfter returns the first occurrence on or after from.
func NextOnOrAfter(anchor Date, unit string, interval int, monthEnd bool, from Date) (Date, error) {
	start := EstimateIndex(anchor, unit, interval, from)
	if start > 0 {
		start--
	}
	for k := start; k < start+maxSearch; k++ {
		d, err := OccurrenceAt(anchor, unit, interval, monthEnd, k)
		if err != nil {
			return Date{}, err
		}
		if !d.Before(from) {
			return d, nil
		}
	}
	return Date{}, fmt.Errorf("%w: no occurrence within %d periods", ErrInvalidDate, maxSearch)
}

// Preview returns count occurrences starting from the first one on or after from.
func Preview(anchor Date, unit string, interval int, monthEnd bool, from Date, count int) ([]Date, error) {
	if count < 0 {
		return nil, fmt.Errorf("%w: count must be >= 0", ErrInvalidDate)
	}
	out := make([]Date, 0, count)
	start := EstimateIndex(anchor, unit, interval, from)
	if start > 0 {
		start--
	}
	for k := start; k < start+maxSearch && len(out) < count; k++ {
		d, err := OccurrenceAt(anchor, unit, interval, monthEnd, k)
		if err != nil {
			return nil, err
		}
		if d.Before(from) {
			continue
		}
		out = append(out, d)
	}
	return out, nil
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	default:
		return 0
	}
}
