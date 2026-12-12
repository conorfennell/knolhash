package web

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/conorfennell/knolhash/internal/amarach"
)

func TestFeedFilter(t *testing.T) {
	q, _ := url.ParseQuery("group=music,bogus&group=stage&venue=whelans,Bad Slug&q=Kneecap, panto ,kneecap&size=big")
	f := parseFeedFilter(q)
	if strings.Join(f.Groups, ",") != "music,stage" || strings.Join(f.Venues, ",") != "whelans" ||
		strings.Join(f.Words, ",") != "kneecap,panto" || !f.Big {
		t.Fatalf("parsed %+v", f)
	}
	if got := f.Encode(); got != "group=music,stage&venue=whelans&q=kneecap,panto&size=big" {
		t.Errorf("Encode = %q", got)
	}
	if back := parseFeedFilter(mustQuery(t, f.Encode())); back.Encode() != f.Encode() {
		t.Errorf("round trip changed the filter: %q", back.Encode())
	}
	if f.Simple() || !parseFeedFilter(mustQuery(t, "group=music")).Simple() {
		t.Error("Simple wrong")
	}

	whelans := amarach.Venue{Slug: "whelans", Name: "Whelan's", Kind: "music"}
	arena := amarach.Venue{Slug: "3arena", Name: "3Arena", Kind: "arena"}
	gig := amarach.Event{Venue: whelans, Title: "Kneecap"}
	cases := []struct {
		q    string
		e    amarach.Event
		want bool
	}{
		{"", gig, true},
		{"group=music", gig, true},
		{"group=sport", gig, false},
		{"venue=whelans,3arena", gig, true},
		{"venue=vicar-street", gig, false},
		{"q=fontaines,kneecap", gig, true},
		{"q=fontaines", gig, false},
		{"size=big", gig, false},
		{"size=big", amarach.Event{Venue: arena, Title: "Kneecap"}, true},
		{"", amarach.Event{Venue: whelans, Title: "Mass", Regular: true}, false},
	}
	for _, c := range cases {
		if got := parseFeedFilter(mustQuery(t, c.q)).match(c.e); got != c.want {
			t.Errorf("%q matches %q at %s = %v, want %v", c.q, c.e.Title, c.e.Venue.Slug, got, c.want)
		}
	}
}

func mustQuery(t *testing.T, s string) url.Values {
	t.Helper()
	q, err := url.ParseQuery(s)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func TestAmarachFeeds(t *testing.T) {
	s := newAmarachServer(t) // "Fresh <Act>" at The Hall (music) first seen yesterday

	code, ctype, body := get(t, s, "/amarach/feed.xml?group=music")
	if code != 200 || !strings.HasPrefix(ctype, "application/atom+xml") || strings.Count(body, "<entry>") != 1 || !strings.Contains(body, "Fresh &amp;lt;Act&amp;gt;") && !strings.Contains(body, "Fresh &lt;Act&gt;") {
		t.Fatalf("feed.xml: %d %s\n%s", code, ctype, body)
	}
	if !strings.Contains(body, "just announced: Music") || !strings.Contains(body, "tag:knolhash.com,2026:amarach/event/") {
		t.Error("feed should name its filter and give each event a stable id")
	}
	if _, _, body := get(t, s, "/amarach/feed.xml?group=sport"); strings.Contains(body, "<entry>") {
		t.Error("sport feed should not carry a music event")
	}

	_, ctype, body = get(t, s, "/amarach/feed.ics?venue=hall")
	if !strings.HasPrefix(ctype, "text/calendar") || strings.Count(body, "BEGIN:VEVENT") != 2 || !strings.Contains(body, "X-WR-CALNAME:Amárach: hall") {
		t.Errorf("feed.ics: %s\n%s", ctype, body)
	}

	twoDays := strconv.FormatInt(time.Now().Add(-48*time.Hour).Unix(), 10)
	_, _, body = get(t, s, "/amarach/new.json?after="+twoDays)
	var d struct{ Count int }
	if err := json.Unmarshal([]byte(body), &d); err != nil || d.Count != 1 {
		t.Errorf("new.json: %s (%v)", body, err)
	}
	if code, _, _ := get(t, s, "/amarach/new.json?after=soon"); code != 400 {
		t.Errorf("bad after: %d, want 400", code)
	}
	now := strconv.FormatInt(time.Now().Unix(), 10)
	if _, _, body := get(t, s, "/amarach/new.json?after="+now); !strings.Contains(body, `"count":0`) {
		t.Errorf("nothing is newer than now: %s", body)
	}
}

func TestAmarachNewPersonal(t *testing.T) {
	s := newAmarachServer(t)
	twoDays := strconv.FormatInt(time.Now().Add(-48*time.Hour).Unix(), 10)

	_, _, body := get(t, s, "/amarach/new?after="+twoDays)
	if !strings.Contains(body, "New since your last visit") || !strings.Contains(body, "Fresh &lt;Act&gt;") {
		t.Error("after= should show what was announced since then")
	}
	_, _, body = get(t, s, "/amarach/new?q=fresh,nothing&group=music,stage")
	if !strings.Contains(body, "Your feed:") || !strings.Contains(body, "Fresh &lt;Act&gt;") || strings.Contains(body, `name="venue"`) {
		t.Error("a personal feed should name itself, list its matches and drop the single-venue menu")
	}
	if !strings.Contains(body, `href="/amarach/new?since=day&amp;group=music,stage&amp;q=fresh,nothing"`) {
		t.Error("since chips should keep the personal filter")
	}
	if _, _, body := get(t, s, "/amarach/new?q=kneecap,fontaines"); strings.Contains(body, "Fresh &lt;Act&gt;") {
		t.Error("keywords that don't match should hide the event")
	}
	if _, _, body := get(t, s, "/amarach/new"); !strings.Contains(body, `href="/amarach/feed.xml"`) {
		t.Error("New page should offer the feed")
	}
}

func TestAmarachFollowPage(t *testing.T) {
	s := newAmarachServer(t)
	code, _, body := get(t, s, "/amarach/follow?group=stage&q=panto")
	if code != 200 || !strings.Contains(body, "Ready-made feeds") || !strings.Contains(body, "New gigs") {
		t.Fatalf("/amarach/follow: %d", code)
	}
	if !strings.Contains(body, `value="stage" checked`) || !strings.Contains(body, `value="panto"`) {
		t.Error("the builder should start from the filter in the URL")
	}
	if !strings.Contains(body, `href="/amarach/feed.xml?group=music"`) {
		t.Error("suggested feeds should link their feeds")
	}
}

func TestFeedVEvent(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, amarach.Dublin)
	gallery := amarach.Venue{Slug: "rha-gallery", Name: "RHA Gallery"}
	day := func(m time.Month, d int) time.Time { return time.Date(2027, m, d, 0, 0, 0, 0, amarach.Dublin) }
	write := func(e amarach.Event) string {
		var b strings.Builder
		writeFeedVEvent(&b, e, now)
		return b.String()
	}
	running := write(amarach.Event{Venue: gallery, Title: "Technologies of Peace", Start: day(1, 1).AddDate(0, -2, 0), Until: day(3, 1), AllDay: true})
	if running != "" {
		t.Errorf("a long run already open should be left out:\n%s", running)
	}
	opening := write(amarach.Event{Venue: gallery, Title: "Edith Karlson", Start: day(1, 15), Until: day(4, 30), AllDay: true})
	if !strings.Contains(opening, "SUMMARY:Opens: Edith Karlson · RHA Gallery") || !strings.Contains(opening, "DTEND;VALUE=DATE:20270116") {
		t.Errorf("a future long run should be one opening day:\n%s", opening)
	}
	weekend := write(amarach.Event{Venue: gallery, Title: "Festival", Start: day(2, 5), Until: day(2, 7), AllDay: true})
	if !strings.Contains(weekend, "SUMMARY:Festival · RHA Gallery") || !strings.Contains(weekend, "DTEND;VALUE=DATE:20270208") {
		t.Errorf("a short run keeps its span:\n%s", weekend)
	}
}
