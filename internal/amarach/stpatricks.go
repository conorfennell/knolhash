package amarach

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// StPatricks reads St Patrick's Cathedral's concerts and events. The events
// page fills itself from WordPress admin-ajax (action=load_events, a date
// range); this sends the same request the page does, for a year ahead.
type StPatricks struct{}

func NewStPatricks() *StPatricks { return &StPatricks{} }

const stPatricksAjax = "https://www.stpatrickscathedral.ie/wp-admin/admin-ajax.php"

func (s *StPatricks) Venue() Venue {
	v := dirVenue("st-patricks-cathedral")
	v.URL = "https://www.stpatrickscathedral.ie/events"
	return v
}

func (s *StPatricks) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	today := StartOfDay(now)
	form := url.Values{"action": {"load_events"}, "type": {""},
		"start": {today.Format("02-01-2006")}, "end": {today.AddDate(1, 0, 0).Format("02-01-2006")}}
	body, err := post(ctx, client, stPatricksAjax, form)
	if err != nil {
		return nil, err
	}
	return s.parse(body, now)
}

var (
	spcDayRe    = regexp.MustCompile(`(\d{1,2})\s+(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)`)
	spcSuffixRe = regexp.MustCompile(`\s*\(\d{1,2}/\d{1,2}/\d{2,4}\)\s*$`)
	spcClockRe  = regexp.MustCompile(`(?i)^\s*(\d{1,2})(?:[:.](\d{2}))?\s*([ap]\.?m)?`)
)

// spcClock reads the start of "7.30-9.30pm", "8pm", "11:00 - 13:00", "4.00pm".
// A start without am/pm takes the range's ("7.30-9.30pm" is 19:30); a bare
// hour before 12 with no am/pm anywhere is read as 24-hour.
func spcClock(s string) (int, int, bool) {
	m := spcClockRe.FindStringSubmatch(s)
	if m == nil {
		return 0, 0, false
	}
	h, _ := strconv.Atoi(m[1])
	mi, _ := strconv.Atoi(m[2])
	ampm := strings.ToLower(strings.ReplaceAll(m[3], ".", ""))
	if ampm == "" {
		low := strings.ToLower(s)
		if strings.Contains(low, "pm") {
			ampm = "pm"
		} else if strings.Contains(low, "am") {
			ampm = "am"
		}
	}
	if ampm == "pm" && h < 12 {
		h += 12
	}
	if h > 23 || mi > 59 {
		return 0, 0, false
	}
	return h, mi, true
}

func (s *StPatricks) parse(body []byte, now time.Time) ([]Event, error) {
	doc, err := parseHTML(body)
	if err != nil {
		return nil, err
	}
	panels := all(doc, ".events__panel")
	if len(panels) == 0 {
		return nil, errors.New("st-patricks-cathedral: no event panels (layout changed?)")
	}
	today := StartOfDay(now)
	var out []Event
	for _, p := range panels {
		title := spcSuffixRe.ReplaceAllString(firstText(p, "h3"), "")
		m := spcDayRe.FindStringSubmatch(strings.ToLower(firstText(p, ".calendar")))
		if title == "" || m == nil {
			continue
		}
		day, _ := strconv.Atoi(m[1])
		month := shopMonths[m[2]]
		start := yearless(today, month, day)
		e := Event{Venue: s.Venue(), Title: title, Start: start, AllDay: true, URL: href(p, "/event/")}
		if h, mi, ok := spcClock(firstText(p, ".time")); ok {
			e.Start, e.AllDay = start.Add(time.Duration(h)*time.Hour+time.Duration(mi)*time.Minute), false
		}
		if e.URL == "" {
			e.URL = s.Venue().URL
		}
		if StartOfDay(e.Start).Before(today) {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}

// yearless dates a "Sat 12 Dec" that has no year: this year, unless that is
// more than a month gone, then next year.
func yearless(today time.Time, month time.Month, day int) time.Time {
	t := time.Date(today.Year(), month, day, 0, 0, 0, 0, Dublin)
	if t.Before(today.AddDate(0, -1, 0)) {
		t = t.AddDate(1, 0, 0)
	}
	return t
}
