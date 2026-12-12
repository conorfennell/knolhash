package amarach

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Academy reads The Academy's listings from the venueCloud JSON API that its
// own site calls on page load (venueCloudId 21 covers the main room, The
// Academy 2 and The Green Room). The page's embedded Next.js data is a stale
// snapshot, so the API is the source of truth.
type Academy struct{ APIURL string }

func NewAcademy() *Academy {
	return &Academy{APIURL: "https://www.venuecloud.net/api/events?venueCloudId=21"}
}

func (a *Academy) Venue() Venue {
	return Venue{Slug: "the-academy", Name: "The Academy", District: "D01", Kind: "music",
		URL: "https://www.theacademydublin.com"}
}

func (a *Academy) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	body, err := get(ctx, client, a.APIURL)
	if err != nil {
		return nil, err
	}
	return a.parse(body, now)
}

type venueCloudResponse struct {
	Error      string `json:"error"`
	TotalCount int    `json:"totalCount"`
	Events     []struct {
		Title     string `json:"title"`
		SubTitle  string `json:"subTitle"`
		StartDate struct {
			Date     string `json:"date"`     // "2026-12-12 19:00:00.000000"
			Timezone string `json:"timezone"` // "Europe/Dublin"
		} `json:"startDate"`
		Pricing    string `json:"pricing"`
		TicketsURL string `json:"ticketsUrl"`
		IsSoldOut  bool   `json:"isSoldOut"`
		Venue      string `json:"venue"`
	} `json:"events"`
}

func (a *Academy) parse(body []byte, now time.Time) ([]Event, error) {
	var r venueCloudResponse
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("academy: %w", err)
	}
	if r.Error != "" {
		return nil, fmt.Errorf("academy: venueCloud error: %s", r.Error)
	}
	if len(r.Events) == 0 {
		return nil, errors.New("academy: venueCloud returned no events (API changed?)")
	}
	var out []Event
	for _, e := range r.Events {
		loc := Dublin
		if e.StartDate.Timezone != "" {
			if l, err := time.LoadLocation(e.StartDate.Timezone); err == nil {
				loc = l
			}
		}
		start, err := time.ParseInLocation("2006-01-02 15:04:05.000000", e.StartDate.Date, loc)
		if err != nil || start.Before(now) {
			continue
		}
		room := ""
		if e.Venue != "" && e.Venue != "The Academy" {
			room = e.Venue // "The Academy 2", "The Green Room", or occasionally an outside venue
		}
		out = append(out, Event{
			Venue:    a.Venue(),
			Title:    strings.TrimSpace(e.Title),
			Subtitle: strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(e.SubTitle), "+ ")),
			Start:    start.In(Dublin),
			Room:     room,
			Category: "Gig",
			Price:    e.Pricing,
			SoldOut:  e.IsSoldOut,
			URL:      e.TicketsURL,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}
