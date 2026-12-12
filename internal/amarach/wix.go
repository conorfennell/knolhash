package amarach

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
)

// WixRepeater reads a Wix page whose listing is a repeater: one item per show,
// each with a title, a date line and a link. The server-rendered page carries
// every item's text in its "wix-warmup-data" JSON, keyed "<component>__<item>".
//
// Wix component ids are generated, so nothing here names one. The repeater is
// the component whose props list item ids; within an item, the date is the
// visible field that reads like a listing date, and the title is the field
// that holds plain text in the most items.
type WixRepeater struct {
	Slug     string
	PageURL  string
	Category string
}

// NewHelix reads The Helix (DCU, Glasnevin).
func NewHelix() *WixRepeater {
	return &WixRepeater{Slug: "helix", PageURL: "https://www.thehelix.ie/whats-on"}
}

func (w *WixRepeater) Venue() Venue {
	v := dirVenue(w.Slug)
	v.URL = w.PageURL
	return v
}

func (w *WixRepeater) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	body, err := get(ctx, client, w.PageURL)
	if err != nil {
		return nil, err
	}
	return w.parse(body, now)
}

var (
	wixWarmupRe = regexp.MustCompile(`(?s)<script[^>]*id="wix-warmup-data"[^>]*>(.*?)</script>`)
	wixTagRe    = regexp.MustCompile(`<[^>]+>`)
	// "Sat 12th December 2026 8.00pm" or "Wed 10th March 2027"
	wixDateRe = regexp.MustCompile(`(?i)^(?:mon|tue|wed|thu|fri|sat|sun)[a-z]*\.? \d{1,2}(?:st|nd|rd|th)? [a-z]+ \d{4}(?: \d{1,2}(?:[.:]\d{2})?\s*[ap]m)?$`)
	// "20th November 2026 – 10th January 2027"
	wixRangeRe = regexp.MustCompile(`(?i)^\d{1,2}(?:st|nd|rd|th)? [a-z]+ \d{4} [–—-] \d{1,2}(?:st|nd|rd|th)? [a-z]+ \d{4}$`)
	// any field mentioning a date is a description, not a title
	wixAnyDateRe = regexp.MustCompile(`(?i)\d{1,2}(?:st|nd|rd|th) [a-z]+`)
)

type wixProps struct {
	HTML   *string `json:"html"`
	Hidden bool    `json:"hidden"`
	Label  string  `json:"label"`
	Link   *struct {
		Href string `json:"href"`
	} `json:"link"`
	Items []string `json:"items"`
}

func wixText(h string) string {
	return strings.Join(strings.Fields(html.UnescapeString(wixTagRe.ReplaceAllString(h, " "))), " ")
}

func (w *WixRepeater) parse(body []byte, now time.Time) ([]Event, error) {
	m := wixWarmupRe.FindSubmatch(body)
	if m == nil {
		return nil, errors.New(w.Slug + ": no wix-warmup-data on the page (layout changed?)")
	}
	var warm struct {
		Platform struct {
			SSRPropsUpdates []map[string]json.RawMessage `json:"ssrPropsUpdates"`
		} `json:"platform"`
	}
	if err := json.Unmarshal(m[1], &warm); err != nil {
		return nil, errors.New(w.Slug + ": wix-warmup-data: " + err.Error())
	}

	// item id -> component -> props; later updates win.
	byItem := map[string]map[string]wixProps{}
	var items []string
	for _, upd := range warm.Platform.SSRPropsUpdates {
		for key, raw := range upd {
			var p wixProps
			if json.Unmarshal(raw, &p) != nil {
				continue
			}
			if len(p.Items) > len(items) {
				items = p.Items // the repeater (the biggest list wins)
			}
			comp, item, ok := strings.Cut(key, "__")
			if !ok {
				continue
			}
			if byItem[item] == nil {
				byItem[item] = map[string]wixProps{}
			}
			old := byItem[item][comp]
			if p.HTML == nil {
				p.HTML = old.HTML
			}
			if p.Link == nil {
				p.Link = old.Link
			}
			if p.Label == "" {
				p.Label = old.Label
			}
			byItem[item][comp] = p
		}
	}
	if len(items) == 0 {
		return nil, errors.New(w.Slug + ": no repeater items in wix-warmup-data (layout changed?)")
	}

	isTitle := func(p wixProps) (string, bool) {
		if p.Hidden || p.HTML == nil {
			return "", false
		}
		t := wixText(*p.HTML)
		up := strings.ToUpper(t)
		if t == "" || len(t) > 120 || wixAnyDateRe.MatchString(t) || up == "SHOW DETAILS" || up == "BOOK NOW" || strings.HasPrefix(up, "ON SALE") {
			return "", false
		}
		if strings.HasSuffix(t, "...") { // Wix cuts long titles itself
			t = strings.TrimRight(strings.TrimSuffix(t, "..."), " ") + "…"
		}
		return t, true
	}
	// The title component is the one with title-like text in the most items.
	votes := map[string]int{}
	for _, id := range items {
		for comp, p := range byItem[id] {
			if _, ok := isTitle(p); ok {
				votes[comp]++
			}
		}
	}
	titleComp, best := "", 0
	for comp, n := range votes {
		if n > best || (n == best && comp < titleComp) {
			titleComp, best = comp, n
		}
	}

	today := StartOfDay(now)
	var out []Event
	for _, id := range items {
		props := byItem[id]
		title, ok := isTitle(props[titleComp])
		if !ok {
			continue
		}
		e := Event{Venue: w.Venue(), Title: title, Category: w.Category, URL: w.PageURL}
		for _, p := range props {
			if p.Link != nil && strings.HasPrefix(p.Link.Href, "http") && e.URL == w.PageURL {
				e.URL = p.Link.Href
			}
			if p.Hidden || p.HTML == nil || !e.Start.IsZero() {
				continue
			}
			t := wixText(*p.HTML)
			if !wixDateRe.MatchString(t) && !wixRangeRe.MatchString(t) {
				continue
			}
			start, until, ok := ParseDateRange(t, now)
			if !ok {
				continue
			}
			e.Start, e.Until, e.AllDay = start, until, true
			if until.IsZero() {
				if h, mi, ok := ParseClock(t); ok {
					e.Start, e.AllDay = At(start, h, mi), false
				}
			}
		}
		if e.Start.IsZero() {
			continue
		}
		last := e.Start
		if !e.Until.IsZero() {
			last = e.Until
		}
		if last.Before(today) {
			continue
		}
		e.SoldOut = strings.Contains(strings.ToLower(e.Title), "sold out")
		out = append(out, e)
	}
	if len(out) == 0 {
		return nil, errors.New(w.Slug + ": repeater items had no readable dates (layout changed?)")
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

// WixEvents reads a page built with the Wix Events app. Its server-rendered
// "wix-warmup-data" holds the widget's events as JSON with exact start times
// (UTC) and, for most, the external ticket link. The widget shows the first
// page of events (Grand Social: 18, about five weeks); the rest load in the
// browser through Wix's private API, which Amárach does not call.
type WixEvents struct {
	Slug     string
	PageURL  string
	Category string
}

// NewGrandSocial reads The Grand Social (Liffey Street).
func NewGrandSocial() *WixEvents {
	return &WixEvents{Slug: "grand-social", PageURL: "https://www.thegrandsocial.ie/all-events"}
}

func (w *WixEvents) Venue() Venue {
	v := dirVenue(w.Slug)
	v.URL = w.PageURL
	return v
}

func (w *WixEvents) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	body, err := get(ctx, client, w.PageURL)
	if err != nil {
		return nil, err
	}
	return w.parse(body, now)
}

type wixEvent struct {
	Title      string `json:"title"`
	Slug       string `json:"slug"`
	Scheduling struct {
		Config struct {
			ScheduleTbd bool   `json:"scheduleTbd"`
			StartDate   string `json:"startDate"`
		} `json:"config"`
	} `json:"scheduling"`
	Registration struct {
		External struct {
			Registration string `json:"registration"`
		} `json:"external"`
	} `json:"registration"`
}

// findWixEvents walks the warmup data for lists named "events" whose items
// carry "scheduling": the Events widget, wherever the page put it.
func findWixEvents(v any, out *[]json.RawMessage) {
	switch t := v.(type) {
	case map[string]any:
		if list, ok := t["events"].([]any); ok && len(list) > 0 {
			if first, ok := list[0].(map[string]any); ok && first["scheduling"] != nil {
				for _, item := range list {
					b, _ := json.Marshal(item)
					*out = append(*out, b)
				}
				return
			}
		}
		for _, c := range t {
			findWixEvents(c, out)
		}
	case []any:
		for _, c := range t {
			findWixEvents(c, out)
		}
	}
}

func (w *WixEvents) parse(body []byte, now time.Time) ([]Event, error) {
	m := wixWarmupRe.FindSubmatch(body)
	if m == nil {
		return nil, errors.New(w.Slug + ": no wix-warmup-data on the page (layout changed?)")
	}
	var warm map[string]any
	if err := json.Unmarshal(m[1], &warm); err != nil {
		return nil, errors.New(w.Slug + ": wix-warmup-data: " + err.Error())
	}
	var raws []json.RawMessage
	findWixEvents(warm["appsWarmupData"], &raws)
	if len(raws) == 0 {
		return nil, errors.New(w.Slug + ": no Wix Events list in wix-warmup-data (layout changed?)")
	}
	today := StartOfDay(now)
	seen := map[string]bool{}
	var out []Event
	for _, raw := range raws {
		var we wixEvent
		if json.Unmarshal(raw, &we) != nil || we.Scheduling.Config.ScheduleTbd {
			continue
		}
		start, err := time.Parse(time.RFC3339, we.Scheduling.Config.StartDate)
		if err != nil {
			continue
		}
		e := Event{Venue: w.Venue(), Title: strings.TrimSpace(we.Title), Start: start.In(Dublin), Category: w.Category, URL: w.PageURL}
		if u := we.Registration.External.Registration; strings.HasPrefix(u, "http") {
			e.URL = u
		}
		if e.Title == "" || e.Start.Before(today) {
			continue
		}
		if id := EventID(e); !seen[id] {
			seen[id] = true
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		return nil, errors.New(w.Slug + ": Wix Events list had no upcoming events")
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}
