package httpapi

import (
	"errors"
	"net/url"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/calendar"
	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

type dateRange struct {
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	Timezone  string `json:"timezone"`
	StartAt   string `json:"start_at"`
	EndAt     string `json:"end_at"`
}

type selection struct {
	start, end time.Time
	zone       *time.Location
	store.Bounds
}

func selectDates(query url.Values, defaultStats, limitSpan bool, now time.Time) (*selection, error) {
	name := "UTC"
	if query.Has("timezone") {
		name = query.Get("timezone")
	}
	zone, err := calendar.LoadSourceZone(name)
	if err != nil {
		return nil, errors.New("timezone must be UTC, an IANA timezone, or a fixed offset such as +02:00.")
	}
	if query.Has("start_date") != query.Has("end_date") {
		return nil, errors.New("Supply both start_date and end_date.")
	}
	if !query.Has("start_date") {
		if !defaultStats {
			return nil, nil
		}
		end := calendar.Date(now, zone)
		return resolveDates(end.AddDate(0, 0, -30), end, zone)
	}
	start, startErr := calendar.ParseDate(query.Get("start_date"))
	end, endErr := calendar.ParseDate(query.Get("end_date"))
	if startErr != nil || endErr != nil {
		return nil, errors.New("Use YYYY-MM-DD for start_date and end_date.")
	}
	if !start.Before(end) {
		return nil, errors.New("end_date must be later than start_date.")
	}
	if limitSpan && end.After(start.AddDate(0, 0, 366)) {
		return nil, errors.New("The date range must span 1 to 366 calendar dates.")
	}
	return resolveDates(start, end, zone)
}

func resolveDates(start, end time.Time, zone *time.Location) (*selection, error) {
	if !calendar.ValidYear(start) || !calendar.ValidYear(end) {
		return nil, errors.New("The calendar dates must fall in years 0001 through 9999.")
	}
	startAt, endAt := calendar.Boundary(start, zone), calendar.Boundary(end, zone)
	if !calendar.ValidYear(startAt) || !calendar.ValidYear(endAt) {
		return nil, errors.New("The UTC boundaries must fall in years 0001 through 9999.")
	}
	return &selection{
		start: start, end: end, zone: zone, Bounds: store.Bounds{Start: startAt.Unix(), End: endAt.Unix()},
	}, nil
}

func (s selection) wire() dateRange {
	return dateRange{
		StartDate: s.start.Format(calendar.DateLayout), EndDate: s.end.Format(calendar.DateLayout),
		Timezone: s.zone.String(), StartAt: instant(s.Start), EndAt: instant(s.End),
	}
}

func (s selection) days() int { return int((s.end.Unix() - s.start.Unix()) / (24 * 60 * 60)) }

func (s selection) dayBounds() []store.DayBounds {
	result := make([]store.DayBounds, 0, s.days())
	for date := s.start; date.Before(s.end); date = date.AddDate(0, 0, 1) {
		day := store.DayBounds{Date: date.Format(calendar.DateLayout)}
		for _, span := range calendar.DateIntervals(date, s.zone) {
			day.Intervals = append(day.Intervals, store.Bounds{Start: span[0], End: span[1]})
		}
		if len(day.Intervals) == 0 {
			boundary := calendar.Boundary(date, s.zone).Unix()
			day.Intervals = []store.Bounds{{Start: boundary, End: boundary}}
		}
		result = append(result, day)
	}
	return result
}
