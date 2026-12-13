// Package calendar resolves civil dates independently of the length of a local day.
package calendar

import (
	"errors"
	"strconv"
	"strings"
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
		transition := zoneEnd(local)
		candidate := date.Add(-time.Duration(offset) * time.Second)
		if candidate.Before(start) {
			candidate = start
		}

		if transition.IsZero() || candidate.Before(transition) {
			return candidate.UTC()
		}
		start = transition
	}
	return end
}

func LoadZone(name string) (*time.Location, error) {
	// Some systems expose host-specific files alongside the IANA zones.
	if name == "" || name == "Local" || name == "localtime" ||
		strings.HasPrefix(name, "posix/") || strings.HasPrefix(name, "right/") {
		return nil, errors.New("expected UTC or an IANA timezone")
	}
	return time.LoadLocation(name)
}

func LoadSourceZone(name string) (*time.Location, error) {
	if len(name) != 6 || (name[0] != '+' && name[0] != '-') || name[3] != ':' {
		return LoadZone(name)
	}
	hours, hErr := strconv.ParseUint(name[1:3], 10, 8)
	minutes, mErr := strconv.ParseUint(name[4:], 10, 8)
	if hErr != nil || mErr != nil || hours > 23 || minutes > 59 {
		return nil, errors.New("invalid timezone offset")
	}
	offset := int(hours*60+minutes) * 60
	if name[0] == '-' {
		offset = -offset
	}
	if offset == 0 {
		return time.UTC, nil
	}
	return time.FixedZone(name, offset), nil
}

// DateIntervals returns every half-open UTC interval belonging to the civil
// date. A rollback across midnight can make those intervals disjoint.
func DateIntervals(date time.Time, zone *time.Location) [][2]int64 {
	var intervals [][2]int64
	next := date.AddDate(0, 0, 1)
	for start, end := date.Add(-48*time.Hour), next.Add(48*time.Hour); start.Before(end); {
		local := start.In(zone)
		_, offset := local.Zone()
		transition := zoneEnd(local)
		stop := end
		if !transition.IsZero() && transition.Before(stop) {
			stop = transition
		}
		shift := -time.Duration(offset) * time.Second
		from, to := date.Add(shift), next.Add(shift)
		if from.Before(start) {
			from = start
		}
		if to.After(stop) {
			to = stop
		}
		if from.Before(to) {
			intervals = append(intervals, [2]int64{from.Unix(), to.Unix()})
		}
		start = stop
	}
	return intervals
}

func zoneEnd(local time.Time) time.Time {
	_, end := local.ZoneBounds()
	if !end.IsZero() && !end.After(local) {
		// A TZif future rule can report the end of a 365-day year in
		// a leap year. The rule still applies through December 31.
		return time.Date(local.UTC().Year()+1, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	return end
}
