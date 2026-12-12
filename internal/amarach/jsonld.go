package amarach

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// JSONLDEvents reads schema.org Event objects from a page's
// <script type="application/ld+json"> blocks, wherever they sit (a bare
// Event, a list, an @graph or an ItemList). Reusable for any site that
// publishes them; check the dates are current first (some sites leave
// years-old markup in place).
type JSONLDEvents struct {
	Slug, PageURL, Category string
}

// NewIndex reads INDEX (Middle Abbey Street), a club; its homepage lists
// every upcoming night as JSON-LD.
func NewIndex() *JSONLDEvents {
	return &JSONLDEvents{Slug: "index-dublin", PageURL: "https://www.indexdublin.com/", Category: "Club"}
}

func (s *JSONLDEvents) Venue() Venue {
	v := dirVenue(s.Slug)
	v.URL = s.PageURL
	return v
}

var ldScriptRe = regexp.MustCompile(`(?s)<script[^>]*application/ld\+json[^>]*>(.*?)</script>`)

func (s *JSONLDEvents) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	body, err := get(ctx, client, s.PageURL)
	if err != nil {
		return nil, err
	}
	return s.parse(body, now)
}

func ldTypeIsEvent(t any) bool {
	switch v := t.(type) {
	case string:
		return strings.HasSuffix(v, "Event")
	case []any:
		for _, x := range v {
			if ldTypeIsEvent(x) {
				return true
			}
		}
	}
	return false
}

func ldWalk(o any, out *[]map[string]any) {
	switch v := o.(type) {
	case map[string]any:
		if ldTypeIsEvent(v["@type"]) {
			*out = append(*out, v)
		}
		for _, x := range v {
			ldWalk(x, out)
		}
	case []any:
		for _, x := range v {
			ldWalk(x, out)
		}
	}
}

func ldString(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(html.UnescapeString(s))
}

func (s *JSONLDEvents) parse(body []byte, now time.Time) ([]Event, error) {
	var objs []map[string]any
	for _, m := range ldScriptRe.FindAllSubmatch(body, -1) {
		var o any
		if json.Unmarshal(m[1], &o) == nil {
			ldWalk(o, &objs)
		}
	}
	if len(objs) == 0 {
		return nil, errors.New(s.Slug + ": no JSON-LD events on the page (layout changed?)")
	}
	today := StartOfDay(now)
	var out []Event
	for _, o := range objs {
		if strings.Contains(ldString(o["eventStatus"]), "Cancelled") {
			continue
		}
		raw := ldString(o["startDate"])
		e := Event{Venue: s.Venue(), Title: ldString(o["name"]), URL: ldString(o["url"]), Category: s.Category}
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			e.Start = t.In(Dublin)
		} else if t, err := time.ParseInLocation("2006-01-02T15:04", raw, Dublin); err == nil {
			e.Start = t
		} else if t, err := time.ParseInLocation("2006-01-02", raw, Dublin); err == nil {
			e.Start, e.AllDay = t, true
		} else {
			continue
		}
		if e.Title == "" || e.Start.Before(today) {
			continue
		}
		if e.URL == "" {
			e.URL = s.PageURL
		}
		if offers, ok := o["offers"].(map[string]any); ok && strings.Contains(ldString(offers["availability"]), "SoldOut") {
			e.SoldOut = true
		}
		out = append(out, e)
	}
	return out, nil
}
