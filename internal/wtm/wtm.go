// Package wtm reads film listings for the Connaught Cinema (Worthing Theatres
// and Museum) from its public Spektrix API.
package wtm

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"showtimes/internal/model"
)

const (
	cinemaName = "Connaught (WTM)"
	apiBase    = "https://system.spektrix.com/worthingtheatres/api/v3"
	siteBase   = "https://wtm.uk"
	// Used when a film's own page can't be found.
	fallbackURL = "https://wtm.uk/whats-on?menu%5BwhatCategories%5D=Film"
)

// Showing tags come from boolean attributes on each Spektrix instance.
var instanceTags = []struct{ attr, label string }{
	{"attribute_Subtitled", "Subtitled"},
	{"attribute_Captioned", "Captioned"},
	{"attribute_AudioDescribed", "Audio described"},
	{"attribute_FilterSigned", "Signed"},
	{"attribute_Relaxed", "Relaxed"},
	{"attribute_AutismFriendly", "Autism friendly"},
	{"attribute_DementiaFriendly", "Dementia friendly"},
	{"attribute_ParentAndBaby", "Parent & baby"},
	{"attribute_SilverScreen", "Silver Screen"},
	{"attribute_SaturdayMorningPictures", "Saturday Morning Pictures"},
}

type event struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Duration    int    `json:"duration"`
	ImageURL    string `json:"imageUrl"`
	Certificate string `json:"attribute_Certificate"`
	Director    string `json:"attribute_Director"`
	IsFilm      bool   `json:"attribute_FilmFilm"`
	Artform     string `json:"attribute_TAAArtform"`
	Hidden      bool   `json:"attribute_Hidden"`
	FirstStart  string `json:"firstInstanceDateTime"` // local time, no zone
}

type instance struct {
	Start     string `json:"start"` // local time, no zone
	Cancelled bool   `json:"cancelled"`
	Event     struct {
		ID string `json:"id"`
	} `json:"event"`
	attrs map[string]any
}

func (i *instance) UnmarshalJSON(b []byte) error {
	type plain instance
	if err := json.Unmarshal(b, (*plain)(i)); err != nil {
		return err
	}
	return json.Unmarshal(b, &i.attrs)
}

// Fetch returns films showing between from and to.
func Fetch(ctx context.Context, c *http.Client, from, to time.Time) ([]model.Film, error) {
	var events []event
	if err := getJSON(ctx, c, apiBase+"/events", &events); err != nil {
		return nil, fmt.Errorf("wtm events: %w", err)
	}
	var instances []instance
	url := fmt.Sprintf("%s/instances?startFrom=%s&startTo=%s", apiBase,
		// The API takes whole dates; ask for a day extra and trim below.
		from.In(model.London).Format("2006-01-02"), to.In(model.London).AddDate(0, 0, 1).Format("2006-01-02"))
	if err := getJSON(ctx, c, url, &instances); err != nil {
		return nil, fmt.Errorf("wtm instances: %w", err)
	}
	// Missing film pages are not fatal: links fall back to the listings page.
	slugs, _ := eventSlugs(ctx, c)

	films := map[string]*model.Film{}
	byID := map[string]event{}
	for _, e := range events {
		if (e.IsFilm || e.Artform == "Film") && !e.Hidden {
			byID[e.ID] = e
		}
	}
	var order []string
	for _, in := range instances {
		e, ok := byID[in.Event.ID]
		if !ok || in.Cancelled {
			continue
		}
		start, err := time.ParseInLocation("2006-01-02T15:04:05", in.Start, model.London)
		if err != nil || start.Before(from) || !start.Before(to) {
			continue
		}
		f := films[e.ID]
		if f == nil {
			f = &model.Film{
				Cinema:      cinemaName,
				Title:       strings.TrimSpace(e.Name),
				InfoURL:     pageURL(e.Name, slugs),
				PosterURL:   e.ImageURL,
				Certificate: e.Certificate,
				Director:    cleanDirector(e.Director),
				RuntimeMins: e.Duration,
			}
			if t, err := time.ParseInLocation("2006-01-02T15:04:05", e.FirstStart, model.London); err == nil {
				f.FirstShown = t
			}
			films[e.ID] = f
			order = append(order, e.ID)
		}
		var tags []string
		for _, t := range instanceTags {
			if v, _ := in.attrs[t.attr].(bool); v {
				tags = append(tags, t.label)
			}
		}
		// WTM's film pages list every date with a Book button; Spektrix's
		// own seat-picker pages refuse non-browser checks, so we link here.
		f.Showings = append(f.Showings, model.Showing{Start: start, BookURL: f.InfoURL, Tags: tags})
	}

	out := make([]model.Film, 0, len(order))
	for _, id := range order {
		films[id].SortShowings()
		out = append(out, *films[id])
	}
	return out, nil
}

func cleanDirector(d string) string {
	d = strings.TrimSpace(d)
	if strings.EqualFold(d, "TBC") {
		return ""
	}
	return d
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// slugify mirrors the CMS's URL slugs: "Queen Kelly + Introduction" ->
// "queen-kelly-introduction".
func slugify(s string) string {
	s = strings.ToLower(s)
	s = strings.NewReplacer("'", "", "’", "", ".", "").Replace(s)
	return strings.Trim(nonSlug.ReplaceAllString(s, "-"), "-")
}

func pageURL(name string, slugs map[string]bool) string {
	slug := slugify(name)
	if slugs[slug] {
		return siteBase + "/events/" + slug + "/"
	}
	// Some slugs are hand-edited ("Spider-Man: (Brand New) Brand New Day" ->
	// "spiderman-brand-new-day"). Accept the longest page slug whose letters
	// appear in order in ours and cover most of it.
	want := strings.ReplaceAll(slug, "-", "")
	best := ""
	for s := range slugs {
		c := strings.ReplaceAll(s, "-", "")
		if len(c)*10 >= len(want)*6 && len(c) > len(strings.ReplaceAll(best, "-", "")) && isSubsequence(c, want) {
			best = s
		}
	}
	if best != "" {
		return siteBase + "/events/" + best + "/"
	}
	return fallbackURL
}

func isSubsequence(sub, s string) bool {
	i := 0
	for j := 0; j < len(s) && i < len(sub); j++ {
		if s[j] == sub[i] {
			i++
		}
	}
	return i == len(sub)
}

// eventSlugs reads the site's sitemap to learn which /events/ pages exist.
func eventSlugs(ctx context.Context, c *http.Client) (map[string]bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, siteBase+"/sitemap.xml", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var sm struct {
		URLs []struct {
			Loc string `xml:"loc"`
		} `xml:"url"`
	}
	if err := xml.NewDecoder(resp.Body).Decode(&sm); err != nil {
		return nil, err
	}
	slugs := map[string]bool{}
	for _, u := range sm.URLs {
		if _, rest, ok := strings.Cut(u.Loc, "/events/"); ok {
			slugs[strings.Trim(rest, "/")] = true
		}
	}
	return slugs, nil
}

const userAgent = "showtimes/1.0 (personal cinema listings digest)"

func getJSON(ctx context.Context, c *http.Client, url string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(v)
}
