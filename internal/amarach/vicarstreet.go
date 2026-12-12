package amarach

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// VicarStreet reads the venue's "all shows" listing, which marks every show up
// as schema.org MusicEvent microdata. ?limit=0 returns every show on one page.
type VicarStreet struct{ PageURL string }

func NewVicarStreet() *VicarStreet {
	return &VicarStreet{PageURL: "https://www.vicarstreet.com/all-shows-at-vicar-street.html?limit=0"}
}

func (v *VicarStreet) Venue() Venue {
	ve := dirVenue("vicar-street")
	ve.URL = "https://www.vicarstreet.com/all-shows-at-vicar-street.html"
	return ve
}

func (v *VicarStreet) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	body, err := get(ctx, client, v.PageURL)
	if err != nil {
		return nil, err
	}
	return v.parse(body, now)
}

func (v *VicarStreet) parse(body []byte, now time.Time) ([]Event, error) {
	doc, err := parseHTML(body)
	if err != nil {
		return nil, err
	}
	base, _ := url.Parse(v.PageURL)
	var out []Event
	found := 0
	for _, item := range all(doc, "div") {
		if !strings.HasSuffix(attr(item, "itemtype"), "Event") {
			continue
		}
		found++
		var name, start, page string
		for _, n := range all(item, "") {
			switch attr(n, "itemprop") {
			case "name":
				if name == "" && ancestorItem(n) == item {
					name = text(n)
				}
			case "startDate":
				start = attr(n, "content")
			case "url":
				if page == "" {
					page = attr(n, "href")
				}
			}
		}
		t, err := time.ParseInLocation("2006-01-02T15:04", start, Dublin)
		if err != nil || name == "" || t.Before(now) {
			continue
		}
		link := href(item, "ticketmaster.")
		if link == "" && page != "" {
			if u, err := base.Parse(page); err == nil {
				link = u.String()
			}
		}
		info := text(item)
		out = append(out, Event{
			Venue:   v.Venue(),
			Title:   strings.TrimSpace(name),
			Start:   t,
			SoldOut: strings.Contains(info, "Sold Out"),
			URL:     link,
		})
	}
	if found == 0 {
		return nil, errors.New("vicar street: no schema.org events on the page (layout changed?)")
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

// ancestorItem is the nearest enclosing itemscope element of n.
func ancestorItem(n *node) *node {
	for p := n.Parent; p != nil; p = p.Parent {
		for _, a := range p.Attr {
			if a.Key == "itemscope" {
				return p
			}
		}
	}
	return nil
}
