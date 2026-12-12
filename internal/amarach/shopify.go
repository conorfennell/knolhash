package amarach

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ShopifyShows reads a box office that is a Shopify shop, where each show
// date is a product titled like "Friday Night Live - Friday, 15th January 2027".
// Shopify's public /products.json lists every product; anything without a
// full date (gift cards, pizza, deals) or with a past date is skipped.
type ShopifyShows struct {
	Slug     string
	Base     string // shop origin, e.g. https://laughterlounge.com
	Category string
}

// NewLaughterLounge reads the Laughter Lounge comedy club (Eden Quay).
func NewLaughterLounge() *ShopifyShows {
	return &ShopifyShows{Slug: "laughter-lounge", Base: "https://laughterlounge.com", Category: "Comedy"}
}

func (s *ShopifyShows) Venue() Venue {
	v := dirVenue(s.Slug)
	v.URL = s.Base
	return v
}

func (s *ShopifyShows) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	body, err := get(ctx, client, s.Base+"/products.json?limit=250")
	if err != nil {
		return nil, err
	}
	return s.parse(body, now)
}

var (
	// "15th January 2027", "10th Dec 2026"; the year is required, as old
	// products without one linger in the shop.
	shopDateRe = regexp.MustCompile(`(?i)\b(\d{1,2})(?:st|nd|rd|th)?\s+(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\.?,?\s+(20\d\d)\b`)
	// "Showtime: 8:30pm", "Show starts at 8pm"; doors times are ignored.
	shopShowRe = regexp.MustCompile(`(?i)show\s*(?:time|starts?)?(?:\s+at)?\s*:?\s*(\d{1,2}(?:[:.]\d{2})?\s*[ap]\.?m)`)
	shopTagRe  = regexp.MustCompile(`<[^>]+>`)
	shopMonths = map[string]time.Month{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}
)

type shopProduct struct {
	Title    string `json:"title"`
	Handle   string `json:"handle"`
	Body     string `json:"body_html"`
	Variants []struct {
		Price     string `json:"price"`
		Available bool   `json:"available"`
	} `json:"variants"`
}

func (s *ShopifyShows) parse(body []byte, now time.Time) ([]Event, error) {
	var feed struct {
		Products []shopProduct `json:"products"`
	}
	if err := json.Unmarshal(body, &feed); err != nil {
		return nil, errors.New(s.Slug + ": products.json: " + err.Error())
	}
	if len(feed.Products) == 0 {
		return nil, errors.New(s.Slug + ": no products (layout changed?)")
	}
	today := StartOfDay(now)
	byKey := map[string]int{}
	var out []Event
	for _, p := range feed.Products {
		m := shopDateRe.FindStringSubmatch(p.Title)
		if m == nil || len(p.Variants) == 0 {
			continue
		}
		day, _ := strconv.Atoi(m[1])
		year, _ := strconv.Atoi(m[3])
		e := Event{Venue: s.Venue(), Category: s.Category, URL: s.Base + "/products/" + p.Handle,
			Start: time.Date(year, shopMonths[strings.ToLower(m[2][:3])], day, 0, 0, 0, 0, Dublin), AllDay: true}
		if e.Start.Day() != day || e.Start.Before(today) {
			continue
		}
		text := strings.ReplaceAll(html.UnescapeString(shopTagRe.ReplaceAllString(p.Body, " ")), "\u00a0", " ")
		if sm := shopShowRe.FindStringSubmatch(text); sm != nil {
			if h, mi, ok := ParseClock(strings.ReplaceAll(sm[1], ".m", "m")); ok {
				e.Start = e.Start.Add(time.Duration(h)*time.Hour + time.Duration(mi)*time.Minute)
				e.AllDay = false
			}
		}
		// The show's name is the part before the date: "Xmas Party Ticket - Friday, ..." -> "Xmas Party".
		name := p.Title
		if i := strings.LastIndex(name[:strings.Index(name, m[0])], " - "); i > 0 {
			name = name[:i]
		}
		name = strings.NewReplacer(`"`, "", "“", "", "”", "").Replace(name)
		name = strings.TrimSuffix(strings.Join(strings.Fields(name), " "), " Ticket")
		e.Title = name
		low, avail := -1.0, false
		for _, v := range p.Variants {
			if f, err := strconv.ParseFloat(v.Price, 64); err == nil && f > 0 && (low < 0 || f < low) {
				low = f
			}
			avail = avail || v.Available
		}
		e.SoldOut = !avail
		if low > 0 {
			e.Price = "€" + strings.TrimSuffix(strconv.FormatFloat(low, 'f', 2, 64), ".00")
		}
		// Two products for one night (ticket only, ticket with food) are one event.
		key := e.Start.Format("2006-01-02") + "|" + strings.ToLower(e.Title)
		if i, ok := byKey[key]; ok {
			o := &out[i]
			o.SoldOut = o.SoldOut && e.SoldOut
			if e.Price != "" && (o.Price == "" || low < priceValue(o.Price)) {
				o.Price, o.URL = e.Price, e.URL
			}
			continue
		}
		byKey[key] = len(out)
		out = append(out, e)
	}
	if len(out) == 0 {
		return nil, errors.New(s.Slug + ": no dated upcoming shows in products.json")
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

func priceValue(p string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimPrefix(p, "€"), 64)
	return f
}
