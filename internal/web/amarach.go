package web

import (
	"bytes"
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

// SetAmarach attaches the events cache behind /amarach.
func (s *Server) SetAmarach(c *amarach.Cache) { s.amarach = c }

// newWindow is how long an event counts as "new" for the badge on the main page.
const newWindow = 7 * 24 * time.Hour

// Groups of venue kinds for the filter chips. As venues are added, a new kind
// just needs a line here.
var amarachGroups = []struct {
	Key, Label string
	Kinds      []string
}{
	// Arenas (3Arena, the National Stadium) are mostly concerts: their sport is
	// caught by event category and title words (see amarach_group.go).
	{"music", "Music", []string{"music", "arena"}},
	{"stage", "Stage & comedy", []string{"theatre", "comedy", "arts_centre"}},
	{"sport", "Sport", []string{"stadium", "sport"}},
	{"faith", "Churches & faith", []string{"church", "mosque"}},
	{"culture", "Museums, film & more", []string{"museum", "heritage", "cinema", "conference", "social_club"}},
}

func groupOf(kind string) string {
	for _, g := range amarachGroups {
		for _, k := range g.Kinds {
			if k == kind {
				return g.Key
			}
		}
	}
	return "culture"
}

// amarachPage is shared by every Amárach page: header, tabs and footer.
type amarachPage struct {
	Tab     string // "on", "new", "venues", "map"
	Heading string
	Intro   string
	Commit  string
	History bool
	Now     time.Time
}

type amarachView struct {
	amarachPage
	Mode      string // list mode: "all", "hour", "day", "week" or "issue"
	Days      []amarachDay
	Sources   []amarachSourceView
	Total     int
	Venues    int
	Building  bool // nothing to show yet and no source has answered (just after first deploy)
	NewSince  time.Time
	Prev      string    // issue mode: previous day, YYYY-MM-DD
	Next      string    // issue mode: next day, "" if it would be today or later
	NextCheck time.Time // when the venues are next read (soonest), for empty states

	// Filters (main page only)
	When, Group, Venue string
	Query              string // search text
	WhenParam          string // "when" as given in the URL ("" = the default), kept by the search form
	GroupName          string // the group filter in words, for the headline ("Music")
	Since, Day         string // the New page window, kept by its venue menu
	After              string // the New page: unix time of the user's last visit, "" if not given
	Custom             string // the New page: a personal feed's filter in words, "" for the chips' own filters
	FeedQuery          string // the filter as URL parameters, for the feed and calendar links
	WhenChips          []amarachChip
	GroupChips         []amarachChip
	VenueName          string
	MapURL             string        // the map with the same time and type filters
	VenueOptions       []amarachChip // venue dropdown: every venue with upcoming events, A–Z
	Hidden             int           // upcoming events outside the time window

	// Paging (main page): long listings come a few hundred rows at a time.
	Strip     []amarachDay // every day in the listing, for the jump strip
	From      string       // first day shown, YYYY-MM-DD ("" = from the start)
	MoreURL   string       // the next page, "" if this is the last
	MoreFrom  time.Time    // first day of the next page
	MoreCount int          // events on later pages
}

// pageRows is roughly how many rows one page of the listing holds.
const pageRows = 300

// pageDays keeps the days from `from` on, up to about pageRows rows (always
// at least one day), and notes where the next page starts.
func pageDays(v *amarachView, from string) {
	v.Strip = v.Days
	start := 0
	for from != "" && start < len(v.Days) && v.Days[start].Date.Format("2006-01-02") < from {
		start++
	}
	end, rows := start, 0
	for end < len(v.Days) && (end == start || rows+len(v.Days[end].Rows) <= pageRows) {
		rows += len(v.Days[end].Rows) + len(v.Days[end].Running)
		end++
	}
	if end < len(v.Days) {
		v.MoreFrom = v.Days[end].Date
		for _, d := range v.Days[end:] {
			v.MoreCount += d.Count
		}
	}
	v.Days = v.Days[start:end]
}

type amarachChip struct {
	Label, Href string
	Key         string // group key, for the category dot
	Count       int
	On          bool
}

type amarachSourceView struct {
	amarach.SourceStatus
	State string // "ok", "broken", "waiting"
	Ago   string // "3h ago"
}

func (s *Server) handleGetAmarach() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/amarach" {
			http.NotFound(w, r)
			return
		}
		if !s.amarachReady(w) {
			return
		}
		now := time.Now().In(amarach.Dublin)
		q := r.URL.Query()
		v := s.amarachBase(now, "on", "all")
		v.Heading = "What's on around Dublin"
		v.Intro = "Straight from the venues' own listings."
		v.NewSince = now.Add(-newWindow)
		v.When, v.Group, v.Venue = q.Get("when"), q.Get("group"), q.Get("venue")
		v.Query = strings.TrimSpace(q.Get("q"))
		v.WhenParam = v.When
		if v.Venue != "" {
			v.Group = "" // a venue is more specific than a group, and its chips are hidden
		}
		if v.When == "" {
			v.When = "all" // the default: everything coming up
		}
		needle := strings.ToLower(v.Query)

		all := s.amarach.Upcoming(now)
		// Venue and group filters first, then count what each time window holds.
		var scoped []amarach.Event
		for _, e := range all {
			if v.Venue != "" && e.Venue.Slug != v.Venue {
				continue
			}
			if v.Group != "" && eventGroup(e) != v.Group {
				continue
			}
			if needle != "" && !strings.Contains(strings.ToLower(e.Title+" "+e.Subtitle+" "+e.Venue.Name+" "+e.Room+" "+e.Category), needle) {
				continue
			}
			scoped = append(scoped, e)
		}
		v.GroupName = amarachGroupNames[v.Group]
		if v.Venue != "" {
			for _, d := range amarach.Directory() {
				if d.Slug == v.Venue {
					v.VenueName = d.Name
				}
			}
		}
		windows := []struct{ key, label string }{{"today", "Today"}, {"weekend", "This weekend"}, {"2w", "Next 2 weeks"}, {"month", "Next month"}, {"all", "Everything"}}
		var shown []amarach.Event
		for _, wnd := range windows {
			from, to := window(wnd.key, now)
			n := 0
			for _, e := range scoped {
				if overlaps(e, from, to) {
					if !e.Regular {
						n++
					}
					if wnd.key == v.When {
						shown = append(shown, e)
					}
				}
			}
			v.WhenChips = append(v.WhenChips, amarachChip{Label: wnd.label, Count: n, On: wnd.key == v.When,
				Href: amarachURL(wnd.key, v.Group, v.Venue, v.Query)})
		}
		v.Hidden = 0
		for _, e := range scoped {
			if !e.Regular {
				v.Hidden++
			}
		}
		for _, e := range shown {
			if !e.Regular {
				v.Hidden--
			}
		}

		// Group chips count within the chosen time window (ignoring the group filter itself).
		from, to := window(v.When, now)
		counts := map[string]int{}
		total := 0
		for _, e := range all {
			matches := needle == "" || strings.Contains(strings.ToLower(e.Title+" "+e.Subtitle+" "+e.Venue.Name+" "+e.Room+" "+e.Category), needle)
			if matches && !e.Regular && (v.Venue == "" || e.Venue.Slug == v.Venue) && overlaps(e, from, to) {
				counts[eventGroup(e)]++
				total++
			}
		}
		v.GroupChips = append(v.GroupChips, amarachChip{Label: "All", Count: total, On: v.Group == "", Href: amarachURL(v.When, "", v.Venue, v.Query)})
		for _, g := range amarachGroups {
			if counts[g.Key] == 0 && v.Group != g.Key {
				continue
			}
			v.GroupChips = append(v.GroupChips, amarachChip{Label: g.Label, Key: g.Key, Count: counts[g.Key], On: v.Group == g.Key, Href: amarachURL(v.When, g.Key, v.Venue, v.Query)})
		}

		// Venue menu: every venue, counted in the chosen window (and search), so
		// its numbers match what picking it shows.
		perVenue := map[string]int{}
		names := map[string]string{}
		for _, e := range all {
			names[e.Venue.Slug] = e.Venue.Name
			matches := needle == "" || strings.Contains(strings.ToLower(e.Title+" "+e.Subtitle+" "+e.Venue.Name+" "+e.Room+" "+e.Category), needle)
			if !e.Regular && matches && overlaps(e, from, to) {
				perVenue[e.Venue.Slug]++
			} else if _, ok := perVenue[e.Venue.Slug]; !ok {
				perVenue[e.Venue.Slug] = 0
			}
		}
		for slug, n := range perVenue {
			v.VenueOptions = append(v.VenueOptions, amarachChip{Label: names[slug], Href: slug, Count: n, On: slug == v.Venue})
		}
		sort.Slice(v.VenueOptions, func(i, j int) bool {
			return strings.TrimPrefix(v.VenueOptions[i].Label, "The ") < strings.TrimPrefix(v.VenueOptions[j].Label, "The ")
		})

		mq := url.Values{}
		switch v.When {
		case "today", "weekend", "month":
			mq.Set("when", v.When)
		case "all":
			mq.Set("when", "month")
		}
		if v.Group != "" {
			mq.Set("group", v.Group)
		}
		v.MapURL = "/amarach/map"
		if len(mq) > 0 {
			v.MapURL += "?" + mq.Encode()
		}

		s.fillDays(&v, shown, now)
		if len(all) > 0 {
			v.Building = false
		}
		if from := q.Get("from"); len(from) == 10 {
			v.From = from
		}
		pageDays(&v, v.From)
		if !v.MoreFrom.IsZero() {
			v.MoreURL = amarachURL(v.When, v.Group, v.Venue, v.Query)
			sep := "?"
			if strings.Contains(v.MoreURL, "?") {
				sep = "&"
			}
			v.MoreURL += sep + "from=" + v.MoreFrom.Format("2006-01-02")
		}
		s.renderAmarach(w, "amarach", v, v.Sources)
	}
}

// window returns the [from, to) span for a "when" filter.
func window(key string, now time.Time) (time.Time, time.Time) {
	today := amarach.StartOfDay(now)
	switch key {
	case "today":
		return today, today.AddDate(0, 0, 1)
	case "weekend":
		// Friday to Sunday; during the weekend, from today.
		var fri time.Time
		switch wd := int(today.Weekday()); wd { // Sunday = 0
		case 0:
			fri = today.AddDate(0, 0, -2)
		case 6:
			fri = today.AddDate(0, 0, -1)
		default:
			fri = today.AddDate(0, 0, 5-wd)
		}
		from := fri
		if from.Before(today) {
			from = today
		}
		return from, fri.AddDate(0, 0, 3)
	case "month":
		return today, today.AddDate(0, 1, 0)
	case "all":
		return today, today.AddDate(10, 0, 0)
	default: // "2w"
		return today, today.AddDate(0, 0, 14)
	}
}

// overlaps reports whether an event (or run) touches [from, to).
func overlaps(e amarach.Event, from, to time.Time) bool {
	last := e.Start
	if !e.Until.IsZero() {
		last = e.Until.Add(24*time.Hour - time.Second)
	}
	return e.Start.Before(to) && !last.Before(from)
}

// amarachGroupNames are the groups in words, for headlines ("Music in Dublin").
var amarachGroupNames = map[string]string{"music": "Music", "stage": "Stage & comedy", "sport": "Sport",
	"faith": "Churches & faith", "culture": "Museums & film"}

// amarachNewURL links to the New page with its filters.
func amarachNewURL(since, day, group, venue string) string {
	q := url.Values{}
	if day != "" {
		q.Set("day", day)
	} else if since != "" {
		q.Set("since", since)
	}
	if group != "" {
		q.Set("group", group)
	}
	if venue != "" {
		q.Set("venue", venue)
	}
	if len(q) == 0 {
		return "/amarach/new"
	}
	return "/amarach/new?" + q.Encode()
}

func amarachURL(when, group, venue string, query ...string) string {
	q := url.Values{}
	if len(query) > 0 && query[0] != "" {
		q.Set("q", query[0])
	}
	if when != "" && when != "all" {
		q.Set("when", when)
	}
	if group != "" {
		q.Set("group", group)
	}
	if venue != "" {
		q.Set("venue", venue)
	}
	if len(q) == 0 {
		return "/amarach"
	}
	return "/amarach?" + q.Encode()
}

// handleGetAmarachNew serves /amarach/new: events added in the last 7 days
// (default), since yesterday (?since=day), in the last hour (?since=hour), or
// on one day (?day=2026-12-12).
func (s *Server) handleGetAmarachNew() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.amarachReady(w) {
			return
		}
		now := time.Now().In(amarach.Dublin)
		today := amarach.StartOfDay(now)
		var v amarachView
		var from, to time.Time

		if after := parseAfter(r.URL.Query().Get("after"), now); !after.IsZero() {
			v = s.amarachBase(now, "new", "after")
			from, to = after, now.Add(time.Minute)
			v.Heading = "New since your last visit"
			v.Intro = "Announced since " + after.Format("Monday 2 January, 15:04") + "."
			v.After = r.URL.Query().Get("after")
		} else if day := r.URL.Query().Get("day"); day != "" {
			d, err := time.ParseInLocation("2006-01-02", day, amarach.Dublin)
			if err != nil || d.After(today) {
				http.Error(w, "day must be YYYY-MM-DD, not in the future", http.StatusBadRequest)
				return
			}
			v = s.amarachBase(now, "new", "issue")
			from, to = d, d.AddDate(0, 0, 1)
			v.Heading = "New on " + d.Format("Monday 2 January")
			v.Intro = "Events that appeared in the venues' listings that day."
			v.Prev = d.AddDate(0, 0, -1).Format("2006-01-02")
			if to.Before(today) {
				v.Next = to.Format("2006-01-02")
			}
		} else {
			switch r.URL.Query().Get("since") {
			case "hour":
				v = s.amarachBase(now, "new", "hour")
				from = now.Add(-time.Hour)
				v.Heading = "New in the last hour"
			case "day":
				v = s.amarachBase(now, "new", "day")
				from = today.AddDate(0, 0, -1)
				v.Heading = "New since yesterday"
			default:
				v = s.amarachBase(now, "new", "week")
				from = today.AddDate(0, 0, -7)
				v.Heading = "New this week"
			}
			to = now.Add(time.Minute)
			v.Intro = "Events that have just appeared in the venues' listings."
		}

		events, err := s.amarach.Added(from, to, now)
		if err != nil {
			slog.Error("amarach: new events", "error", err)
			http.Error(w, "could not load new events", http.StatusInternalServerError)
			return
		}
		q := r.URL.Query()
		day, since := q.Get("day"), q.Get("since")
		f := parseFeedFilter(q)
		v.FeedQuery = f.Encode()
		inVenue := func(e amarach.Event) bool { return v.Venue == "" || e.Venue.Slug == v.Venue }
		inGroup := func(e amarach.Event) bool { return v.Group == "" || eventGroup(e) == v.Group }
		newURL := func(since, day, group, venue string) string { return amarachNewURL(since, day, group, venue) }
		if f.Simple() {
			v.Group, v.Venue = q.Get("group"), q.Get("venue")
			if !contains(f.Groups, v.Group) {
				v.Group = ""
			}
			if !contains(f.Venues, v.Venue) {
				v.Venue = ""
			}
			if v.Venue != "" {
				v.Group = "" // a venue is more specific than a group
			}
			v.GroupName = amarachGroupNames[v.Group]
		} else {
			// A personal feed: its filter decides, the chips only change the window.
			v.Custom = f.Describe()
			inVenue = f.match
			inGroup = func(amarach.Event) bool { return true }
			newURL = func(since, day, _, _ string) string {
				u := amarachNewURL(since, day, "", "")
				if strings.Contains(u, "?") {
					return u + "&" + v.FeedQuery
				}
				return u + "?" + v.FeedQuery
			}
		}

		// Since chips, counted with the venue and group filters on.
		if day == "" {
			for _, c := range []struct {
				key, label string
				from       time.Time
			}{
				{"hour", "Last hour", now.Add(-time.Hour)}, {"day", "Since yesterday", today.AddDate(0, 0, -1)}, {"", "This week", today.AddDate(0, 0, -7)},
			} {
				evs, err := s.amarach.Added(c.from, now.Add(time.Minute), now)
				n := 0
				for _, e := range evs {
					if err == nil && inVenue(e) && inGroup(e) {
						n++
					}
				}
				on := v.After == "" && (c.key == since || (c.key == "" && since != "hour" && since != "day"))
				v.WhenChips = append(v.WhenChips, amarachChip{Label: c.label, Count: n, On: on, Href: newURL(c.key, "", v.Group, v.Venue)})
			}
		}
		// Group chips (venue on, group ignored) and the venue menu (group ignored).
		counts, perVenue, names := map[string]int{}, map[string]int{}, map[string]string{}
		total := 0
		for _, e := range events {
			names[e.Venue.Slug] = e.Venue.Name
			perVenue[e.Venue.Slug]++
			if inVenue(e) && v.Custom == "" {
				counts[eventGroup(e)]++
				total++
			}
		}
		v.GroupChips = append(v.GroupChips, amarachChip{Label: "All", Count: total, On: v.Group == "", Href: amarachNewURL(since, day, "", v.Venue)})
		for _, g := range amarachGroups {
			if counts[g.Key] == 0 && v.Group != g.Key {
				continue
			}
			v.GroupChips = append(v.GroupChips, amarachChip{Label: g.Label, Key: g.Key, Count: counts[g.Key], On: v.Group == g.Key, Href: amarachNewURL(since, day, g.Key, v.Venue)})
		}
		if v.Venue != "" {
			if _, ok := names[v.Venue]; !ok { // keep the chosen venue in the menu even with nothing new
				for _, d := range amarach.Directory() {
					if d.Slug == v.Venue {
						names[d.Slug] = d.Name
						perVenue[d.Slug] = 0
					}
				}
			}
			v.VenueName = names[v.Venue]
		}
		for slug, n := range perVenue {
			v.VenueOptions = append(v.VenueOptions, amarachChip{Label: names[slug], Href: slug, Count: n, On: slug == v.Venue})
		}
		sort.Slice(v.VenueOptions, func(i, j int) bool {
			return strings.TrimPrefix(v.VenueOptions[i].Label, "The ") < strings.TrimPrefix(v.VenueOptions[j].Label, "The ")
		})
		v.Since, v.Day = since, day
		var shown []amarach.Event
		for _, e := range events {
			if inVenue(e) && inGroup(e) {
				shown = append(shown, e)
			}
		}
		events = shown

		v.NewSince = from
		s.fillDays(&v, events, now)
		v.Building = false // an empty "new" list is a real answer
		s.renderAmarach(w, "amarach", v, v.Sources)
	}
}

// ── Venues & health ─────────────────────────────────────────────────────

type amarachVenuesView struct {
	amarachPage
	Covered   []amarachVenueRow
	Uncovered []amarachTier
	Known     int
	Broken    int
	Upcoming  int
	Added     amarach.AddedCounts
}

type amarachVenueRow struct {
	amarach.DirEntry
	Status   amarachSourceView
	Upcoming int
	Next     *amarach.Event // next event starting today or later
	Running  int            // runs already on
	Added    amarach.AddedCounts
	LastOK   string // "3h ago", "" if never
}

type amarachTier struct {
	Tier, Label string
	Venues      []amarach.DirEntry
}

var tierLabels = map[string]string{
	"A": "Tier A · publishes a feed: next up",
	"B": "Tier B · listings in the page: a parser each",
	"C": "Tier C · loaded by JavaScript: need their data source",
	"D": "Tier D · posters or written schedules: need reading by hand or AI",
	"E": "Tier E · blocked us or the address is wrong: check by hand",
}

func (s *Server) handleGetAmarachVenues() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.amarachReady(w) {
			return
		}
		now := time.Now().In(amarach.Dublin)
		v := amarachVenuesView{amarachPage: s.amarachPageFor(now, "venues")}
		v.Heading = "Venues & coverage"
		v.Intro = "Which venues Amárach reads, when each was last checked, and what's still to do."

		upcoming := map[string][]amarach.Event{}
		for _, e := range s.amarach.Upcoming(now) {
			if !e.Regular {
				upcoming[e.Venue.Slug] = append(upcoming[e.Venue.Slug], e)
			}
		}
		added := s.amarach.AddedCounts(now)
		status := map[string]amarachSourceView{}
		for _, st := range s.sourceViews(now) {
			status[st.Venue.Slug] = st
		}
		tiers := map[string]*amarachTier{}
		for _, d := range amarach.Directory() {
			v.Known++
			st, covered := status[d.Slug]
			if !covered {
				t := tiers[d.Tier]
				if t == nil {
					t = &amarachTier{Tier: d.Tier, Label: tierLabels[d.Tier]}
					tiers[d.Tier] = t
				}
				t.Venues = append(t.Venues, d)
				continue
			}
			row := amarachVenueRow{DirEntry: d, Status: st, Upcoming: len(upcoming[d.Slug]), Added: added[d.Slug]}
			row.URL = st.Venue.URL
			today := amarach.StartOfDay(now)
			for i, e := range upcoming[d.Slug] {
				if !e.Start.Before(today) {
					row.Next = &upcoming[d.Slug][i]
					break
				}
				row.Running++
			}
			if !st.LastOK.IsZero() {
				row.LastOK = ago(now.Sub(st.LastOK))
			}
			if st.State == "broken" {
				v.Broken++
			}
			v.Upcoming += row.Upcoming
			v.Added.Hour += row.Added.Hour
			v.Added.Day += row.Added.Day
			v.Added.Week += row.Added.Week
			v.Covered = append(v.Covered, row)
		}
		sort.SliceStable(v.Covered, func(i, j int) bool {
			bi, bj := v.Covered[i].Status.State == "broken", v.Covered[j].Status.State == "broken"
			if bi != bj {
				return bi // problems first
			}
			return v.Covered[i].Name < v.Covered[j].Name
		})
		for _, t := range []string{"A", "B", "C", "D", "E"} {
			if tiers[t] != nil {
				v.Uncovered = append(v.Uncovered, *tiers[t])
			}
		}
		s.renderAmarach(w, "amarach_venues", v, nil)
	}
}

// ── Map ─────────────────────────────────────────────────────────────────

type amarachMapView struct {
	amarachPage
	Pins    template.JS // JSON: venues with their events for the next month
	Windows template.JS // JSON: {"today": ["2026-12-12", "2026-12-13"], ...}, [from, to) as dates
	Groups  template.JS // JSON: [{"key":"music","label":"Music"}, ...]
}

type amarachPin struct {
	Name     string          `json:"name"`
	Slug     string          `json:"slug"`
	District string          `json:"district"`
	Lat      float64         `json:"lat"`
	Lng      float64         `json:"lng"`
	Group    string          `json:"group"`
	Covered  bool            `json:"covered"`
	URL      string          `json:"url"`
	Events   []amarachPinEvt `json:"events,omitempty"`
	Regular  []string        `json:"regular,omitempty"` // "Mass: Monday to Friday 9:00"
}

// amarachPinEvt is one event, compact: dates as YYYY-MM-DD so the browser
// compares strings and never has to think about time zones.
type amarachPinEvt struct {
	Day     string `json:"d"`           // start day
	Time    string `json:"h,omitempty"` // "19:30"; empty for all-day
	Until   string `json:"u,omitempty"` // last day of a run
	Title   string `json:"t"`
	URL     string `json:"url,omitempty"`
	SoldOut bool   `json:"so,omitempty"`
	Cat     string `json:"c,omitempty"`
	Price   string `json:"p,omitempty"`
	Group   string `json:"g"` // the event's own group (music, stage...)
}

func (s *Server) handleGetAmarachMap() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.amarachReady(w) {
			return
		}
		now := time.Now().In(amarach.Dublin)
		v := amarachMapView{amarachPage: s.amarachPageFor(now, "map")}
		v.Heading = "Map"
		v.Intro = "What's on where. Pick a time, tap a venue."

		from, to := window("month", now)
		upcoming := map[string][]amarachPinEvt{}
		for _, e := range s.amarach.Upcoming(now) {
			if !overlaps(e, from, to) || e.Regular {
				continue
			}
			pe := amarachPinEvt{Day: e.Start.In(amarach.Dublin).Format("2006-01-02"), Title: niceTitle(e.Title), URL: e.URL,
				SoldOut: e.SoldOut, Cat: niceTitle(e.Category), Price: niceTitle(e.Price), Group: eventGroup(e)}
			if !e.AllDay {
				pe.Time = e.Start.In(amarach.Dublin).Format("15:04")
			}
			if !e.Until.IsZero() {
				pe.Until = e.Until.In(amarach.Dublin).Format("2006-01-02")
			}
			upcoming[e.Venue.Slug] = append(upcoming[e.Venue.Slug], pe)
		}
		covered := map[string]string{}
		for _, st := range s.amarach.Status() {
			covered[st.Venue.Slug] = st.Venue.URL
		}
		regular := map[string][]string{}
		for _, tt := range s.amarach.Timetables() {
			for _, l := range tt.Lines {
				regular[tt.Venue.Slug] = append(regular[tt.Venue.Slug], tt.Kind+": "+l.Days+" "+l.Times)
			}
		}
		var pins []amarachPin
		for _, d := range amarach.Directory() {
			u, ok := covered[d.Slug]
			if !ok || u == "" {
				u = d.URL
			}
			// A pin takes the colour of most of its events; with none, the venue's usual group.
			group := venueGroup(amarach.Venue{Slug: d.Slug, Kind: d.Kind})
			n := map[string]int{}
			for _, pe := range upcoming[d.Slug] {
				n[pe.Group]++
				if n[pe.Group] > n[group] {
					group = pe.Group
				}
			}
			pins = append(pins, amarachPin{Name: d.Name, Slug: d.Slug, District: d.District, Lat: d.Lat, Lng: d.Lng,
				Group: group, Covered: ok, URL: u, Events: upcoming[d.Slug], Regular: regular[d.Slug]})
		}
		b, _ := json.Marshal(pins)
		v.Pins = template.JS(b)

		windows := map[string][2]string{}
		day := func(t time.Time) string { return t.Format("2006-01-02") }
		for _, k := range []string{"today", "weekend", "2w", "month"} {
			f, t := window(k, now)
			windows[k] = [2]string{day(f), day(t)}
		}
		today := amarach.StartOfDay(now)
		windows["tomorrow"] = [2]string{day(today.AddDate(0, 0, 1)), day(today.AddDate(0, 0, 2))}
		b, _ = json.Marshal(windows)
		v.Windows = template.JS(b)

		type grp struct {
			Key   string `json:"key"`
			Label string `json:"label"`
		}
		var groups []grp
		for _, g := range amarachGroups {
			groups = append(groups, grp{g.Key, g.Label})
		}
		b, _ = json.Marshal(groups)
		v.Groups = template.JS(b)
		s.renderAmarach(w, "amarach_map", v, nil)
	}
}

// ── Daily newsletter feed ───────────────────────────────────────────────

// handleGetAmarachDaily serves /amarach/daily.xml: an Atom feed with one entry
// per complete day that added events (the daily newsletter). Today is left out
// until it is over, so an issue never changes after it is published.
func (s *Server) handleGetAmarachDaily() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.amarachReady(w) {
			return
		}
		now := time.Now().In(amarach.Dublin)
		today := amarach.StartOfDay(now)
		base := "https://" + r.Host
		if r.Host == "" || strings.HasPrefix(r.Host, "localhost") || strings.HasPrefix(r.Host, "127.") {
			base = "http://" + r.Host
		}

		feed := atomFeed{
			XMLNS: "http://www.w3.org/2005/Atom", ID: base + "/amarach/daily.xml",
			Title: "Amárach · new in Dublin today", Updated: today.Format(time.RFC3339),
			Links:  []atomLink{{Rel: "self", Href: base + "/amarach/daily.xml"}, {Rel: "alternate", Href: base + "/amarach/new"}},
			Author: atomPerson{Name: "Amárach"},
		}
		for i := 1; i <= 14; i++ {
			d := today.AddDate(0, 0, -i)
			events, err := s.amarach.Added(d, d.AddDate(0, 0, 1), now)
			if err != nil {
				slog.Error("amarach: daily feed", "error", err)
				http.Error(w, "could not build feed", http.StatusInternalServerError)
				return
			}
			if len(events) == 0 {
				continue
			}
			day := d.Format("2006-01-02")
			link := base + "/amarach/new?day=" + day
			feed.Entries = append(feed.Entries, atomEntry{
				ID:      "tag:knolhash.com,2026:amarach/daily/" + day,
				Title:   fmt.Sprintf("%s: %d new event%s", d.Format("Mon 2 Jan"), len(events), plural(len(events))),
				Updated: d.AddDate(0, 0, 1).Format(time.RFC3339),
				Links:   []atomLink{{Rel: "alternate", Href: link}},
				Content: atomContent{Type: "html", Body: digestHTML(events, link)},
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

// ── Shared ──────────────────────────────────────────────────────────────

func (s *Server) amarachReady(w http.ResponseWriter) bool {
	if s.amarach == nil {
		http.Error(w, "events guide not running", http.StatusServiceUnavailable)
		return false
	}
	return true
}

func (s *Server) amarachPageFor(now time.Time, tab string) amarachPage {
	return amarachPage{Tab: tab, Now: now, Commit: shortCommit(s.commit), History: s.amarach.HasHistory()}
}

func (s *Server) sourceViews(now time.Time) []amarachSourceView {
	var out []amarachSourceView
	for _, st := range s.amarach.Status() {
		sv := amarachSourceView{SourceStatus: st, State: "waiting"}
		switch {
		case st.Err != "":
			sv.State = "broken"
		case !st.LastOK.IsZero():
			sv.State = "ok"
		}
		if !st.LastTry.IsZero() {
			sv.Ago = ago(now.Sub(st.LastTry))
		}
		out = append(out, sv)
	}
	return out
}

func (s *Server) amarachBase(now time.Time, tab, mode string) amarachView {
	v := amarachView{amarachPage: s.amarachPageFor(now, tab), Mode: mode, Building: true}
	v.Sources = s.sourceViews(now)
	for _, sv := range v.Sources {
		if sv.Ago != "" {
			v.Building = false
		}
		if !sv.LastTry.IsZero() {
			if next := sv.LastTry.Add(amarach.RefreshInterval); v.NextCheck.IsZero() || next.Before(v.NextCheck) {
				v.NextCheck = next
			}
		}
	}
	return v
}

func (s *Server) fillDays(v *amarachView, events []amarach.Event, now time.Time) {
	v.Days = buildDays(events, now, true)
	v.Total = 0
	venues := map[string]bool{}
	for _, e := range events {
		if e.Regular {
			continue
		}
		v.Total++
		venues[e.Venue.Slug] = true
	}
	v.Venues = len(venues)
	if len(events) > 0 {
		v.Building = false
	}
}

// renderAmarach executes an Amárach template. A page rendered while any source is
// still on its first fetch is marked no-store so it isn't cached half-loaded.
func (s *Server) renderAmarach(w http.ResponseWriter, name string, data any, sources []amarachSourceView) {
	var buf bytes.Buffer
	if err := s.templates.ExecuteTemplate(&buf, name, data); err != nil {
		slog.Error("amarach: render", "template", name, "error", err)
		http.Error(w, "render failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	cache := "no-cache" // always check: a new deploy or refresh shows at once
	if sources == nil && s.amarach != nil {
		sources = s.sourceViews(time.Now())
	}
	for _, src := range sources {
		if src.State == "waiting" {
			cache = "no-store"
		}
	}
	w.Header().Set("Cache-Control", cache)
	buf.WriteTo(w)
}

// digestHTML is one newsletter issue: the day's new events as a simple list
// that renders in feed readers and email clients.
func digestHTML(events []amarach.Event, link string) string {
	var b strings.Builder
	b.WriteString("<ul>")
	for _, e := range events {
		when := e.Start.Format("Mon 2 Jan 15:04")
		if e.AllDay {
			when = e.Start.Format("Mon 2 Jan")
		}
		if !e.Until.IsZero() {
			when += " – " + e.Until.Format("Mon 2 Jan")
		}
		title := template.HTMLEscapeString(e.Title)
		if e.URL != "" {
			title = `<a href="` + template.HTMLEscapeString(e.URL) + `">` + title + `</a>`
		}
		where := e.Venue.Name
		if e.Room != "" {
			where += " · " + e.Room
		}
		fmt.Fprintf(&b, "<li><strong>%s</strong>: %s<br><small>%s", when, title, template.HTMLEscapeString(where))
		if e.Subtitle != "" {
			fmt.Fprintf(&b, " · %s", template.HTMLEscapeString(e.Subtitle))
		}
		if e.SoldOut {
			b.WriteString(" · sold out")
		} else if e.Price != "" {
			fmt.Fprintf(&b, " · %s", template.HTMLEscapeString(e.Price))
		}
		b.WriteString("</small></li>")
	}
	fmt.Fprintf(&b, `</ul><p><a href="%s">See them on Amárach</a></p>`, template.HTMLEscapeString(link))
	return b.String()
}

type atomFeed struct {
	XMLName xml.Name    `xml:"feed"`
	XMLNS   string      `xml:"xmlns,attr"`
	ID      string      `xml:"id"`
	Title   string      `xml:"title"`
	Updated string      `xml:"updated"`
	Links   []atomLink  `xml:"link"`
	Author  atomPerson  `xml:"author"`
	Entries []atomEntry `xml:"entry"`
}

type atomLink struct {
	Rel  string `xml:"rel,attr"`
	Href string `xml:"href,attr"`
}

type atomPerson struct {
	Name string `xml:"name"`
}

type atomEntry struct {
	ID      string      `xml:"id"`
	Title   string      `xml:"title"`
	Updated string      `xml:"updated"`
	Links   []atomLink  `xml:"link"`
	Content atomContent `xml:"content"`
}

type atomContent struct {
	Type string `xml:"type,attr"`
	Body string `xml:",chardata"`
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + "m ago"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d.Hours())) + "h ago"
	default:
		return strconv.Itoa(int(d.Hours()/24)) + " days ago"
	}
}

// ── Regulars ────────────────────────────────────────────────────────────

type amarachRegularsView struct {
	amarachPage
	Timetables []amarachTimetableView
}

type amarachTimetableView struct {
	amarach.Timetable
	Group   string
	Checked string // "2h ago"
	Status  amarachSourceView
}

// handleGetAmarachRegulars serves /amarach/regulars: masses, Friday prayers
// and opening hours, as weekly timetables.
func (s *Server) handleGetAmarachRegulars() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.amarachReady(w) {
			return
		}
		now := time.Now().In(amarach.Dublin)
		v := amarachRegularsView{amarachPage: s.amarachPageFor(now, "regulars")}
		v.Heading = "Regulars"
		v.Intro = "Masses, Friday prayers and opening hours: the things that happen every week, read from each place's own website. They also show as a short Regulars line under each day on What's on."
		status := map[string]amarachSourceView{}
		for _, st := range s.sourceViews(now) {
			status[st.Venue.Slug] = st
		}
		for _, tt := range s.amarach.Timetables() {
			tv := amarachTimetableView{Timetable: tt, Group: venueGroup(tt.Venue), Status: status[tt.Venue.Slug]}
			if !tt.Checked.IsZero() {
				tv.Checked = ago(now.Sub(tt.Checked))
			}
			v.Timetables = append(v.Timetables, tv)
		}
		s.renderAmarach(w, "amarach_regulars", v, nil)
	}
}
