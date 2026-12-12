package web

import (
	"bytes"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/conorfennell/knolhash/internal/amarach"
)

// SetAmarach attaches the events cache behind /amarach.
func (s *Server) SetAmarach(c *amarach.Cache) { s.amarach = c }

type amarachView struct {
	Days     []amarach.Day
	Sources  []amarachSourceView
	Total    int
	Venues   int
	Now      time.Time
	Commit   string
	Building bool // no source has answered yet (just after a deploy)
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
		if s.amarach == nil {
			http.Error(w, "events guide not running", http.StatusServiceUnavailable)
			return
		}
		now := time.Now().In(amarach.Dublin)
		events := s.amarach.Upcoming(now)

		v := amarachView{Days: amarach.GroupByDay(events, now), Total: len(events), Now: now, Commit: s.commit, Building: true}
		venues := map[string]bool{}
		for _, e := range events {
			venues[e.Venue.Slug] = true
		}
		v.Venues = len(venues)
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

		var buf bytes.Buffer
		if err := s.templates.ExecuteTemplate(&buf, "amarach", v); err != nil {
			slog.Error("amarach: render", "error", err)
			http.Error(w, "render failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=300")
		buf.WriteTo(w)
	}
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
