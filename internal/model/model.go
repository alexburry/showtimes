// Package model holds the types every cinema source produces.
package model

import (
	"sort"
	"strings"
	"time"
)

// Film is one film at one cinema, with its upcoming showings.
type Film struct {
	Cinema      string
	Title       string
	InfoURL     string // the cinema's page for the film
	PosterURL   string
	Certificate string
	Director    string // empty when the cinema doesn't say
	RuntimeMins int
	FirstShown  time.Time // first ever showing, when the cinema says (zero otherwise)
	Showings    []Showing

	// Filled in by the classic package.
	Year        int    // release year, 0 if unknown
	Classic     bool   // released long enough ago to count as a rerun
	ClassicNote string // why it was flagged, e.g. "1929" or "restoration"
}

// Showing is a single screening.
type Showing struct {
	Start   time.Time
	BookURL string
	SoldOut bool
	Tags    []string // e.g. "Subtitled", "Relaxed"
}

// Key identifies a film at a cinema across runs.
func (f Film) Key() string {
	return f.Cinema + "|" + strings.ToLower(strings.TrimSpace(f.Title))
}

// Between returns a copy of the film keeping only showings in [from, to),
// and false if none are left.
func (f Film) Between(from, to time.Time) (Film, bool) {
	var kept []Showing
	for _, s := range f.Showings {
		if !s.Start.Before(from) && s.Start.Before(to) {
			kept = append(kept, s)
		}
	}
	f.Showings = kept
	return f, len(kept) > 0
}

// SortShowings orders showings by start time.
func (f *Film) SortShowings() {
	sort.Slice(f.Showings, func(i, j int) bool { return f.Showings[i].Start.Before(f.Showings[j].Start) })
}

// London is the cinemas' local time zone.
var London = mustLoad("Europe/London")

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}
