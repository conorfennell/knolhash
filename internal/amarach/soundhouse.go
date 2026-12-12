package amarach

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// SoundHouse (Eden Quay). Its events page fills itself from an admin-ajax
// call that answers us 403, so we read the homepage's upcoming carousel
// (titles cut short, no times) for event links, then each event page for
// its full title and "20 Dec Sun 20:00 – 23:00" line. Event pages also list
// "more events", which widens the net; MaxPages caps the requests.
type SoundHouse struct{ MaxPages int }

func NewSoundHouse() *SoundHouse { return &SoundHouse{MaxPages: 30} }

func (s *SoundHouse) Venue() Venue {
	v := dirVenue("sound-house")
	v.URL = "https://thesoundhouse.ie/events/"
	return v
}

var shTimesRe = regexp.MustCompile(`(\d{1,2})\s+([A-Za-z]{3})\s+[A-Za-z]{3}\s+(\d{1,2}:\d{2})`)

func shLinks(doc *node, seen map[string]bool, queue []string) []string {
	for _, a := range all(doc, "a") {
		u := attr(a, "href")
		if strings.HasPrefix(u, "https://thesoundhouse.ie/tc-events/") && !seen[u] {
			seen[u] = true
			queue = append(queue, u)
		}
	}
	return queue
}

func (s *SoundHouse) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	body, err := get(ctx, client, "https://thesoundhouse.ie/")
	if err != nil {
		return nil, err
	}
	doc, err := parseHTML(body)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	queue := shLinks(doc, seen, nil)
	if len(queue) == 0 {
		return nil, errors.New("sound-house: no event links on the homepage (layout changed?)")
	}
	var out []Event
	for i := 0; i < len(queue) && i < s.MaxPages; i++ {
		b, err := get(ctx, client, queue[i])
		if err != nil {
			continue
		}
		d, err := parseHTML(b)
		if err != nil {
			continue
		}
		if e, ok := s.parseEvent(d, queue[i], now); ok {
			out = append(out, e)
		}
		queue = shLinks(d, seen, queue)
	}
	if len(out) == 0 {
		return nil, errors.New("sound-house: no dated events on the event pages (layout changed?)")
	}
	return out, nil
}

func (s *SoundHouse) parseEvent(doc *node, url string, now time.Time) (Event, bool) {
	title := firstText(doc, "h1")
	m := shTimesRe.FindStringSubmatch(firstText(doc, ".event-times"))
	if title == "" || m == nil {
		return Event{}, false
	}
	mon, ok := shopMonths[strings.ToLower(m[2])]
	if !ok {
		return Event{}, false
	}
	day, _ := strconv.Atoi(m[1])
	today := StartOfDay(now)
	start := yearless(today, mon, day)
	if start.Before(today) {
		return Event{}, false
	}
	if h, mi, ok := ParseClock(m[3]); ok {
		start = start.Add(time.Duration(h)*time.Hour + time.Duration(mi)*time.Minute)
	}
	return Event{Venue: s.Venue(), Title: title, Start: start, URL: url}, true
}
