package classic

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"showtimes/internal/model"
)

func TestCleanTitle(t *testing.T) {
	for in, want := range map[string]string{
		"Queen Kelly + Introduction":            "Queen Kelly",
		"Dune: Part One & Two Double Bill":      "Dune: Part One & Two",
		"Silver Screen: Brief Encounter":        "Brief Encounter",
		"Jaws (50th Anniversary)":               "Jaws",
		"Paris, Texas - 40th Anniversary 4K":    "Paris, Texas",
		"Spider-Man: (Brand New) Brand New Day": "Spider-Man: Brand New Day",
		"The Shining":                           "The Shining",
	} {
		if got := CleanTitle(in); got != want {
			t.Errorf("CleanTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

type fakeMovie struct {
	id       int
	title    string
	date     string
	runtime  int
	director string
}

// fakeTMDB serves /search/movie and /movie/{id} from a fixed catalogue,
// returning search results in catalogue order (like TMDB's ranking).
func fakeTMDB(t *testing.T, movies []fakeMovie) *httptest.Server {
	byID := map[string]fakeMovie{}
	for _, m := range movies {
		byID["/movie/"+itoa(m.id)] = m
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search/movie" {
			q := normalise(r.URL.Query().Get("query"))
			var res []map[string]any
			for _, m := range movies {
				if normalise(m.title) == q {
					res = append(res, map[string]any{"id": m.id, "title": m.title, "release_date": m.date})
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"results": res})
			return
		}
		m, ok := byID[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"runtime": m.runtime,
			"credits": map[string]any{"crew": []map[string]string{{"name": m.director, "job": "Director"}}},
		})
	}))
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestAnnotate(t *testing.T) {
	srv := fakeTMDB(t, []fakeMovie{
		// An older film shares the title; the director decides.
		{1, "Ebenezer", "1998-01-01", 94, "Ken Jubenvill"},
		{2, "Ebenezer", "2026-11-27", 135, "Ti West"},
		{3, "Queen Kelly", "1929-01-01", 101, "Erich von Stroheim"},
		// No director at Dome, and the runtime doesn't fit: no match.
		{4, "Hexed", "1993-01-22", 90, "Alan Spencer"},
		{5, "The Shining", "1980-05-23", 144, "Stanley Kubrick"},
	})
	defer srv.Close()

	c := &Checker{
		HTTP: srv.Client(), Token: "test-key", MinAge: 3, BaseURL: srv.URL,
		Now:   time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC),
		Cache: &Cache{path: filepath.Join(t.TempDir(), "c.json"), entries: map[string]CacheEntry{}},
	}
	films := []model.Film{
		{Cinema: "Dome", Title: "The Shining", RuntimeMins: 146}, // no director: reuses WTM's answer
		{Cinema: "WTM", Title: "Ebenezer", Director: "Ti West", RuntimeMins: 135},
		{Cinema: "WTM", Title: "Queen Kelly + Introduction", Director: "Erich von Stroheim", RuntimeMins: 150},
		{Cinema: "Dome", Title: "Hexed", RuntimeMins: 103},
		{Cinema: "WTM", Title: "The Shining", Director: "Stanley Kubrick", RuntimeMins: 146},
		{Cinema: "Dome", Title: "Jaws (50th Anniversary)", RuntimeMins: 124},
	}
	if err := c.Annotate(context.Background(), films); err != nil {
		t.Fatal(err)
	}
	want := []struct {
		year    int
		classic bool
	}{{1980, true}, {2026, false}, {1929, true}, {0, false}, {1980, true}, {0, true}}
	for i, w := range want {
		f := films[i]
		if f.Year != w.year || f.Classic != w.classic {
			t.Errorf("%s at %s: year %d classic %v, want %d %v", f.Title, f.Cinema, f.Year, f.Classic, w.year, w.classic)
		}
	}
}

func TestSameDirector(t *testing.T) {
	for _, c := range []struct {
		listed, tmdb string
		want         bool
	}{
		{"Vincente Minelli", "Vincente Minnelli", true}, // typo at the cinema
		{"Joel & Ethan Coen", "Ethan Coen", true},
		{"Ti West", "Ti West", true},
		{"Ti West", "Kanye West", false}, // short surname: no fuzzing, no containment
		{"Denis Villeneuve", "Ken Jubenvill", false},
		{"", "Anyone", false},
	} {
		if got := sameDirector(c.listed, c.tmdb); got != c.want {
			t.Errorf("sameDirector(%q, %q) = %v, want %v", c.listed, c.tmdb, got, c.want)
		}
	}
}
