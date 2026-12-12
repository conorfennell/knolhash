package amarach

import (
	"context"
	"errors"
	"net/http"
	neturl "net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// Opium (Wexford Street) lists one month at a time; its events page asks
// admin-ajax (action opiumAjaxEventShortcode) for each month's list, and
// so do we. Each <li>: .date "28 Jan", .price "€35 / 7:00pm", .type, and
// the title as the link's own text.
type Opium struct{ Months int }

func NewOpium() *Opium { return &Opium{Months: 4} }

func (s *Opium) Venue() Venue {
	v := dirVenue("opium")
	v.URL = "https://opium.ie/events/"
	return v
}

func (s *Opium) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	n := now.In(Dublin)
	first := time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, Dublin)
	var out []Event
	var lastErr error
	ok := 0
	for i := 0; i < s.Months; i++ {
		m := first.AddDate(0, i, 0)
		body, err := post(ctx, client, "https://opium.ie/wp-admin/admin-ajax.php", neturl.Values{
			"action": {"opiumAjaxEventShortcode"}, "ajax_flag": {"1"}, "page": {"1"}, "limit": {"-1"},
			"class": {"events-template"}, "category_slug": {""}, "search": {""}, "month_array": {m.Format("2006-01")},
		})
		if err != nil {
			lastErr = err
			continue
		}
		evs, err := s.parseMonth(body, m.Year(), now)
		if err != nil {
			lastErr = err
			continue
		}
		ok++
		out = append(out, evs...)
	}
	if ok == 0 {
		return nil, lastErr
	}
	return out, nil
}

// parseMonth reads one month's list. An empty month is not an error; a reply
// that is not a list (no <li> and no text at all) is.
func (s *Opium) parseMonth(body []byte, year int, now time.Time) ([]Event, error) {
	if strings.TrimSpace(string(body)) == "0" {
		return nil, errors.New("opium: admin-ajax refused the request")
	}
	doc, err := parseHTML(body)
	if err != nil {
		return nil, err
	}
	today := StartOfDay(now)
	var out []Event
	for _, li := range all(doc, "li") {
		t := first(li, ".titles")
		if t == nil {
			continue
		}
		a := first(t, "a")
		if a == nil {
			continue
		}
		day, err := time.ParseInLocation("2 Jan 2006", firstText(li, ".date")+" "+strconv.Itoa(year), Dublin)
		if err != nil || day.Before(today) {
			continue
		}
		var title strings.Builder
		for c := a.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.TextNode {
				title.WriteString(c.Data)
			}
		}
		e := Event{Venue: s.Venue(), Title: strings.TrimSpace(title.String()), Start: day, AllDay: true,
			URL: attr(a, "href"), Category: firstText(li, ".type")}
		price, clock, _ := strings.Cut(firstText(li, ".price"), "/")
		if h, m, ok := ParseClock(clock); ok {
			e.Start, e.AllDay = day.Add(time.Duration(h)*time.Hour+time.Duration(m)*time.Minute), false
		}
		if p := strings.TrimSpace(price); strings.HasPrefix(p, "€") {
			e.Price = p
		}
		if e.Title != "" {
			out = append(out, e)
		}
	}
	return out, nil
}
