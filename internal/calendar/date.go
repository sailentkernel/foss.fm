// Package calendar resolves civil dates independently of the length of a local day.
package calendar

import (
	"errors"
	"time"
)

const DateLayout = "2006-01-02"

func ParseDate(value string) (time.Time, error) {
	date, err := time.Parse(DateLayout, value)
	if err != nil || !ValidYear(date) {
		return time.Time{}, errors.New("expected a calendar date in YYYY-MM-DD format")
	}
	return date, nil
}

// Date returns the civil date as a UTC value for calendar arithmetic.
func Date(instant time.Time, zone *time.Location) time.Time {
	y, m, d := instant.In(zone).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func ValidYear(t time.Time) bool { return t.Year() >= 1 && t.Year() <= 9999 }

func ValidUnix(epoch int64) bool {
	const first, last = -62135596800, 253402300799 // UTC years 0001 through 9999.
	return epoch >= first && epoch <= last
}

// Boundary walks time zone intervals in UTC order. It selects the earlier
// midnight on a fold and the first valid instant after a gap, including a
// skipped date. Offsets in the supported zones are less than 48 hours.
func Boundary(date time.Time, zone *time.Location) time.Time {
	end := date.Add(48 * time.Hour)
	for start := date.Add(-48 * time.Hour); start.Before(end); {
		local := start.In(zone)
		_, offset := local.Zone()
		_, transition := local.ZoneBounds()
		candidate := date.Add(-time.Duration(offset) * time.Second)
		if candidate.Before(start) {
			candidate = start
		}
		if !transition.IsZero() && !transition.After(start) {
			// A TZif future rule can report the end of a 365-day year in
			// a leap year. The rule still applies through December 31.
			transition = time.Date(start.Year()+1, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		if transition.IsZero() || candidate.Before(transition) {
			return candidate.UTC()
		}
		start = transition
	}
	return end
}

func LoadZone(name string) (*time.Location, error) {
	if name == "" || name == "Local" {
		return nil, errors.New("expected UTC or an IANA timezone")
	}
	return time.LoadLocation(name)
}
