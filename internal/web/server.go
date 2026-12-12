package web

import (
	"bytes"
	"database/sql"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/conorfennell/knolhash/internal/amarach"
	"github.com/conorfennell/knolhash/internal/fpl"
	"github.com/conorfennell/knolhash/internal/fsrs"
	"github.com/conorfennell/knolhash/internal/storage"
	"github.com/conorfennell/knolhash/internal/sync"
	"github.com/conorfennell/knolhash/internal/worldcup"
	"github.com/yuin/goldmark"
)

//go:embed all:static
var staticFiles embed.FS

//go:embed all:templates
var templateFiles embed.FS

// Server holds the dependencies for the HTTP server.
type Server struct {
	db            *storage.DB
	router        *http.ServeMux
	fsrs          *fsrs.Params
	templates     *template.Template
	markdown      goldmark.Markdown
	worldcupCache *worldcup.Cache
	liveCache     *worldcup.LiveCache
	fplCache      *fpl.Cache
	fplLive       *fpl.LiveCache
	fplHistory    *fpl.HistoryCache
	amarach       *amarach.Cache // nil until SetAmarach; /amarach answers 503 until then
	commit        string
	buildDate     string
}

// NewServer creates and configures a new server.
func NewServer(db *storage.DB, wc *worldcup.Cache, lc *worldcup.LiveCache, fc *fpl.Cache, fl *fpl.LiveCache, fh *fpl.HistoryCache, commit, buildDate string) *Server {
	md := goldmark.New(
		goldmark.WithExtensions(),
	)

	funcMap := template.FuncMap{
		"markdown": func(source string) template.HTML {
			var buf bytes.Buffer
			if err := md.Convert([]byte(source), &buf); err != nil {
				return template.HTML("<p>Error rendering markdown</p>")
			}
			return template.HTML(buf.String())
		},
		"add1": func(i int) int { return i + 1 },
		// Amárach
		"groupOf":       groupOf,
		"eventGroup":    eventGroup,
		"amarachURL":    amarachURL,
		"amarachNewURL": amarachNewURL,
		"withQ":         withQuery, // path + "?" + an already-encoded query
		"nice":          niceTitle,
		"today":         func() time.Time { return time.Now().In(amarach.Dublin) },
		"isNew": func(e amarach.Event) bool {
			return !e.FirstSeen.IsZero() && time.Since(e.FirstSeen) < newWindow
		},
		"flagEmoji": func(team string) string {
			return worldcup.TeamFlags[team]
		},
		"teamClass": func(state worldcup.TeamState) string {
			if state.FinalPlace > 0 || state.GroupPosition == 4 {
				return "eliminated"
			}
			switch state.GroupPosition {
			case 1:
				return "pos-1"
			case 2:
				return "pos-2"
			case 3:
				return "pos-3"
			}
			return ""
		},
		"entrySlug": func(name string) string {
			return strings.ToLower(strings.ReplaceAll(name, " ", "-"))
		},
		"isLive": func(m worldcup.Match, lives []worldcup.LiveMatch) bool {
			// Trust the live feed first — Wikipedia can mark a match as played mid-game.
			for _, lm := range lives {
				if lm.HomeTeam == m.HomeTeam && lm.AwayTeam == m.AwayTeam {
					return true
				}
			}
			if m.KickOff.IsZero() || m.Played {
				return false
			}
			now := time.Now().UTC()
			return now.After(m.KickOff) && now.Before(m.KickOff.Add(2*time.Hour))
		},
		"liveScore": func(m worldcup.Match, lives []worldcup.LiveMatch) string {
			for _, lm := range lives {
				if lm.HomeTeam == m.HomeTeam && lm.AwayTeam == m.AwayTeam {
					return fmt.Sprintf("%d–%d", lm.HomeScore, lm.AwayScore)
				}
			}
			return ""
		},
		"liveMinute": func(m worldcup.Match, lives []worldcup.LiveMatch) string {
			for _, lm := range lives {
				if lm.HomeTeam == m.HomeTeam && lm.AwayTeam == m.AwayTeam {
					if lm.Status == "PAUSED" {
						return "HT"
					}
					if lm.Minute > 0 {
						return fmt.Sprintf("%d'", lm.Minute)
					}
				}
			}
			return ""
		},
		"liveCards": func(m worldcup.Match, lives []worldcup.LiveMatch, side string) template.HTML {
			for _, lm := range lives {
				if lm.HomeTeam == m.HomeTeam && lm.AwayTeam == m.AwayTeam {
					var yellow, red int
					if side == "home" {
						yellow, red = lm.HomeYellow, lm.HomeRed
					} else {
						yellow, red = lm.AwayYellow, lm.AwayRed
					}
					var s string
					for i := 0; i < yellow; i++ {
						s += `<span style="display:inline-block;width:0.55em;height:0.75em;background:#f5c518;border-radius:1px;margin:0 1px;vertical-align:middle"></span>`
					}
					for i := 0; i < red; i++ {
						s += `<span style="display:inline-block;width:0.55em;height:0.75em;background:#dc2626;border-radius:1px;margin:0 1px;vertical-align:middle"></span>`
					}
					return template.HTML(s)
				}
			}
			return ""
		},
		"isEntryTeam": func(teamName string, entry worldcup.Entry) bool {
			for _, t := range entry.Teams {
				if t == teamName {
					return true
				}
			}
			return false
		},
		"flagClass": func(state worldcup.TeamState) string {
			if state.FinalPlace > 0 && !state.Provisional {
				return "flag-eliminated"
			}
			return ""
		},
		// fplCell packs a matchup player (or side) with its column and mode
		// for the cell templates.
		"fplCell": func(v any, a ...any) map[string]any {
			out := map[string]any{"P": v, "S": v}
			if len(a) >= 1 {
				if side, ok := a[0].(string); ok {
					out["Side"] = side
				}
			}
			if len(a) >= 2 {
				out["Mode"] = a[1]
			}
			if len(a) >= 3 {
				out["Captain"] = a[2]
			}
			return out
		},
		"fplKitSprite": fplKitSprite,
		"fplKit":       fplKitIcon,
		"fplAbs": func(n int) int {
			if n < 0 {
				return -n
			}
			return n
		},
		"irishTime": func(t time.Time) string {
			if t.IsZero() {
				return ""
			}
			loc, err := time.LoadLocation("Europe/Dublin")
			if err != nil {
				return t.UTC().Format("02 Jan 15:04")
			}
			return t.In(loc).Format("Mon 02 Jan 15:04")
		},
		"matchEntries": func(m worldcup.Match, entries []worldcup.Entry) template.HTML {
			var parts []string
			seen := make(map[string]bool)
			for _, e := range entries {
				for _, t := range e.Teams {
					if (t == m.HomeTeam || t == m.AwayTeam) && !seen[e.Name] {
						slug := strings.ToLower(strings.ReplaceAll(e.Name, " ", "-"))
						parts = append(parts, `<a href="/worldcup/entry/`+slug+`" style="color:inherit">`+template.HTMLEscapeString(e.Name)+`</a>`)
						seen[e.Name] = true
						break
					}
				}
			}
			return template.HTML(strings.Join(parts, " · "))
		},
		"homeMatchEntries": func(m worldcup.Match, entries []worldcup.Entry, icons map[string]string, classes map[string]string, live map[string]bool) template.HTML {
			var parts []string
			seen := make(map[string]bool)
			for _, e := range entries {
				for _, t := range e.Teams {
					if t == m.HomeTeam && !seen[e.Name] {
						slug := strings.ToLower(strings.ReplaceAll(e.Name, " ", "-"))
						cls := classes[e.Name]
						if live[e.Name] {
							cls = "entry-live"
						}
						parts = append(parts, `<a href="/worldcup/entry/`+slug+`" class="`+cls+`" style="color:inherit">`+template.HTMLEscapeString(e.Name)+icons[e.Name]+`</a>`)
						seen[e.Name] = true
						break
					}
				}
			}
			return template.HTML(strings.Join(parts, " · "))
		},
		"awayMatchEntries": func(m worldcup.Match, entries []worldcup.Entry, icons map[string]string, classes map[string]string, live map[string]bool) template.HTML {
			var parts []string
			seen := make(map[string]bool)
			for _, e := range entries {
				for _, t := range e.Teams {
					if t == m.AwayTeam && !seen[e.Name] {
						slug := strings.ToLower(strings.ReplaceAll(e.Name, " ", "-"))
						cls := classes[e.Name]
						if live[e.Name] {
							cls = "entry-live"
						}
						parts = append(parts, `<a href="/worldcup/entry/`+slug+`" class="`+cls+`" style="color:inherit">`+template.HTMLEscapeString(e.Name)+icons[e.Name]+`</a>`)
						seen[e.Name] = true
						break
					}
				}
			}
			return template.HTML(strings.Join(parts, " · "))
		},
		"historyJSON": func(h []worldcup.MatchSnapshot) template.JS {
			if len(h) == 0 {
				return template.JS("[]")
			}
			b, err := json.Marshal(h)
			if err != nil {
				return template.JS("[]")
			}
			return template.JS(b)
		},
		"entryNamesJSON": func(names []string) template.JS {
			b, _ := json.Marshal(names)
			return template.JS(b)
		},
		"urlDomain": func(u string) string {
			u = strings.TrimPrefix(u, "https://")
			u = strings.TrimPrefix(u, "http://")
			u = strings.TrimPrefix(u, "www.")
			if i := strings.Index(u, "/"); i != -1 {
				u = u[:i]
			}
			return u
		},
		"typeLabel": func(t string) string {
			switch t {
			case "youtube-channel":
				return "YouTube"
			case "research":
				return "Research"
			case "newsletter":
				return "Newsletter"
			case "newspaper":
				return "Newspaper"
			case "journalist":
				return "Journalist"
			case "twitter":
				return "Twitter"
			case "podcast":
				return "Podcast"
			case "news-aggregator":
				return "Aggregator"
			case "forum":
				return "Forum"
			default:
				return t
			}
		},
		"inDangerZone": func(r worldcup.EntryResult) bool {
			for _, state := range r.TeamStates {
				if state.GroupPosition == 4 && state.FinalPlace == 0 && state.Played > 0 {
					return true
				}
			}
			return false
		},
		"dangerTeams": func(r worldcup.EntryResult) string {
			var names []string
			for _, state := range r.TeamStates {
				if state.GroupPosition == 4 && state.FinalPlace == 0 && state.Played > 0 {
					names = append(names, state.Name)
				}
			}
			return strings.Join(names, ", ")
		},
		"leadingTeamFor": func(r worldcup.EntryResult, teams map[string]worldcup.TeamState) string {
			var leaders []string
			for _, teamName := range r.Entry.Teams {
				if state, ok := teams[teamName]; ok && state.GroupPosition == 1 && state.FinalPlace == 0 {
					leaders = append(leaders, teamName)
				}
			}
			return strings.Join(leaders, ", ")
		},
		"teamPtsPlain": func(r worldcup.EntryResult, j int) string {
			if j < 0 || j >= 4 {
				return ""
			}
			state := r.TeamStates[j]
			var pts int
			if state.FinalPlace > 0 {
				pts = worldcup.PlacementPoints(state.FinalPlace) + worldcup.ThirdPlaceGroupBonus(state.ThirdPlaceGroupRank)
			} else {
				pts = worldcup.EstimatedGroupPoints(state) + worldcup.ThirdPlaceGroupBonus(state.ThirdPlaceGroupRank)
			}
			if pts == 0 {
				return "—"
			}
			return fmt.Sprintf("%d", pts)
		},
		"teamPts": func(r worldcup.EntryResult, j int) string {
			if j < 0 || j >= 4 {
				return ""
			}
			state := r.TeamStates[j]
			var pts int
			estimated := false
			if state.FinalPlace > 0 {
				pts = worldcup.PlacementPoints(state.FinalPlace) + worldcup.ThirdPlaceGroupBonus(state.ThirdPlaceGroupRank)
				estimated = state.Provisional
			} else {
				pts = worldcup.EstimatedGroupPoints(state) + worldcup.ThirdPlaceGroupBonus(state.ThirdPlaceGroupRank)
				estimated = true
			}
			if pts == 0 {
				return "—"
			}
			if estimated {
				return "~" + fmt.Sprintf("%d", pts)
			}
			return fmt.Sprintf("%d", pts)
		},
		"teamPosLabel": func(state worldcup.TeamState) string {
			if state.FinalPlace > 0 {
				if state.Provisional {
					return "~Out"
				}
				return "Out"
			}
			if state.GroupPosition == 4 {
				return "~Out"
			}
			provisional := state.Played < 3
			switch state.GroupPosition {
			case 1:
				if provisional {
					return "~1st"
				}
				return "1st"
			case 2:
				if provisional {
					return "~2nd"
				}
				return "2nd"
			case 3:
				if provisional {
					return "~3rd"
				}
				return "3rd"
			default:
				return "—"
			}
		},
	}

	tpl, err := template.New("").Funcs(funcMap).ParseFS(templateFiles, "templates/*.html")
	if err != nil {
		slog.Error("Failed to parse templates", "error", err)
		os.Exit(1)
	}

	s := &Server{
		db:            db,
		router:        http.NewServeMux(),
		fsrs:          fsrs.DefaultParams(),
		templates:     tpl,
		markdown:      md,
		worldcupCache: wc,
		liveCache:     lc,
		fplCache:      fc,
		fplLive:       fl,
		fplHistory:    fh,
		commit:        commit,
		buildDate:     buildDate,
	}
	s.routes()
	return s
}

// ServeHTTP implements the http.Handler interface.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.router.ServeHTTP(w, r)
}

// routes sets up the routing for the server.
func (s *Server) routes() {
	staticFS, err := fs.Sub(staticFiles, "static")
	if err != nil {
		slog.Error("Failed to create sub-filesystem for static assets", "error", err)
		os.Exit(1)
	}
	fileServer := http.FileServer(http.FS(staticFS))

	s.router.Handle("/static/", http.StripPrefix("/static/", fileServer))
	s.router.Handle("/", fileServer)

	// Trusted sources
	s.router.HandleFunc("/trusted/", s.handleGetTrusted())

	// World Cup leaderboard
	s.router.HandleFunc("/worldcup", s.handleGetWorldcup())
	s.router.HandleFunc("/worldcup/entry/", s.handleGetWorldcupEntry())

	// FPL head-to-head league
	s.router.HandleFunc("/fpl", s.handleGetFPL())

	// Amárach: local events guide
	s.router.HandleFunc("/amarach", withGzip(s.handleGetAmarach()))
	s.router.HandleFunc("/amarach/new", withGzip(s.handleGetAmarachNew()))
	s.router.HandleFunc("/amarach/daily.xml", withGzip(s.handleGetAmarachDaily()))
	s.router.HandleFunc("/amarach/venues", withGzip(s.handleGetAmarachVenues()))
	s.router.HandleFunc("/amarach/map", withGzip(s.handleGetAmarachMap()))
	s.router.HandleFunc("/amarach/event.ics", s.handleGetAmarachEventICS())
	s.router.Handle("/amarach/regulars", http.RedirectHandler("/amarach", http.StatusMovedPermanently)) // page removed Dec 2026
	s.router.HandleFunc("/amarach/follow", withGzip(s.handleGetAmarachFollow()))
	s.router.HandleFunc("/amarach/feed.xml", withGzip(s.handleGetAmarachFeed()))
	s.router.HandleFunc("/amarach/feed.ics", withGzip(s.handleGetAmarachFeedICS()))
	s.router.HandleFunc("/amarach/new.json", s.handleGetAmarachNewCount())

	// Secret
	s.router.HandleFunc("/secret/fibonacci/", s.handleFibonacci())

	// HTMX-based routes
	s.router.HandleFunc("/deck", s.handleGetDeck())
	s.router.HandleFunc("/review/next", s.handleGetNextReview())
	s.router.HandleFunc("/review/answer/", s.handleShowAnswer())
	s.router.HandleFunc("/review/", s.handlePostReview())

	// Source management routes
	s.router.HandleFunc("/sources", s.handleSources())
	s.router.HandleFunc("/sources/", s.handleDeleteSource())
	s.router.HandleFunc("/sync", s.handlePostSync())
	s.router.HandleFunc("/cards", s.handleGetCards())
}

// handleGetCards renders a page with all cards sorted by due date.
func (s *Server) handleGetCards() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cards, err := s.db.GetAllCardsSortedByDueDate()
		if err != nil {
			slog.Error("Error getting all cards", "error", err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		data := map[string]interface{}{
			"Cards": cards,
		}
		s.templates.ExecuteTemplate(w, "card_list", data)
	}
}

// handlePostSync triggers a manual sync and re-renders the source list.
func (s *Server) handlePostSync() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		sync.RunSync(s.db) // Run in the foreground to make the user wait

		// Re-render the source list to be swapped by HTMX
		sources, err := s.db.GetAllSources()
		if err != nil {
			slog.Error("Error getting sources after sync", "error", err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		data := map[string]interface{}{
			"Sources": sources,
		}

		// Render both the success message and the updated list
		s.templates.ExecuteTemplate(w, "sync_success", nil)
		s.templates.ExecuteTemplate(w, "source_list", data)
	}
}

// handleSources handles both GET and POST for the sources page.
func (s *Server) handleSources() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			s.handleGetSources(w, r)
		case http.MethodPost:
			s.handlePostSource(w, r)
		default:
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	}
}

// handleGetSources renders the main sources management page.
func (s *Server) handleGetSources(w http.ResponseWriter, r *http.Request) {
	sources, err := s.db.GetAllSources()
	if err != nil {
		slog.Error("Error getting sources", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	data := map[string]interface{}{
		"Sources": sources,
	}
	s.templates.ExecuteTemplate(w, "sources", data)
}

// handlePostSource adds a new source and re-renders the source list.
func (s *Server) handlePostSource(w http.ResponseWriter, r *http.Request) {
	path := r.PostFormValue("path")
	if path == "" {
		http.Error(w, "Path cannot be empty", http.StatusBadRequest)
		return
	}

	// This is a simplified version of the logic in main.go's addNewSource.
	// A refactoring would be to move that logic into a shared package.
	sourceType := "local"
	if strings.HasSuffix(path, ".git") || strings.HasPrefix(path, "git@") || strings.HasPrefix(path, "https://") {
		sourceType = "git"
	}

	if _, err := s.db.InsertSource(path, sourceType); err != nil {
		slog.Error("Error inserting new source", "error", err)
		http.Error(w, "Failed to add source", http.StatusInternalServerError)
		return
	}

	// Re-render the source list to be swapped by HTMX
	sources, err := s.db.GetAllSources()
	if err != nil {
		slog.Error("Error getting sources after add", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	data := map[string]interface{}{
		"Sources": sources,
	}
	s.templates.ExecuteTemplate(w, "source_list", data)
}

// handleDeleteSource deletes a source and re-renders the source list.
func (s *Server) handleDeleteSource() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		idStr := strings.TrimPrefix(r.URL.Path, "/sources/")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			http.Error(w, "Invalid source ID", http.StatusBadRequest)
			return
		}

		if err := s.db.DeleteSource(id); err != nil {
			slog.Error("Error deleting source", "id", id, "error", err)
			http.Error(w, "Failed to delete source", http.StatusInternalServerError)
			return
		}

		// Re-render the source list to be swapped by HTMX
		sources, err := s.db.GetAllSources()
		if err != nil {
			slog.Error("Error getting sources after delete", "error", err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		data := map[string]interface{}{
			"Sources": sources,
		}
		s.templates.ExecuteTemplate(w, "source_list", data)
	}
}

// handleGetDeck renders the deck view, showing the number of due cards.
func (s *Server) handleGetDeck() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		dueCards, err := s.db.GetDueCards()
		if err != nil {
			slog.Error("Error getting due cards for deck view", "error", err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		data := map[string]interface{}{
			"DueCount":    len(dueCards),
			"HasDueCards": len(dueCards) > 0,
		}
		s.templates.ExecuteTemplate(w, "deck", data)
	}
}

func (s *Server) handleFibonacci() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			number, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/secret/fibonacci/"))
			if err != nil {
				fmt.Println(err)
				w.WriteHeader(http.StatusBadRequest)
			} else {
				last, secondLast := 1, 0
				if number == 1 {
					w.Write([]byte(strconv.Itoa(secondLast)))
				} else if number == 2 {
					w.Write([]byte(strconv.Itoa(last)))
				} else {
					for ; number > 2; number-- {
						new := last + secondLast
						last, secondLast = new, last
					}
					w.Write([]byte(strconv.Itoa(last)))
				}
			}
		}
	}
}

// handleGetNextReview renders the front of the next due card.
func (s *Server) handleGetNextReview() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		dueCards, err := s.db.GetDueCards()
		if err != nil {
			slog.Error("Error getting next due card", "error", err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		if len(dueCards) == 0 {
			s.templates.ExecuteTemplate(w, "deck", map[string]interface{}{
				"DueCount":    0,
				"HasDueCards": false,
			})
			return
		}
		nextCard := dueCards[0]
		s.templates.ExecuteTemplate(w, "card_front", nextCard)
	}
}

// handleShowAnswer renders the back of a card.
func (s *Server) handleShowAnswer() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hash := strings.TrimPrefix(r.URL.Path, "/review/answer/")
		card, err := s.db.FindCardByHash(hash)
		if err != nil || card == nil {
			http.NotFound(w, r)
			return
		}
		s.templates.ExecuteTemplate(w, "card_back", card)
	}
}

// handlePostReview processes a review and renders the next card.
func (s *Server) handlePostReview() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hash := strings.TrimPrefix(r.URL.Path, "/review/")
		gradeStr := r.PostFormValue("grade")
		grade, err := strconv.Atoi(gradeStr)
		if err != nil {
			http.Error(w, "Invalid grade", http.StatusBadRequest)
			return
		}

		card, err := s.db.FindCardByHash(hash)
		if err != nil || card == nil {
			http.NotFound(w, r)
			return
		}

		currentFSRSState := fsrs.CardState{
			Stability:  card.Stability,
			Difficulty: card.Difficulty,
			LastReview: card.LastReview.Time,
		}

		newFSRSState := s.fsrs.NextState(currentFSRSState, fsrs.Rating(grade))
		newDueDate := fsrs.NextDueDate(newFSRSState.Stability)

		card.Stability = newFSRSState.Stability
		card.Difficulty = newFSRSState.Difficulty
		card.DueDate = newDueDate
		card.LastReview = sql.NullTime{Time: newFSRSState.LastReview, Valid: true}
		card.State = 2 // Mark as in-review

		if err := s.db.UpdateCard(card); err != nil {
			slog.Error("Error updating card state for hash", "hash", hash, "error", err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}

		// After review, show the next card
		s.handleGetNextReview()(w, r)
	}
}
