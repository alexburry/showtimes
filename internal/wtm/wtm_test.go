package wtm

import "testing"

func TestPageURL(t *testing.T) {
	slugs := map[string]bool{
		"queen-kelly-introduction":                       true,
		"spiderman-brand-new-day":                        true,
		"andre-rieus-2026-christmas-concert-let-it-snow": true,
		"dune-part-three":                                true,
	}
	for name, want := range map[string]string{
		"Queen Kelly + Introduction":                       "https://wtm.uk/events/queen-kelly-introduction/",
		"Spider-Man: (Brand New) Brand New Day":            "https://wtm.uk/events/spiderman-brand-new-day/",
		"Andre Rieu's 2026 Christmas Concert: Let it Snow": "https://wtm.uk/events/andre-rieus-2026-christmas-concert-let-it-snow/",
		"Dune: Part One & Two Double Bill":                 fallbackURL, // must not grab "dune-part-three"
	} {
		if got := pageURL(name, slugs); got != want {
			t.Errorf("pageURL(%q) = %q, want %q", name, got, want)
		}
	}
}
