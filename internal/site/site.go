// Package site renders the listings webpage and the digest email.
package site

import (
	"bytes"
	"embed"
	"fmt"
	htmltemplate "html/template"
	"sort"
	"strings"
	texttemplate "text/template"
	"time"

	"showtimes/internal/classic"
	"showtimes/internal/model"
)

//go:embed templates/*
var templates embed.FS

var funcs = map[string]any{
	"hm":      func(t time.Time) string { return t.In(model.London).Format("15:04") },
	"day":     func(t time.Time) string { return t.In(model.London).Format("Mon 2 Jan") },
	"dayLong": func(t time.Time) string { return t.In(model.London).Format("Monday 2 January") },
	"dayID":   func(t time.Time) string { return t.In(model.London).Format("2006-01-02") },
	"slug":    slug,
	"join":    strings.Join,
	"weekday": func(t time.Time) string { return t.In(model.London).Format("Mon") },
	"minus1":  func(n int) int { return n - 1 },
	"add":     func(a, b int) int { return a + b },
}

func slug(s string) string {
	return strings.ToLower(strings.NewReplacer(" ", "-", "(", "", ")", "").Replace(s))
}

var (
	pageTmpl  = htmltemplate.Must(htmltemplate.New("page.html").Funcs(funcs).ParseFS(templates, "templates/page.html"))
	emailTmpl = htmltemplate.Must(htmltemplate.New("email.html").Funcs(funcs).ParseFS(templates, "templates/email.html"))
	textTmpl  = texttemplate.Must(texttemplate.New("email.txt").Funcs(funcs).ParseFS(templates, "templates/email.txt"))
)

// Day is one day of listings.
type Day struct {
	Date  time.Time
	Films []model.Film // each holding only that day's showings
}

// View is everything the templates need.
type View struct {
	Title     string
	Generated time.Time
	From, To  time.Time
	SiteURL   string
	Cinemas   []string
	Classics  []model.Film // classics in range, all their showings
	Opening   []Listing    // non-classics starting after today
	Showing   []Listing    // non-classics already showing
	Days      []Day
	Total     int // films in range
}

// Build arranges films (already limited to [from, to)) into a View.
func Build(films []model.Film, from, to, now time.Time, siteURL string) View {
	v := View{
		Title: "Showtimes · Worthing", Generated: now, From: from, To: to,
		SiteURL: siteURL, Total: len(films),
	}
	cinemas := map[string]bool{}
	for _, f := range films {
		if !cinemas[f.Cinema] {
			cinemas[f.Cinema] = true
			v.Cinemas = append(v.Cinemas, f.Cinema)
		}
		if f.Classic {
			v.Classics = append(v.Classics, f)
		}
	}
	for _, l := range listings(films, from, to) {
		if l.Opens.IsZero() {
			v.Showing = append(v.Showing, l)
		} else {
			v.Opening = append(v.Opening, l)
		}
	}
	sort.Strings(v.Cinemas)
	sort.SliceStable(v.Classics, func(i, j int) bool {
		return v.Classics[i].Showings[0].Start.Before(v.Classics[j].Showings[0].Start)
	})

	for d := startOfDay(from); d.Before(to); d = d.AddDate(0, 0, 1) {
		next := d.AddDate(0, 0, 1)
		day := Day{Date: d}
		for _, f := range films {
			if df, ok := f.Between(d, next); ok {
				day.Films = append(day.Films, df)
			}
		}
		// New films first, classics after, each by first showing.
		sort.SliceStable(day.Films, func(i, j int) bool {
			a, b := day.Films[i], day.Films[j]
			if a.Classic != b.Classic {
				return b.Classic
			}
			return a.Showings[0].Start.Before(b.Showings[0].Start)
		})
		if len(day.Films) > 0 {
			v.Days = append(v.Days, day)
		}
	}
	return v
}

// Listing is one film across every cinema showing it, summarised for the
// email: which days, where, and a link to times and booking.
type Listing struct {
	Title       string
	Certificate string
	RuntimeMins int
	Opens       time.Time // set when the film starts after today
	Showings    int       // across all cinemas this week
	At          []CinemaRun
}

// CinemaRun is a film's showings at one cinema.
type CinemaRun struct {
	Cinema string
	Slug   string // for the page's cinema filter
	URL    string // the cinema's film page, which lists times with booking
	Days   string // "Every day", "Sat, Sun, Wed"
}

func listings(films []model.Film, from, to time.Time) []Listing {
	byKey := map[string]*Listing{}
	var order []string
	tomorrow := startOfDay(from).AddDate(0, 0, 1)
	for _, f := range films {
		if f.Classic {
			continue
		}
		k := classic.MatchKey(f.Title)
		l := byKey[k]
		if l == nil {
			l = &Listing{Title: f.Title}
			byKey[k] = l
			order = append(order, k)
		}
		if l.Certificate == "" {
			l.Certificate = f.Certificate
		}
		if l.RuntimeMins == 0 {
			l.RuntimeMins = f.RuntimeMins
		}
		l.At = append(l.At, run(f, from, to))
		l.Showings += len(f.Showings)
		// When it opens here: the cinema's own first date if it gives one,
		// otherwise its first listed showing. Zero means already showing.
		first := f.FirstShown
		if first.IsZero() {
			first = f.Showings[0].Start
		}
		var opens time.Time
		if !first.Before(tomorrow) {
			opens = startOfDay(first)
		}
		switch {
		case len(l.At) == 1:
			l.Opens = opens
		case opens.IsZero() || l.Opens.IsZero():
			l.Opens = time.Time{} // showing somewhere already
		case opens.Before(l.Opens):
			l.Opens = opens
		}
	}

	out := make([]Listing, 0, len(order))
	for _, k := range order {
		sort.SliceStable(byKey[k].At, func(i, j int) bool { return byKey[k].At[i].Cinema < byKey[k].At[j].Cinema })
		out = append(out, *byKey[k])
	}
	// By opening day (already showing first), then title.
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if !a.Opens.Equal(b.Opens) {
			return a.Opens.Before(b.Opens)
		}
		return a.Title < b.Title
	})
	return out
}

func run(f model.Film, from, to time.Time) CinemaRun {
	return CinemaRun{Cinema: f.Cinema, Slug: slug(f.Cinema), URL: f.InfoURL, Days: daySpans(f.Showings, from, to)}
}

// daySpans summarises which days a film shows: "Every day", "Sat–Thu",
// "Sat, Mon–Wed".
func daySpans(showings []model.Showing, from, to time.Time) string {
	start := startOfDay(from)
	n := int(startOfDay(to).Sub(start).Hours()/24 + 0.5)
	on := make([]bool, n)
	count := 0
	for _, s := range showings {
		i := int(startOfDay(s.Start).Sub(start).Hours()/24 + 0.5)
		if i >= 0 && i < n && !on[i] {
			on[i] = true
			count++
		}
	}
	if count == n {
		return "Every day"
	}
	name := func(i int) string { return start.AddDate(0, 0, i).Format("Mon") }
	var parts []string
	for i := 0; i < n; i++ {
		if !on[i] {
			continue
		}
		j := i
		for j+1 < n && on[j+1] {
			j++
		}
		switch {
		case j == i:
			parts = append(parts, name(i))
		case j == i+1:
			parts = append(parts, name(i), name(j))
		default:
			parts = append(parts, name(i)+"–"+name(j))
		}
		i = j
	}
	return strings.Join(parts, ", ")
}

func startOfDay(t time.Time) time.Time {
	t = t.In(model.London)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, model.London)
}

// Page renders the full listings page.
func Page(v View) ([]byte, error) {
	var b bytes.Buffer
	err := pageTmpl.Execute(&b, v)
	return b.Bytes(), err
}

// Digest renders the email: subject, plain text and HTML.
func Digest(v View) (subject, text, html string, err error) {
	subject = digestSubject(v)
	var t, h bytes.Buffer
	if err = textTmpl.Execute(&t, v); err != nil {
		return
	}
	if err = emailTmpl.Execute(&h, v); err != nil {
		return
	}
	return subject, t.String(), h.String(), nil
}

// digestSubject leads with new films: those opening this week, else what's
// showing. Classics get a brief mention at the end.
func digestSubject(v View) string {
	// Lead with proper openings; one-off events (a single showing, like a
	// double bill) only if nothing else is opening.
	var names []string
	for _, l := range v.Opening {
		if l.Showings > 1 {
			names = append(names, l.Title)
		}
	}
	if len(names) == 0 {
		for _, l := range v.Opening {
			names = append(names, l.Title)
		}
	}
	subject := fmt.Sprintf("This week in Worthing: %d films", len(v.Opening)+len(v.Showing))
	switch {
	case len(names) == 1:
		subject = "Opening this week: " + names[0]
	case len(names) == 2:
		subject = fmt.Sprintf("Opening this week: %s and %s", names[0], names[1])
	case len(names) > 2:
		subject = fmt.Sprintf("Opening this week: %s, %s + %d more", names[0], names[1], len(names)-2)
	}
	switch n := len(v.Classics); n {
	case 0:
	case 1:
		subject += " · 1 classic"
	default:
		subject += fmt.Sprintf(" · %d classics", n)
	}
	return subject
}
