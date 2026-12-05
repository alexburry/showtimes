// Package classic works out each film's release year and flags old films
// (reruns, restorations, anniversary screenings) as classics.
//
// Cinemas rarely say when a film was made, so the year comes from TMDB. A
// search by title alone is unreliable ("Ebenezer" 2026 vs older films of the
// same name), so candidates are checked against the director and running time
// the cinema gives. Results are cached on disk so each film is looked up once.
package classic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"showtimes/internal/model"
)

// Checker annotates films with release years.
type Checker struct {
	HTTP   *http.Client
	Token  string // TMDB v4 read access token or v3 API key; empty disables lookups
	MinAge int    // films at least this many years old are classics
	Now    time.Time
	Cache  *Cache
	// BaseURL overrides the TMDB API address (for tests).
	BaseURL string
}

var (
	// Words in a listing title that mark a rerun even without a lookup.
	rerunWords  = regexp.MustCompile(`(?i)\b(anniversary|restor(ed|ation)|remaster(ed)?|re-?release|4k)\b`)
	yearInTitle = regexp.MustCompile(`\((19\d{2}|20\d{2})\)`)
	// Listing decorations that aren't part of the film's title.
	prefixes  = regexp.MustCompile(`(?i)^(silver screen|parent (&|and) baby|relaxed( screening)?|autism friendly|saturday morning pictures|dementia friendly|subtitled|preview|classic|cult)\s*[:\-–]\s*`)
	plusExtra = regexp.MustCompile(`\s+\+\s+.*$`)
	brackets  = regexp.MustCompile(`\s*[\(\[][^\)\]]*[\)\]]`)
	suffixes  = regexp.MustCompile(`(?i)\s*[:\-–]?\s*(\d+(st|nd|rd|th)\s+anniversary.*|double bill|4k( restoration)?|re-?release|sing-?a-?long.*)$`)
)

// CleanTitle strips screening decorations to get a searchable film title.
func CleanTitle(t string) string {
	t = prefixes.ReplaceAllString(t, "")
	t = plusExtra.ReplaceAllString(t, "")
	t = brackets.ReplaceAllString(t, "")
	t = suffixes.ReplaceAllString(t, "")
	return strings.TrimSpace(t)
}

// Annotate fills Year/Classic/ClassicNote on each film. Lookup failures are
// returned joined but never stop the run: an unknown year just means "not
// flagged".
func (c *Checker) Annotate(ctx context.Context, films []model.Film) error {
	var errs []error
	// Films with a known director are matched first; the result is then
	// reused for the same title at cinemas that don't list directors.
	byTitle := map[string]int{}
	for pass := 0; pass < 2; pass++ {
		for i := range films {
			f := &films[i]
			hasDirector := f.Director != ""
			if (pass == 0) != hasDirector {
				continue
			}
			clean := CleanTitle(f.Title)
			norm := normalise(clean)

			if m := yearInTitle.FindStringSubmatch(f.Title); m != nil {
				f.Year, _ = strconv.Atoi(m[1])
			} else if y, ok := byTitle[norm]; ok && !hasDirector {
				f.Year = y
			} else {
				y, err := c.lookup(ctx, clean, f.Director, f.RuntimeMins)
				if err != nil {
					errs = append(errs, fmt.Errorf("%s: %w", f.Title, err))
				}
				f.Year = y
			}
			if f.Year > 0 {
				byTitle[norm] = f.Year
			}

			switch {
			case f.Year > 0 && f.Year <= c.Now.Year()-c.MinAge:
				f.Classic, f.ClassicNote = true, strconv.Itoa(f.Year)
			case rerunWords.MatchString(f.Title):
				f.Classic, f.ClassicNote = true, strings.ToLower(rerunWords.FindString(f.Title))
			}
		}
	}
	return errors.Join(errs...)
}

// Films without a year are looked up again on the next daily run: new
// releases get added to TMDB, and matching may have improved.
const retryUnknownAfter = 20 * time.Hour

func (c *Checker) lookup(ctx context.Context, title, director string, runtime int) (int, error) {
	key := normalise(title) + "|" + normalise(director)
	if e, ok := c.Cache.Get(key); ok && (e.Year > 0 || c.Now.Sub(e.Checked) < retryUnknownAfter) {
		return e.Year, nil
	}
	if c.Token == "" {
		return 0, nil // no key: cached years only
	}
	year, id, err := c.search(ctx, title, director, runtime)
	if err != nil {
		return 0, err
	}
	c.Cache.Put(key, CacheEntry{Year: year, TMDBID: id, Checked: c.Now})
	return year, nil
}

type searchResult struct {
	ID          int    `json:"id"`
	Title       string `json:"title"`
	ReleaseDate string `json:"release_date"`
}

type movieDetails struct {
	Runtime int `json:"runtime"`
	Credits struct {
		Crew []struct {
			Name string `json:"name"`
			Job  string `json:"job"`
		} `json:"crew"`
	} `json:"credits"`
}

// search returns the year and TMDB id of the best match, or 0s when nothing
// matches well enough to trust.
func (c *Checker) search(ctx context.Context, title, director string, runtime int) (int, int, error) {
	var res struct {
		Results []searchResult `json:"results"`
	}
	q := url.Values{"query": {title}, "include_adult": {"false"}}
	if err := c.get(ctx, "/search/movie?"+q.Encode(), &res); err != nil {
		return 0, 0, err
	}

	// Without a director to check, a same-titled film from the last year or
	// so is almost certainly the one in cinemas now, not an old namesake.
	if director == "" {
		for _, r := range res.Results {
			year, _ := strconv.Atoi(strings.SplitN(r.ReleaseDate, "-", 2)[0])
			if year >= c.Now.Year()-1 && normalise(r.Title) == normalise(title) {
				return year, r.ID, nil
			}
		}
	}

	// Cinemas' running times can include intros and ads. With a director to
	// confirm the match, allow plenty of slack; without one, little.
	slack := 6
	if director != "" {
		slack = 15
	}

	bestScore, bestYear, bestID := 0, 0, 0
	for rank, r := range res.Results {
		if rank == 3 {
			break
		}
		year, _ := strconv.Atoi(strings.SplitN(r.ReleaseDate, "-", 2)[0])
		if year == 0 {
			continue
		}
		var d movieDetails
		if err := c.get(ctx, fmt.Sprintf("/movie/%d?append_to_response=credits", r.ID), &d); err != nil {
			return 0, 0, err
		}
		directorMatch := false
		for _, p := range d.Credits.Crew {
			if p.Job == "Director" && sameDirector(director, p.Name) {
				directorMatch = true
			}
		}
		runtimeMatch := runtime > 0 && d.Runtime > 0 && abs(runtime-d.Runtime) <= slack
		titleMatch := normalise(r.Title) == normalise(title)

		score := 0
		switch {
		case director != "":
			// The cinema named a director: nothing else is trusted.
			if !directorMatch {
				continue
			}
			score = 10
		case runtime > 0:
			// No director: need both the exact title and a matching length.
			if !titleMatch || !runtimeMatch {
				continue
			}
			score = 5
		default:
			if !titleMatch {
				continue
			}
			score = 1
		}
		if runtimeMatch {
			score += 3
		}
		score += 2 - rank // prefer TMDB's own ranking on ties
		if score > bestScore {
			bestScore, bestYear, bestID = score, year, r.ID
		}
	}
	return bestYear, bestID, nil
}

func (c *Checker) get(ctx context.Context, path string, v any) error {
	base := c.BaseURL
	if base == "" {
		base = "https://api.themoviedb.org/3"
	}
	u := base + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	// v4 read tokens are long JWTs; v3 keys are 32 hex characters.
	if len(c.Token) > 40 {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	} else {
		sep := "&"
		if !strings.Contains(u, "?") {
			sep = "?"
		}
		req.URL, _ = url.Parse(u + sep + "api_key=" + url.QueryEscape(c.Token))
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		// Don't echo the URL: it may contain the API key.
		return errors.New("tmdb request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("tmdb %s: %s", path, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(v)
}

var nonWord = regexp.MustCompile(`[^a-z0-9]+`)

// MatchKey reduces a listing title to a key that is equal for the same film
// at different cinemas ("André Rieu’s…" / "Andre Rieu's…", "Focker-In-Law" /
// "Focker In-Law").
func MatchKey(title string) string { return normalise(CleanTitle(title)) }

var stripAccents = transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)

func normalise(s string) string {
	if t, _, err := transform.String(stripAccents, s); err == nil {
		s = t
	}
	s = strings.ToLower(s)
	s = strings.NewReplacer("&", "and", "’", "", "'", "").Replace(s)
	return strings.Trim(nonWord.ReplaceAllString(s, " "), " ")
}

// sameDirector reports whether TMDB's director is (one of) the cinema's,
// allowing for a typo in the surname ("Vincente Minelli" for Minnelli).
func sameDirector(listed, tmdb string) bool {
	listed, tmdb = normalise(listed), normalise(tmdb)
	if listed == "" || tmdb == "" {
		return false
	}
	if strings.Contains(listed, tmdb) {
		return true
	}
	// Otherwise both first name and surname must appear, each allowed one
	// wrong letter (only for names long enough that this stays specific).
	parts := strings.Fields(tmdb)
	if len(parts) < 2 {
		return false
	}
	return nearWord(listed, parts[0]) && nearWord(listed, parts[len(parts)-1])
}

func nearWord(text, word string) bool {
	for _, w := range strings.Fields(text) {
		if w == word || (len(word) >= 4 && editDistance(w, word) <= 1) {
			return true
		}
	}
	return false
}

func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// CacheEntry is one remembered lookup.
type CacheEntry struct {
	Year    int       `json:"year"`
	TMDBID  int       `json:"tmdb_id,omitempty"`
	Checked time.Time `json:"checked"`
}

// Cache is a JSON file of past lookups, committed so runs stay cheap.
type Cache struct {
	path    string
	entries map[string]CacheEntry
}

// LoadCache reads the cache file, starting empty if it doesn't exist.
func LoadCache(path string) (*Cache, error) {
	c := &Cache{path: path, entries: map[string]CacheEntry{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	return c, json.Unmarshal(b, &c.entries)
}

func (c *Cache) Get(k string) (CacheEntry, bool) { e, ok := c.entries[k]; return e, ok }
func (c *Cache) Put(k string, e CacheEntry)      { c.entries[k] = e }

// Save writes the cache back to disk.
func (c *Cache) Save() error {
	b, err := json.MarshalIndent(c.entries, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(c.path, append(b, '\n'), 0o644)
}
