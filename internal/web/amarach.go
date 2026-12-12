package web

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/conorfennell/knolhash/internal/amarach"
)

// SetAmarach attaches the events cache behind /amarach.
func (s *Server) SetAmarach(c *amarach.Cache) { s.amarach = c }

// newWindow is how long an event counts as "new" for the badge on the main page.
const newWindow = 7 * 24 * time.Hour

type amarachView struct {
	Mode     string // "all", "week", "day" (since yesterday) or "issue" (one day's additions)
	Heading  string
	Intro    string
	Days     []amarach.Day
	Sources  []amarachSourceView
	Total    int
	Venues   int
	Now      time.Time
	Commit   string
	Building bool // nothing to show yet and no source has answered (just after first deploy)
	History  bool // "new" pages available
	NewSince time.Time
	Prev     string // issue mode: previous day, YYYY-MM-DD
	Next     string // issue mode: next day, "" if it would be today or later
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
		v := s.amarachBase(now, "all")
		v.Heading = "What's on around Dublin"
		v.Intro = "Straight from the venues' own listings."
		v.NewSince = now.Add(-newWindow)
		s.fillDays(&v, s.amarach.Upcoming(now), now)
		s.renderAmarach(w, v)
	}
}

// handleGetAmarachNew serves /amarach/new: events added since last week
// (default), since yesterday (?since=day), or on one day (?day=2026-12-12).
func (s *Server) handleGetAmarachNew() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.amarachReady(w) {
			return
		}
		now := time.Now().In(amarach.Dublin)
		today := amarach.StartOfDay(now)
		var v amarachView
		var from, to time.Time

		if day := r.URL.Query().Get("day"); day != "" {
			d, err := time.ParseInLocation("2006-01-02", day, amarach.Dublin)
			if err != nil || d.After(today) {
				http.Error(w, "day must be YYYY-MM-DD, not in the future", http.StatusBadRequest)
				return
			}
			v = s.amarachBase(now, "issue")
			from, to = d, d.AddDate(0, 0, 1)
			v.Heading = "New on " + d.Format("Monday 2 January")
			v.Intro = "Events that appeared in the venues' listings that day."
			v.Prev = d.AddDate(0, 0, -1).Format("2006-01-02")
			if to.Before(today) {
				v.Next = to.Format("2006-01-02")
			}
		} else if r.URL.Query().Get("since") == "day" {
			v = s.amarachBase(now, "day")
			from, to = today.AddDate(0, 0, -1), now.Add(time.Minute)
			v.Heading = "New since yesterday"
			v.Intro = "Events that appeared in the venues' listings since the start of yesterday."
		} else {
			v = s.amarachBase(now, "week")
			from, to = today.AddDate(0, 0, -7), now.Add(time.Minute)
			v.Heading = "New this week"
			v.Intro = "Events that appeared in the venues' listings in the last 7 days."
		}

		events, err := s.amarach.Added(from, to, now)
		if err != nil {
			slog.Error("amarach: new events", "error", err)
			http.Error(w, "could not load new events", http.StatusInternalServerError)
			return
		}
		v.NewSince = from
		s.fillDays(&v, events, now)
		v.Building = false // an empty "new" list is a real answer
		s.renderAmarach(w, v)
	}
}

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
			Links: []atomLink{{Rel: "self", Href: base + "/amarach/daily.xml"}, {Rel: "alternate", Href: base + "/amarach/new"}},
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

func (s *Server) amarachReady(w http.ResponseWriter) bool {
	if s.amarach == nil {
		http.Error(w, "events guide not running", http.StatusServiceUnavailable)
		return false
	}
	return true
}

func (s *Server) amarachBase(now time.Time, mode string) amarachView {
	v := amarachView{Mode: mode, Now: now, Commit: shortCommit(s.commit), History: s.amarach.HasHistory(), Building: true}
	for _, st := range s.amarach.Status() {
		sv := amarachSourceView{SourceStatus: st, State: "waiting"}
		switch {
		case st.Err != "":
			sv.State = "broken"
		case !st.LastOK.IsZero():
			sv.State = "ok"
		}
		if !st.LastTry.IsZero() {
			v.Building = false
			sv.Ago = ago(now.Sub(st.LastTry))
		}
		v.Sources = append(v.Sources, sv)
	}
	return v
}

func (s *Server) fillDays(v *amarachView, events []amarach.Event, now time.Time) {
	v.Days = amarach.GroupByDay(events, now)
	v.Total = len(events)
	venues := map[string]bool{}
	for _, e := range events {
		venues[e.Venue.Slug] = true
	}
	v.Venues = len(venues)
	if v.Total > 0 {
		v.Building = false
	}
}

func (s *Server) renderAmarach(w http.ResponseWriter, v amarachView) {
	var buf bytes.Buffer
	if err := s.templates.ExecuteTemplate(&buf, "amarach", v); err != nil {
		slog.Error("amarach: render", "error", err)
		http.Error(w, "render failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	cache := "public, max-age=300"
	for _, src := range v.Sources {
		if src.State == "waiting" {
			cache = "no-store" // don't let a half-loaded page be cached after a deploy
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
	default:
		return strconv.Itoa(int(d.Hours())) + "h ago"
	}
}
