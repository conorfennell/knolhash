package web

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/conorfennell/knolhash/internal/amarach"
)

// ── Personal feeds ──────────────────────────────────────────────────────
//
// A feed is a filter written in the URL, so it needs no account and the same
// link works on the New page, in a feed reader (feed.xml) and as a calendar
// subscription (feed.ics). "Near me" is a list of venues the browser picked
// from the user's position: the position itself never reaches the server.

// feedFilter is what someone follows. Each part narrows the feed (AND); the
// values inside a part are alternatives (OR).
type feedFilter struct {
	Groups []string // group=music,stage
	Venues []string // venue=whelans,vicar-street
	Words  []string // q=kneecap,fontaines: any of them, in title, venue, room or category
	Big    bool     // size=big: the big rooms (arenas, stadiums, big theatres)
}

// feedWindow is how far back a feed reaches: older additions drop off.
const feedWindow = 30 * 24 * time.Hour

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parseFeedFilter(q url.Values) feedFilter {
	var f feedFilter
	// Lists come either comma-separated (group=music,stage, as feed links write
	// them) or repeated (group=music&group=stage, as a plain form sends them).
	joined := url.Values{}
	for k, vs := range q {
		joined.Set(k, strings.Join(vs, ","))
	}
	q = joined
	seen := map[string]bool{}
	for _, g := range splitList(q.Get("group")) {
		if _, ok := amarachGroupNames[g]; ok && !seen["g"+g] {
			seen["g"+g] = true
			f.Groups = append(f.Groups, g)
		}
	}
	// Venues are kept even if unknown (a venue may leave the directory): an
	// unknown one matches nothing rather than widening the feed to everything.
	for _, v := range splitList(q.Get("venue")) {
		if slugLike(v) && !seen["v"+v] {
			seen["v"+v] = true
			f.Venues = append(f.Venues, v)
		}
	}
	for _, w := range splitList(q.Get("q")) {
		if w = strings.ToLower(w); !seen["w"+w] {
			seen["w"+w] = true
			f.Words = append(f.Words, w)
		}
	}
	f.Big = strings.Contains(","+q.Get("size")+",", ",big,")
	return f
}

// Simple reports whether the filter fits the page's own chips and menu: at
// most one group or one venue, nothing else.
func (f feedFilter) Simple() bool {
	return len(f.Groups) <= 1 && len(f.Venues) <= 1 && len(f.Words) == 0 && !f.Big
}

func (f feedFilter) Empty() bool {
	return len(f.Groups) == 0 && len(f.Venues) == 0 && len(f.Words) == 0 && !f.Big
}

var bigVenues = func() map[string]bool {
	m := map[string]bool{}
	for _, d := range amarach.Directory() {
		if d.Size == "big" || d.Size == "large" {
			m[d.Slug] = true
		}
	}
	return m
}()

func (f feedFilter) match(e amarach.Event) bool {
	if e.Regular {
		return false
	}
	if f.Big && !bigVenues[e.Venue.Slug] {
		return false
	}
	if len(f.Venues) > 0 && !contains(f.Venues, e.Venue.Slug) {
		return false
	}
	if len(f.Groups) > 0 && !contains(f.Groups, eventGroup(e)) {
		return false
	}
	if len(f.Words) > 0 {
		hay := strings.ToLower(e.Title + " " + e.Subtitle + " " + e.Venue.Name + " " + e.Room + " " + e.Category)
		hit := false
		for _, w := range f.Words {
			if strings.Contains(hay, w) {
				hit = true
				break
			}
		}
		if !hit {
			return false
		}
	}
	return true
}

func slugLike(s string) bool {
	if len(s) == 0 || len(s) > 60 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Values is the filter as URL parameters (commas left readable).
func (f feedFilter) Encode() string {
	var parts []string
	add := func(k string, vs []string) {
		if len(vs) > 0 {
			esc := make([]string, len(vs))
			for i, v := range vs {
				esc[i] = url.QueryEscape(v)
			}
			parts = append(parts, k+"="+strings.Join(esc, ","))
		}
	}
	add("group", f.Groups)
	add("venue", f.Venues)
	add("q", f.Words)
	if f.Big {
		parts = append(parts, "size=big")
	}
	return strings.Join(parts, "&")
}

// Describe says what the feed follows, in words: "Music · 3 venues · “kneecap”".
func (f feedFilter) Describe() string {
	var parts []string
	if f.Big {
		parts = append(parts, "Big venues")
	}
	var gs []string
	for _, g := range f.Groups {
		gs = append(gs, amarachGroupNames[g])
	}
	if len(gs) > 0 {
		parts = append(parts, strings.Join(gs, ", "))
	}
	switch n := len(f.Venues); {
	case n == 1:
		parts = append(parts, venueName(f.Venues[0]))
	case n > 1 && n <= 3:
		var ns []string
		for _, v := range f.Venues {
			ns = append(ns, venueName(v))
		}
		parts = append(parts, strings.Join(ns, ", "))
	case n > 3:
		parts = append(parts, strconv.Itoa(n)+" venues")
	}
	if len(f.Words) > 0 {
		parts = append(parts, "“"+strings.Join(f.Words, "”, “")+"”")
	}
	if len(parts) == 0 {
		return "Everything"
	}
	return strings.Join(parts, " · ")
}

func venueName(slug string) string {
	for _, d := range amarach.Directory() {
		if d.Slug == slug {
			return d.Name
		}
	}
	return slug
}

// feedAdded returns the matching events first seen in [from, now], newest first.
func (s *Server) feedAdded(f feedFilter, from, now time.Time) ([]amarach.Event, error) {
	evs, err := s.amarach.Added(from, now.Add(time.Minute), now)
	if err != nil {
		return nil, err
	}
	var out []amarach.Event
	for _, e := range evs {
		if f.match(e) {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].FirstSeen.After(out[j].FirstSeen) })
	return out, nil
}

func baseURL(r *http.Request) string {
	if r.Host == "" || strings.HasPrefix(r.Host, "localhost") || strings.HasPrefix(r.Host, "127.") {
		return "http://" + r.Host
	}
	return "https://" + r.Host
}

func withQuery(path, q string) string {
	if q == "" {
		return path
	}
	return path + "?" + q
}

// handleGetAmarachFeed serves /amarach/feed.xml?<filter>: an Atom feed with
// one entry per newly announced event that matches, newest first.
func (s *Server) handleGetAmarachFeed() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.amarachReady(w) {
			return
		}
		now := time.Now().In(amarach.Dublin)
		f := parseFeedFilter(r.URL.Query())
		evs, err := s.feedAdded(f, now.Add(-feedWindow), now)
		if err != nil {
			slog.Error("amarach: feed", "error", err)
			http.Error(w, "could not build feed", http.StatusInternalServerError)
			return
		}
		if len(evs) > 100 {
			evs = evs[:100]
		}
		base := baseURL(r)
		self := base + withQuery("/amarach/feed.xml", f.Encode())
		updated := now
		if len(evs) > 0 {
			updated = evs[0].FirstSeen
		}
		feed := atomFeed{
			XMLNS: "http://www.w3.org/2005/Atom", ID: self,
			Title:   "Amárach · just announced: " + f.Describe(),
			Updated: updated.Format(time.RFC3339),
			Links:   []atomLink{{Rel: "self", Href: self}, {Rel: "alternate", Href: base + withQuery("/amarach/new", f.Encode())}},
			Author:  atomPerson{Name: "Amárach"},
		}
		for _, e := range evs {
			link := e.URL
			if link == "" {
				link = base + "/amarach?venue=" + url.QueryEscape(e.Venue.Slug)
			}
			feed.Entries = append(feed.Entries, atomEntry{
				ID:      "tag:knolhash.com,2026:amarach/event/" + amarach.EventID(e),
				Title:   niceTitle(e.Title) + " · " + e.Venue.Name + ", " + whenText(e),
				Updated: e.FirstSeen.Format(time.RFC3339),
				Links:   []atomLink{{Rel: "alternate", Href: link}},
				Content: atomContent{Type: "html", Body: eventHTML(e, base)},
			})
		}
		w.Header().Set("Content-Type", "application/atom+xml; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=900")
		w.Write([]byte(xml.Header))
		enc := xml.NewEncoder(w)
		enc.Indent("", "  ")
		if err := enc.Encode(feed); err != nil {
			slog.Error("amarach: encode feed", "error", err)
		}
	}
}

// whenText is an event's date in words: "Fri 5 Mar 20:00", "Fri 5 Mar – Sun 7 Mar".
func whenText(e amarach.Event) string {
	when := e.Start.In(amarach.Dublin).Format("Mon 2 Jan 15:04")
	if e.AllDay {
		when = e.Start.In(amarach.Dublin).Format("Mon 2 Jan")
	}
	if !e.Until.IsZero() {
		when = e.Start.In(amarach.Dublin).Format("Mon 2 Jan") + " – " + e.Until.In(amarach.Dublin).Format("Mon 2 Jan")
	}
	return when
}

func eventHTML(e amarach.Event, base string) string {
	h := template.HTMLEscapeString
	var b strings.Builder
	fmt.Fprintf(&b, "<p><strong>%s</strong><br>%s", h(whenText(e)), h(e.Venue.Name))
	if e.Room != "" {
		fmt.Fprintf(&b, " · %s", h(e.Room))
	}
	if e.Venue.District != "" {
		fmt.Fprintf(&b, " · %s", h(e.Venue.District))
	}
	b.WriteString("</p>")
	if e.Subtitle != "" {
		fmt.Fprintf(&b, "<p>%s</p>", h(e.Subtitle))
	}
	var meta []string
	if e.Category != "" {
		meta = append(meta, h(niceTitle(e.Category)))
	}
	if e.SoldOut {
		meta = append(meta, "sold out")
	} else if e.Price != "" {
		meta = append(meta, h(niceTitle(e.Price)))
	}
	if len(meta) > 0 {
		fmt.Fprintf(&b, "<p>%s</p>", strings.Join(meta, " · "))
	}
	if e.URL != "" {
		fmt.Fprintf(&b, `<p><a href="%s">Tickets and details at %s</a></p>`, h(e.URL), h(e.Venue.Name))
	}
	fmt.Fprintf(&b, `<p><small>Announced %s · <a href="%s/amarach/event.ics?id=%s">add to calendar</a></small></p>`,
		h(e.FirstSeen.In(amarach.Dublin).Format("Mon 2 Jan 15:04")), h(base), amarach.EventID(e))
	return b.String()
}

// handleGetAmarachFeedICS serves /amarach/feed.ics?<filter>: every upcoming
// event that matches, as a calendar to subscribe to.
func (s *Server) handleGetAmarachFeedICS() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.amarachReady(w) {
			return
		}
		now := time.Now().In(amarach.Dublin)
		f := parseFeedFilter(r.URL.Query())
		var b strings.Builder
		b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//knolhash//amarach//EN\r\nCALSCALE:GREGORIAN\r\n")
		b.WriteString("X-WR-CALNAME:" + icsEscape("Amárach: "+f.Describe()) + "\r\n")
		b.WriteString("X-WR-TIMEZONE:Europe/Dublin\r\nREFRESH-INTERVAL;VALUE=DURATION:PT6H\r\nX-PUBLISHED-TTL:PT6H\r\n")
		n := 0
		for _, e := range s.amarach.Upcoming(now) {
			if !f.match(e) {
				continue
			}
			if n++; n > 1000 {
				break
			}
			writeFeedVEvent(&b, e, now)
		}
		b.WriteString("END:VCALENDAR\r\n")
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=900")
		fmt.Fprint(w, b.String())
	}
}

// longRun is how long an all-day run can be before a calendar shows only its
// opening: months-long exhibitions would otherwise bar every week.
const longRun = 4 * 24 * time.Hour

// writeFeedVEvent writes an event for a subscribed calendar, where it sits
// among the user's own: the venue goes in the title, and a long run is one
// "Opens:" entry on its first day (left out once it has opened).
func writeFeedVEvent(b *strings.Builder, e amarach.Event, now time.Time) {
	summary := niceTitle(e.Title) + " · " + e.Venue.Name
	if !e.Until.IsZero() && e.Until.Sub(e.Start) > longRun {
		if e.Start.Before(amarach.StartOfDay(now)) {
			return
		}
		summary = "Opens: " + summary
		e.Until = time.Time{} // the opening day only
	}
	writeVEvent(b, e, now, summary)
}

// handleGetAmarachNewCount serves /amarach/new.json?after=<unix>&<filter>:
// how many matching events were announced since then, for the "new since
// your last visit" banner.
func (s *Server) handleGetAmarachNewCount() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.amarachReady(w) {
			return
		}
		now := time.Now().In(amarach.Dublin)
		from := parseAfter(r.URL.Query().Get("after"), now)
		if from.IsZero() {
			http.Error(w, "after must be a unix time", http.StatusBadRequest)
			return
		}
		evs, err := s.feedAdded(parseFeedFilter(r.URL.Query()), from, now)
		if err != nil {
			http.Error(w, "could not count", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(map[string]any{"count": len(evs), "since": from.Format(time.RFC3339)})
	}
}

// parseAfter reads a unix time, clamped to the feed window; zero if invalid.
func parseAfter(s string, now time.Time) time.Time {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return time.Time{}
	}
	t := time.Unix(n, 0).In(amarach.Dublin)
	if oldest := now.Add(-feedWindow); t.Before(oldest) {
		t = oldest
	}
	if t.After(now) {
		t = now
	}
	return t
}

// ── Follow page ─────────────────────────────────────────────────────────

type amarachFollowView struct {
	amarachPage
	Suggested []amarachSuggestion
	Groups    []amarachChip   // On = in the filter being edited
	Venues    []amarachFollowVenue
	Current   feedFilter // the filter being edited (from the URL)
	Words     string     // its keywords, comma-separated, for the text box
}

type amarachFollowVenue struct {
	Slug, Name, District, Group string
	Lat, Lng                    float64
	On                          bool
}

type amarachSuggestion struct {
	Key, Name, Blurb string
	Query            string // the filter as URL parameters
	Week             int    // matching events announced in the last 7 days
	Latest           []amarach.Event
	Accent           string // group colour for the card, "" = brand blue
}

// suggestedFeeds are the ready-made feeds on the Follow page.
var suggestedFeeds = []struct{ Key, Name, Blurb, Query string }{
	{"all", "Everything new", "Every event as it's announced, at every venue Amárach reads.", ""},
	{"gigs", "New gigs", "Concerts and club nights, from 3Arena down to Whelan's back room.", "group=music"},
	{"stage", "Comedy & theatre", "Stand-up, plays, panto, musicals and talks on stage.", "group=stage"},
	{"big", "Big announcements", "Only the big rooms: 3Arena, the Aviva, Croke Park, 3Olympia, Vicar Street, the NCH, Bord Gáis and more.", "size=big"},
	{"family", "Family & kids", "Shows and workshops for children, pantos and family days.", "q=family,kids,children,panto,pantomime,workshop"},
	{"sport", "Sport", "Fixtures at the stadiums, racing at Leopardstown, boxing and more.", "group=sport"},
	{"culture", "Exhibitions & film", "New exhibitions, screenings and talks at the galleries, museums and IFI.", "group=culture"},
}

func (s *Server) handleGetAmarachFollow() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.amarachReady(w) {
			return
		}
		now := time.Now().In(amarach.Dublin)
		v := amarachFollowView{amarachPage: s.amarachPageFor(now, "follow")}
		v.Heading = "Follow"
		v.Intro = "Hear about new shows the moment venues announce them. Pick a feed, or make your own from the kinds of things, venues, acts or part of town you care about."

		week, err := s.amarach.Added(now.Add(-7*24*time.Hour), now.Add(time.Minute), now)
		if err != nil {
			slog.Error("amarach: follow", "error", err)
		}
		sort.SliceStable(week, func(i, j int) bool { return week[i].FirstSeen.After(week[j].FirstSeen) })
		for _, sf := range suggestedFeeds {
			q, _ := url.ParseQuery(sf.Query)
			f := parseFeedFilter(q)
			sg := amarachSuggestion{Key: sf.Key, Name: sf.Name, Blurb: sf.Blurb, Query: f.Encode(),
				Accent: map[string]string{"gigs": "music", "stage": "stage", "sport": "sport", "culture": "culture", "family": "faith"}[sf.Key]}
			for _, e := range week {
				if f.match(e) {
					sg.Week++
					if len(sg.Latest) < 3 {
						sg.Latest = append(sg.Latest, e)
					}
				}
			}
			v.Suggested = append(v.Suggested, sg)
		}

		v.Current = parseFeedFilter(r.URL.Query())
		v.Words = strings.Join(v.Current.Words, ", ")
		for _, g := range amarachGroups {
			v.Groups = append(v.Groups, amarachChip{Label: g.Label, Key: g.Key, On: contains(v.Current.Groups, g.Key)})
		}
		covered := map[string]bool{}
		for _, st := range s.amarach.Status() {
			covered[st.Venue.Slug] = true
		}
		for _, d := range amarach.Directory() {
			if covered[d.Slug] {
				v.Venues = append(v.Venues, amarachFollowVenue{Slug: d.Slug, Name: d.Name, District: d.District, Lat: d.Lat, Lng: d.Lng,
					Group: venueGroup(amarach.Venue{Slug: d.Slug, Kind: d.Kind}), On: contains(v.Current.Venues, d.Slug)})
			}
		}
		sort.Slice(v.Venues, func(i, j int) bool {
			return strings.TrimPrefix(v.Venues[i].Name, "The ") < strings.TrimPrefix(v.Venues[j].Name, "The ")
		})
		s.renderAmarach(w, "amarach_follow", v, nil)
	}
}
