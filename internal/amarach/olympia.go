package amarach

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Olympia reads 3Olympia's "What's On" page: one card per show with a date or
// date range, door time and price. The page lists roughly the next two months;
// later shows load through a same-origin JS endpoint we don't use.
type Olympia struct{ PageURL string }

func NewOlympia() *Olympia { return &Olympia{PageURL: "https://www.3olympia.ie/whats-on"} }

func (o *Olympia) Venue() Venue {
	v := dirVenue("3olympia")
	v.URL = o.PageURL
	return v
}

func (o *Olympia) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	body, err := get(ctx, client, o.PageURL)
	if err != nil {
		return nil, err
	}
	return o.parse(body, now)
}

func (o *Olympia) parse(body []byte, now time.Time) ([]Event, error) {
	doc, err := parseHTML(body)
	if err != nil {
		return nil, err
	}
	headings := all(doc, "h3.card__heading")
	if len(headings) == 0 {
		return nil, errors.New("3olympia: no event cards on the page (layout changed?)")
	}
	today := StartOfDay(now)
	var out []Event
	for _, h := range headings {
		card := ancestor(h, "a")
		info := ancestor(h, ".card__info")
		if card == nil || info == nil {
			continue
		}
		start, until, ok := ParseDateRange(firstText(info, "time.card__date"), now)
		if !ok {
			continue
		}
		var price string
		hour, min, timed := 0, 0, false
		for _, col := range all(info, ".card__col") {
			label, val := firstText(col, ".card__sub-heading"), firstText(col, ".card__item")
			switch {
			case strings.EqualFold(label, "Doors"):
				hour, min, timed = ParseClock(val)
			case strings.HasPrefix(strings.ToLower(label), "price"):
				price = "From " + val
			}
		}
		last := start
		if !until.IsZero() {
			last = until
		}
		if last.Before(today) {
			continue
		}
		e := Event{
			Venue:   o.Venue(),
			Title:   text(h),
			Start:   start,
			Until:   until,
			AllDay:  !timed,
			Price:   price,
			SoldOut: strings.Contains(text(card), "Sold Out"),
			URL:     attr(card, "href"),
		}
		if timed {
			e.Start = At(start, hour, min)
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}
