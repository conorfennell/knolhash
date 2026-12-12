package amarach

import (
	"context"
	"errors"
	"html"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Leinster reads Leinster Rugby's men's fixture list and keeps home games.
// The list holds each fixture's id, kick-off (unix seconds) and teams but
// not the ground, so each home game's match page is read for its
// "venue_vocab" label. Games at the Laya Arena (the RDS Arena) stay under
// this source's own venue, pinned there; games at the Aviva or Croke Park
// are filed under those venues. Anything else (a one-off ground) is skipped.
type Leinster struct{}

func NewLeinster() *Leinster { return &Leinster{} }

func (s *Leinster) Venue() Venue {
	v := dirVenue("leinster-rugby")
	v.URL = "https://www.leinsterrugby.ie/fixture/list/37"
	return v
}

var (
	lrFixtureRe = regexp.MustCompile(`data-fixture-id="(\d+)"[^>]*data-start-time="(\d+)"`)
	lrTitleRe   = regexp.MustCompile(`visually-hidden">\s*([^<]+?)\s*<`)
	lrCompRe    = regexp.MustCompile(`__date">([^<]+)<`)
	lrVenueRe   = regexp.MustCompile(`venue_vocab":\[\{"entityId":"\d+","label":"([^"]+)"`)
)

type lrFixture struct {
	id, comp string
	ev       Event
}

func (s *Leinster) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	body, err := get(ctx, client, "https://www.leinsterrugby.ie/fixture/list/37")
	if err != nil {
		return nil, err
	}
	fx, err := s.parseList(body, now)
	if err != nil {
		return nil, err
	}
	var out []Event
	for _, f := range fx {
		page, err := get(ctx, client, "https://www.leinsterrugby.ie/fixture/view/"+f.id)
		if err != nil {
			continue
		}
		if e, ok := s.placed(f.ev, page); ok {
			out = append(out, e)
		}
	}
	return out, nil
}

// parseList returns upcoming home fixtures (Leinster named first).
func (s *Leinster) parseList(body []byte, now time.Time) ([]lrFixture, error) {
	page := string(body)
	ms := lrFixtureRe.FindAllStringSubmatchIndex(page, -1)
	if len(ms) == 0 {
		return nil, errors.New("leinster-rugby: no fixtures on the list (layout changed?)")
	}
	today := StartOfDay(now)
	seen := map[string]bool{}
	var out []lrFixture
	for _, m := range ms {
		id, ts := page[m[2]:m[3]], page[m[4]:m[5]]
		if seen[id] {
			continue
		}
		seen[id] = true
		end := m[1] + 5000
		if end > len(page) {
			end = len(page)
		}
		blk := page[m[1]:end]
		tm := lrTitleRe.FindStringSubmatch(blk)
		sec, err := strconv.ParseInt(ts, 10, 64)
		if tm == nil || err != nil {
			continue
		}
		title := strings.Join(strings.Fields(strings.ReplaceAll(html.UnescapeString(tm[1]), "vs", " v ")), " ")
		start := time.Unix(sec, 0).In(Dublin)
		if !strings.HasPrefix(title, "Leinster") || start.Before(today) {
			continue
		}
		comp := ""
		if cm := lrCompRe.FindStringSubmatch(blk); cm != nil {
			comp = strings.TrimSpace(html.UnescapeString(cm[1]))
		}
		out = append(out, lrFixture{id: id, comp: comp, ev: Event{Venue: s.Venue(), Title: title, Start: start,
			URL: "https://www.leinsterrugby.ie/fixture/view/" + id, Category: "Rugby", Subtitle: comp}})
	}
	return out, nil
}

// placed files a home game under its ground, from the match page.
func (s *Leinster) placed(e Event, page []byte) (Event, bool) {
	m := lrVenueRe.FindSubmatch(page)
	if m == nil {
		return e, false
	}
	switch g := strings.ToLower(string(m[1])); {
	case strings.Contains(g, "laya") || strings.Contains(g, "rds"):
		return e, true
	case strings.Contains(g, "aviva"):
		e.Venue = dirVenue("aviva-stadium")
		return e, true
	case strings.Contains(g, "croke"):
		e.Venue = dirVenue("croke-park")
		return e, true
	}
	return e, false
}
