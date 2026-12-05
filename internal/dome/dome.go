// Package dome reads film listings from the Dome Cinema, Worthing. Its
// homepage holds every listed day as a hidden "panel_YYYYMMDD" tab, and each
// showtime button links straight to Admit-One's booking page.
package dome

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/text/encoding/charmap"

	"showtimes/internal/model"
)

const (
	cinemaName = "Dome"
	siteBase   = "https://www.domecinema.co.uk"
	userAgent  = "showtimes/1.0 (personal cinema listings digest)"
)

// Fetch returns films showing between from and to.
func Fetch(ctx context.Context, c *http.Client, from, to time.Time) ([]model.Film, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, siteBase+"/", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("dome: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("dome: %s", resp.Status)
	}
	return Parse(resp.Body, from, to)
}

var (
	panelID = regexp.MustCompile(`^panel_(\d{8})$`)
	digits  = regexp.MustCompile(`\d+`)
)

// Parse reads the homepage HTML. The page claims UTF-8 but is served as
// Windows-1252, so it is decoded as that.
func Parse(r io.Reader, from, to time.Time) ([]model.Film, error) {
	doc, err := goquery.NewDocumentFromReader(charmap.Windows1252.NewDecoder().Reader(r))
	if err != nil {
		return nil, fmt.Errorf("dome: parse: %w", err)
	}

	films := map[string]*model.Film{}
	var order []string
	seen := map[string]bool{} // booking URLs, which appear twice (mobile + desktop)

	doc.Find(`div[id^="panel_"]`).Each(func(_ int, panel *goquery.Selection) {
		id, _ := panel.Attr("id")
		m := panelID.FindStringSubmatch(id)
		if m == nil {
			return
		}
		day, err := time.ParseInLocation("20060102", m[1], model.London)
		if err != nil {
			return
		}
		panel.Find(".grid-container-border").Each(func(_ int, card *goquery.Selection) {
			link := card.Find("h2 a").First()
			title := tidyTitle(link.Text())
			if title == "" {
				return
			}
			href, _ := link.Attr("href")
			key := href
			if key == "" {
				key = title
			}
			f := films[key]
			if f == nil {
				f = &model.Film{
					Cinema:      cinemaName,
					Title:       title,
					InfoURL:     absURL(href),
					PosterURL:   absURL(card.Find("img").First().AttrOr("src", "")),
					Certificate: strings.TrimSpace(card.Find("h2").Next().AttrOr("alt", "")),
					RuntimeMins: runtime(card),
				}
				films[key] = f
				order = append(order, key)
			}
			card.Find("a.perfButton").Each(func(_ int, btn *goquery.Selection) {
				book, _ := btn.Attr("href")
				if book == "" || seen[book] {
					return
				}
				hm := strings.Split(strings.TrimSpace(btn.Text()), ":")
				if len(hm) != 2 {
					return
				}
				h, err1 := strconv.Atoi(hm[0])
				mi, err2 := strconv.Atoi(hm[1])
				if err1 != nil || err2 != nil {
					return
				}
				start := time.Date(day.Year(), day.Month(), day.Day(), h, mi, 0, 0, model.London)
				if start.Before(from) || !start.Before(to) {
					return
				}
				seen[book] = true
				f.Showings = append(f.Showings, model.Showing{
					Start:   start,
					BookURL: book,
					SoldOut: btn.HasClass("soldOutPerformance"),
				})
			})
		})
	})

	var out []model.Film
	for _, k := range order {
		if f := films[k]; len(f.Showings) > 0 {
			f.SortShowings()
			out = append(out, *f)
		}
	}
	return out, nil
}

func runtime(card *goquery.Selection) int {
	var mins int
	card.Find("p").EachWithBreak(func(_ int, p *goquery.Selection) bool {
		if strings.Contains(p.Text(), "Running time") {
			mins, _ = strconv.Atoi(digits.FindString(p.Find("span").Text()))
			return false
		}
		return true
	})
	return mins
}

// tidyTitle trims whitespace and turns ALL-CAPS titles ("EBENEZER") into
// title case so they match the other cinema's listings.
func tidyTitle(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || s != strings.ToUpper(s) {
		return s
	}
	words := strings.Fields(strings.ToLower(s))
	for i, w := range words {
		r := []rune(w)
		r[0] = []rune(strings.ToUpper(string(r[0])))[0]
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}

func absURL(href string) string {
	switch {
	case href == "":
		return ""
	case strings.HasPrefix(href, "http"):
		return href
	case strings.HasPrefix(href, "/"):
		return siteBase + href
	default:
		return siteBase + "/" + href
	}
}
