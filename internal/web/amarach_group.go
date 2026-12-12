package web

import (
	"regexp"
	"strings"

	"github.com/conorfennell/knolhash/internal/amarach"
)

// Event groups. A venue's kind is only a fallback: the National Stadium hosts
// gigs far more than boxing, Christ Church has concerts as well as services,
// and the Helix is mostly tribute concerts with a panto. So each event is
// sorted by, in order: the category the venue gives it, words in its title,
// and last the venue's usual group.

type groupRule struct {
	group string
	words []string
	re    *regexp.Regexp // whole words (plural s allowed), built from words
}

// categoryRules read the venue's own category ("Worship · Music", "Stand Up
// Comedy", "Cinema"). Order matters: the first group with a match wins, so
// "Worship · Music" is faith and "Theatre / Spoken Word / Live Music" is stage.
var categoryRules = []groupRule{
	{group: "faith", words: []string{"worship", "mass", "evensong", "service", "prayer", "liturgy"}},
	{group: "sport", words: []string{"sport", "match", "fixture", "league", "boxing", "rugby", "football", "hurling", "gaa", "darts", "wrestling", "racing"}},
	{group: "culture", words: []string{"cinema", "film", "screening", "workshop", "classes", "education", "exhibition", "talk", "lecture",
		"conversation", "symposium", "reading", "installation", "literature", "tour", "heritage"}},
	{group: "stage", words: []string{"comedy", "theatre", "panto", "musical", "ballet", "dance", "drama", "play", "cabaret", "children",
		"family", "variety", "spoken word", "opera", "circus", "magic", "podcast"}},
	{group: "music", words: []string{"gig", "concert", "music", "live", "club", "dj", "orchestra", "choir", "choral", "jazz", "trad", "classical"}},
}

// titleRules are for events with no useful category. Kept to words that are
// rarely misleading in a show's name.
var titleRules = []groupRule{
	{group: "sport", words: []string{"boxing", "fight night", "championship", "wrestling", "wwe", "ufc", "darts",
		"v", "6 nations", "six nations", "nations league", "premier league", "champions league", "league of ireland",
		"league cup", "cup final", "finals", "euro", "cup", "football", "rugby", "hurling", "gaelic"}}, // a lone "v" is a fixture; not "vs": "Ukulele Tuesday vs Sonic Uke"; not a bare "league" (The Human League) or "final" (Final Fantasy)
	{group: "stage", words: []string{"comedy", "comedian", "stand-up", "stand up", "panto", "pantomime", "ballet", "the musical",
		"magician", "psychic", "circus", "theatre company", "a play", "story slam", "storytelling", "poetry", "live on stage"}},
	{group: "culture", words: []string{"film", "screening", "exhibition", "lecture", "in conversation", "workshop"}},
	{group: "music", words: []string{"tribute", "concert", "carols", "by candlelight", "proms", "orchestra", "symphony", "choir", "quartet", "live in", "unplugged", "band", "dj"}},
}

// venueGroups override the venue's kind for mixed venues, as the fallback for
// events that neither category nor title places.
var venueGroups = map[string]string{
	"national-stadium":      "music",   // gigs and comedy most nights, boxing now and then
	"helix":                 "music",   // mostly concerts; panto and ballet are caught by title
	"st-patricks-cathedral": "music",   // its listings are concerts; services are not listed
	"rds":                   "culture", // public listings are shows, fairs and exhibitions
	"aviva-stadium":         "music",   // concerts are bare artist names; fixtures are caught by title
	"croke-park":            "music",
}

func init() {
	for _, rules := range [][]groupRule{categoryRules, titleRules} {
		for i, r := range rules {
			var long, short []string
			for _, w := range r.words {
				if len(w) == 1 {
					short = append(short, regexp.QuoteMeta(w)) // "v" takes no plural: "vs" is not a fixture
				} else {
					long = append(long, regexp.QuoteMeta(w))
				}
			}
			// Whole words only: "mass" must not match "Christmas", nor "class" "Classical".
			pat := `\b(?:` + strings.Join(long, "|") + `)s?\b`
			if len(short) > 0 {
				pat += `|\b(?:` + strings.Join(short, "|") + `)\b`
			}
			rules[i].re = regexp.MustCompile(`(?i)` + pat)
		}
	}
}

func matchRules(rules []groupRule, text string) string {
	for _, r := range rules {
		if r.re.MatchString(text) {
			return r.group
		}
	}
	return ""
}

// eventGroup is the group an event belongs to: music, stage, sport, faith or culture.
func eventGroup(e amarach.Event) string {
	if !e.Regular {
		if g := matchRules(categoryRules, e.Category); g != "" {
			return g
		}
		if g := matchRules(titleRules, e.Title+" "+e.Subtitle); g != "" {
			return g
		}
	}
	return venueGroup(e.Venue)
}

// venueGroup is a venue's usual group.
func venueGroup(v amarach.Venue) string {
	if g, ok := venueGroups[v.Slug]; ok {
		return g
	}
	return groupOf(v.Kind)
}
