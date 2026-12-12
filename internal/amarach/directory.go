package amarach

import (
	_ "embed"
	"strconv"
	"strings"
)

//go:embed directory.tsv
var directoryTSV string

// DirEntry is one venue Amárach knows about, whether or not it has a parser yet.
type DirEntry struct {
	Venue
	Size string // big, mid, small
	Tier string // A (structured feed) .. E (blocked): how hard its events are to read
	Note string // what the survey found
}

var directory = parseDirectory(directoryTSV)

func parseDirectory(tsv string) []DirEntry {
	var out []DirEntry
	var cols []string
	for _, line := range strings.Split(tsv, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if cols == nil {
			cols = f
			continue
		}
		get := func(name string) string {
			for i, c := range cols {
				if c == name && i < len(f) {
					return strings.TrimSpace(f[i])
				}
			}
			return ""
		}
		lat, _ := strconv.ParseFloat(get("lat"), 64)
		lng, _ := strconv.ParseFloat(get("lng"), 64)
		out = append(out, DirEntry{
			Venue: Venue{Slug: get("slug"), Name: get("name"), District: get("district"), Kind: get("kind"),
				URL: get("url"), Lat: lat, Lng: lng},
			Size: get("size"), Tier: get("tier"), Note: get("note"),
		})
	}
	return out
}

// Directory returns every known venue, in the file's order (easiest first).
func Directory() []DirEntry { return append([]DirEntry(nil), directory...) }

// dirVenue returns the directory's details for slug. It panics on an unknown
// slug: every source must have a directory row (caught by the tests).
func dirVenue(slug string) Venue {
	for _, d := range directory {
		if d.Slug == slug {
			return d.Venue
		}
	}
	panic("amarach: venue " + slug + " missing from directory.tsv")
}
