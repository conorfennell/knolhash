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
	evs, err := o.parse(body, now)
	if err != nil {
		return nil, err
	}
	o.categorise(ctx, client, evs)
	return evs, nil
}

// olympiaCategories are the page's "Event type" filter values, in priority
// order (Cinderella is in Arts & Theatre, Comedy and Family: the first wins).
// Music (1) is the venue's default, so it is not asked for.
var olympiaCategories = []struct{ id, name string }{
	{"3", "Comedy"}, {"2", "Theatre"}, {"11", "Podcast"}, {"12", "Talk"}, {"4", "Family"},
}

type olympiaSearch struct {
	Results []struct {
		URL struct {
			Event string `json:"event"`
		} `json:"url"`
	} `json:"results"`
	NumberOfHits int `json:"numberOfHits"`
}

// categorise asks the listing's own filter endpoint (search/events, 24 per
// page; it wants the empty "announced" parameter) which shows are comedy,
// theatre and so on. A failure leaves events uncategorised, never fails.
func (o *Olympia) categorise(ctx context.Context, client *http.Client, evs []Event) {
	cat := map[string]string{}
	for i := len(olympiaCategories) - 1; i >= 0; i-- {
		c := olympiaCategories[i]
		for off := 0; off < 240; off += 24 {
			body, err := get(ctx, client, fmt.Sprintf("https://www.3olympia.ie/search/events/P%d?announced=&category=%s", off, c.id))
			if err != nil {
				break
			}
			var r olympiaSearch
			if json.Unmarshal(body, &r) != nil || len(r.Results) == 0 {
				break
			}
			for _, x := range r.Results {
				cat[strings.TrimSuffix(x.URL.Event, "/")] = c.name
			}
			if off+24 >= r.NumberOfHits {
				break
			}
		}
	}
	for i := range evs {
		if c, ok := cat[strings.TrimSuffix(evs[i].URL, "/")]; ok {
			evs[i].Category = c
		}
	}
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
		// A card can carry a second heading, a note such as "- Change Of Venue":
		// that is the subtitle of the first, never an event of its own.
		hs := all(info, "h3.card__heading")
		if len(hs) > 0 && hs[0] != h {
			continue
		}
		var notes []string
		for _, x := range hs[1:] {
			if n := strings.TrimSpace(strings.TrimLeft(text(x), "-–— ")); n != "" {
				notes = append(notes, n)
			}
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
			Venue:    o.Venue(),
			Title:    text(h),
			Subtitle: strings.Join(notes, " · "),
			Start:    start,
			Until:    until,
			AllDay:   !timed,
			Price:    price,
			SoldOut:  strings.Contains(text(card), "Sold Out"),
			URL:      attr(card, "href"),
		}
		if timed {
			e.Start = At(start, hour, min)
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}
