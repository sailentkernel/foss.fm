package calendar

import (
	"testing"
	"time"
	_ "time/tzdata"
)

func TestBoundary(t *testing.T) {
	for _, test := range []struct{ zone, date, want string }{
		{"Europe/Helsinki", "2026-03-29", "2026-03-28T22:00:00Z"},
		{"Europe/Helsinki", "2026-03-30", "2026-03-29T21:00:00Z"},
		{"Europe/Helsinki", "2026-10-25", "2026-10-24T21:00:00Z"},
		{"Europe/Helsinki", "2026-10-26", "2026-10-25T22:00:00Z"},
		{"Pacific/Apia", "2011-12-30", "2011-12-30T10:00:00Z"},
		{"Pacific/Apia", "2011-12-31", "2011-12-30T10:00:00Z"},
		{"America/Sao_Paulo", "2018-11-04", "2018-11-04T03:00:00Z"},
		{"America/Havana", "2020-11-01", "2020-11-01T04:00:00Z"},
		{"Europe/Helsinki", "2080-01-01", "2079-12-31T22:00:00Z"},
		{"Europe/Helsinki", "2081-01-01", "2080-12-31T22:00:00Z"},
		{"America/New_York", "2080-12-31", "2080-12-31T05:00:00Z"},
	} {
		zone, err := LoadZone(test.zone)
		if err != nil {
			t.Fatal(err)
		}
		date, err := ParseDate(test.date)
		if err != nil {
			t.Fatal(err)
		}
		if got := Boundary(date, zone).Format(time.RFC3339); got != test.want {
			t.Errorf("%s %s: got %s, want %s", test.zone, test.date, got, test.want)
		}
	}
}
