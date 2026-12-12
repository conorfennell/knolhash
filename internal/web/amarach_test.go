package web

import (
	"compress/gzip"
	"encoding/xml"
	"io"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/conorfennell/knolhash/internal/amarach"
)

// newAmarachServer returns a server whose store holds a baseline fetch two
// days ago and one event that first appeared yesterday at midday.
func newAmarachServer(t *testing.T) *Server {
	t.Helper()
	st, err := amarach.OpenStore(filepath.Join(t.TempDir(), "amarach.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	v := amarach.Venue{Slug: "hall", Name: "The Hall", District: "D02", Kind: "music"}
	now := time.Now().In(amarach.Dublin)
	yesterdayNoon := amarach.StartOfDay(now).Add(-12 * time.Hour)
	old := amarach.Event{Venue: v, Title: "Old Favourite", Start: now.AddDate(0, 0, 10)}
	fresh := amarach.Event{Venue: v, Title: "Fresh <Act>", Start: now.AddDate(0, 0, 20), URL: "https://tickets.example/fresh", Price: "€20"}
	if err := st.Record("hall", []amarach.Event{old}, yesterdayNoon.AddDate(0, 0, -1)); err != nil {
		t.Fatal(err)
	}
	if err := st.Record("hall", []amarach.Event{old, fresh}, yesterdayNoon); err != nil {
		t.Fatal(err)
	}

	s := NewServer(nil, nil, nil, nil, nil, nil, "abcdef1234", "")
	s.SetAmarach(amarach.NewCache(nil).WithStore(st))
	return s
}

func get(t *testing.T, s *Server, path string) (int, string, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	body, _ := io.ReadAll(rec.Body)
	return rec.Code, rec.Header().Get("Content-Type"), string(body)
}

func TestAmarachPages(t *testing.T) {
	s := newAmarachServer(t)

	code, _, body := get(t, s, "/amarach?when=all")
	if code != 200 || !strings.Contains(body, "Old Favourite") || !strings.Contains(body, `class="chip new"`) {
		t.Fatalf("/amarach: %d, want both events and a New badge", code)
	}
	if strings.Count(body, `class="chip new"`) != 1 {
		t.Errorf("only the fresh event should be badged New")
	}

	for _, path := range []string{"/amarach/new", "/amarach/new?since=day"} {
		code, _, body := get(t, s, path)
		if code != 200 {
			t.Fatalf("%s: HTTP %d", path, code)
		}
		if !strings.Contains(body, "Fresh &lt;Act&gt;") || strings.Contains(body, "Old Favourite") {
			t.Errorf("%s: want only the fresh event", path)
		}
		if !strings.Contains(body, "added ") {
			t.Errorf("%s: want the added date shown", path)
		}
	}

	yesterday := amarach.StartOfDay(time.Now()).AddDate(0, 0, -1).Format("2006-01-02")
	if _, _, body := get(t, s, "/amarach/new?day="+yesterday); !strings.Contains(body, "Fresh &lt;Act&gt;") {
		t.Errorf("issue for %s should list the fresh event", yesterday)
	}
	if code, _, _ := get(t, s, "/amarach/new?day=2999-01-01"); code != 400 {
		t.Errorf("future issue: HTTP %d, want 400", code)
	}
}

func TestAmarachDailyFeed(t *testing.T) {
	s := newAmarachServer(t)
	code, ctype, body := get(t, s, "/amarach/daily.xml")
	if code != 200 || !strings.HasPrefix(ctype, "application/atom+xml") {
		t.Fatalf("feed: %d %s", code, ctype)
	}
	var feed struct {
		Entries []struct {
			Title   string `xml:"title"`
			Content string `xml:"content"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal([]byte(body), &feed); err != nil {
		t.Fatalf("feed is not valid XML: %v\n%s", err, body)
	}
	if len(feed.Entries) != 1 {
		t.Fatalf("got %d issues, want 1 (yesterday)", len(feed.Entries))
	}
	e := feed.Entries[0]
	if !strings.Contains(e.Title, "1 new event") || strings.Contains(e.Title, "events") {
		t.Errorf("title = %q", e.Title)
	}
	if !strings.Contains(e.Content, "Fresh &lt;Act&gt;") || !strings.Contains(e.Content, `href="https://tickets.example/fresh"`) {
		t.Errorf("issue content missing the event or its link: %s", e.Content)
	}
}

func TestAmarachDefaultWindowAndFilters(t *testing.T) {
	s := newAmarachServer(t)
	// Default is everything: both the gig in 10 days and the one in 20 days show.
	_, _, body := get(t, s, "/amarach")
	if !strings.Contains(body, "Old Favourite") || !strings.Contains(body, "Fresh &lt;Act&gt;") {
		t.Error("default window should be everything")
	}
	// Next 2 weeks: the gig in 20 days is behind "more".
	_, _, body = get(t, s, "/amarach?when=2w")
	if !strings.Contains(body, "Old Favourite") || strings.Contains(body, "Fresh &lt;Act&gt;") {
		t.Error("when=2w should stop at two weeks")
	}
	if !strings.Contains(body, "1 more event on other dates") || !strings.Contains(body, `href="/amarach">1 more event`) {
		t.Error("want a link to everything beyond the window")
	}
	// Venue filter, and a group with nothing in it.
	if _, _, body := get(t, s, "/amarach?venue=hall&when=all"); !strings.Contains(body, "Fresh &lt;Act&gt;") || !strings.Contains(body, "only") {
		t.Error("venue filter should show that venue's events and say so")
	}
	if _, _, body := get(t, s, "/amarach?group=sport&when=all"); strings.Contains(body, "Old Favourite") {
		t.Error("group filter should hide music events")
	}
	// Picking a venue from the menu while a group is on: the venue wins
	// (the group chips are hidden then, so a leftover group could not be undone).
	if _, _, body := get(t, s, "/amarach?group=sport&venue=hall&when=all"); !strings.Contains(body, "Fresh &lt;Act&gt;") {
		t.Error("a venue should override a leftover group filter")
	}
	// The headline says which group is on.
	if _, _, body := get(t, s, "/amarach?group=music&when=weekend"); !strings.Contains(body, "Music in Dublin") || !strings.Contains(body, "this weekend") {
		t.Error("headline should name the group and the dates")
	}
	// The search form keeps the chosen dates.
	if _, _, body := get(t, s, "/amarach?when=weekend"); !strings.Contains(body, `name="when" value="weekend"`) {
		t.Error("search form should carry the when filter")
	}
	if _, _, body := get(t, s, "/amarach"); strings.Contains(body, `name="when"`) {
		t.Error("default window should not be pinned by the form")
	}
}

func TestAmarachVenuesAndMap(t *testing.T) {
	s := newAmarachServer(t)
	code, _, body := get(t, s, "/amarach/venues")
	if code != 200 {
		t.Fatalf("/amarach/venues: HTTP %d", code)
	}
	for _, want := range []string{"Venues &amp; coverage", "Not covered yet", "Vicar Street", "Tier B"} {
		if !strings.Contains(body, want) {
			t.Errorf("venues page missing %q", want)
		}
	}
	code, _, body = get(t, s, "/amarach/map")
	if code != 200 || !strings.Contains(body, "const pins = [") || !strings.Contains(body, `"slug":"vicar-street"`) {
		t.Errorf("/amarach/map: HTTP %d, want the venue pins as JSON", code)
	}
	if strings.Contains(body, "&#34;slug") {
		t.Error("pins JSON was HTML-escaped")
	}
	for _, want := range []string{`const windows = {`, `"tomorrow":["`, `"key":"music"`} {
		if !strings.Contains(body, want) {
			t.Errorf("/amarach/map missing %s", want)
		}
	}
}

func TestAmarachSearch(t *testing.T) {
	s := newAmarachServer(t)
	_, _, body := get(t, s, "/amarach?q=fresh")
	if !strings.Contains(body, "Fresh &lt;Act&gt;") || strings.Contains(body, "Old Favourite") {
		t.Error("search should find the matching event across all dates and nothing else")
	}
	if !strings.Contains(body, "1 result for") {
		t.Error("want a result count")
	}
}

func TestAmarachNewFilters(t *testing.T) {
	s := newAmarachServer(t)
	_, _, all := get(t, s, "/amarach/new")
	if !strings.Contains(all, `name="venue"`) || !strings.Contains(all, `class="gdot g-`) {
		t.Fatal("New page should have a venue menu and group chips")
	}
	if _, _, body := get(t, s, "/amarach/new?venue=nowhere-at-all"); strings.Contains(body, "Fresh &lt;Act&gt;") {
		t.Error("venue filter should hide other venues' new events")
	}
	if _, _, body := get(t, s, "/amarach/new?venue=hall&group=sport"); !strings.Contains(body, "Fresh &lt;Act&gt;") || !strings.Contains(body, "<em>at ") {
		t.Error("venue on the New page should show its events, override the group and name it in the headline")
	}
	if _, _, body := get(t, s, "/amarach/new?since=day&group=music"); !strings.Contains(body, `href="/amarach/new?group=music"`) {
		t.Error("since chips should keep the group filter")
	}
}

func TestAmarachGzip(t *testing.T) {
	s := newAmarachServer(t)
	req := httptest.NewRequest("GET", "/amarach", nil)
	req.Header.Set("Accept-Encoding", "gzip, br")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "gzip" || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("headers: %v", rec.Header())
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(zr)
	if !strings.Contains(string(body), "Old Favourite") {
		t.Error("gzipped page does not decompress to the listing")
	}
}
