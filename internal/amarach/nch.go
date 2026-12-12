package amarach

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// NCH reads the National Concert Hall's calendar: one server-rendered month
// grid per page (/calendar?date=YYYY-MM-01), each day listing its events with
// a start time. Days from the neighbouring months are skipped.
type NCH struct{ Months int }

func NewNCH() *NCH { return &NCH{Months: 4} }

func (s *NCH) Venue() Venue {
	v := dirVenue("national-concert-hall")
	v.URL = "https://www.nch.ie/calendar/"
	return v
}

func (s *NCH) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	n := now.In(Dublin)
	first := time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, Dublin)
	var out []Event
	for i := 0; i < s.Months; i++ {
		m := first.AddDate(0, i, 0)
		body, err := get(ctx, client, "https://www.nch.ie/calendar?date="+m.Format("2006-01-02"))
		if err != nil {
			if i == 0 {
				return nil, err
			}
			break
		}
		evs, err := s.parseMonth(body, m, now)
		if err != nil && i == 0 {
			return nil, err
		}
		out = append(out, evs...)
	}
	return out, nil
}

// parseMonth reads one month page; month is the 1st of that month.
func (s *NCH) parseMonth(body []byte, month, now time.Time) ([]Event, error) {
	doc, err := parseHTML(body)
	if err != nil {
		return nil, err
	}
	days := all(doc, ".day")
	if len(days) < 28 {
		return nil, errors.New("national-concert-hall: no calendar grid (layout changed?)")
	}
	today := StartOfDay(now)
	var out []Event
	for _, d := range days {
		if hasClass(d, "prev-month") || hasClass(d, "next-month") {
			continue
		}
		num := strings.Fields(firstText(d, ".day-number"))
		if len(num) == 0 {
			continue
		}
		dn, err := strconv.Atoi(num[len(num)-1])
		if err != nil {
			continue
		}
		day := time.Date(month.Year(), month.Month(), dn, 0, 0, 0, 0, Dublin)
		if day.Before(today) {
			continue
		}
		for _, li := range all(d, "li") {
			a := first(li, "a.title")
			if a == nil {
				continue
			}
			e := Event{Venue: s.Venue(), Title: text(a), Start: day, AllDay: true, URL: attr(a, "href")}
			if h, m, ok := ParseClock(firstText(li, ".meta")); ok {
				e.Start, e.AllDay = day.Add(time.Duration(h)*time.Hour+time.Duration(m)*time.Minute), false
			}
			if strings.HasPrefix(e.URL, "/") {
				e.URL = "https://www.nch.ie" + e.URL
			}
			out = append(out, e)
		}
	}
	return out, nil
}
