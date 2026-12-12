package amarach

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

// IFI reads the Irish Film Institute's screenings, one "What's on" page per
// day (/whats-on?date=YYYY-MM-DD, server-rendered Astro). Each film card
// lists that day's screening times, each linking to its booking page.
type IFI struct {
	Days int // how many days ahead to read, today included
}

func NewIFI() *IFI { return &IFI{Days: 7} }

const ifiBase = "https://ifi.ie"

func (s *IFI) Venue() Venue {
	v := dirVenue("ifi")
	v.URL = ifiBase + "/whats-on"
	return v
}

func (s *IFI) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	today := StartOfDay(now)
	var out []Event
	for i := 0; i < s.Days; i++ {
		day := today.AddDate(0, 0, i)
		body, err := get(ctx, client, ifiBase+"/whats-on?date="+day.Format("2006-01-02"))
		if err != nil {
			if i == 0 {
				return nil, err
			}
			break // keep the days already read
		}
		evs, err := s.parseDay(body, day)
		if err != nil && i == 0 {
			return nil, err
		}
		out = append(out, evs...)
	}
	return out, nil
}

// parseDay reads one day's page. day is midnight in Dublin.
func (s *IFI) parseDay(body []byte, day time.Time) ([]Event, error) {
	doc, err := parseHTML(body)
	if err != nil {
		return nil, err
	}
	cards := all(doc, ".screening-card")
	if len(cards) == 0 {
		if strings.Contains(string(body), "date-navigation") {
			return nil, nil // a day with nothing on
		}
		return nil, errors.New("ifi: no screening cards (layout changed?)")
	}
	var out []Event
	for _, c := range cards {
		title := firstText(c, ".screening-card__title")
		page := href(first(c, ".screening-card__ctas"), "/films/")
		if title == "" {
			continue
		}
		if strings.HasPrefix(page, "/") {
			page = ifiBase + page
		}
		for _, sc := range all(c, ".screening-card__screening") {
			h, m, ok := ParseClock(firstText(sc, ".screening-card__time"))
			if !ok {
				continue
			}
			e := Event{Venue: s.Venue(), Title: title, Category: "Film", URL: page,
				Start: day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)}
			if sc.Data == "a" && strings.HasPrefix(attr(sc, "href"), "http") {
				e.URL = attr(sc, "href")
			}
			if strings.Contains(strings.ToLower(text(sc)), "sold out") {
				e.SoldOut = true
			}
			if e.URL == "" {
				e.URL = s.Venue().URL
			}
			out = append(out, e)
		}
	}
	return out, nil
}
