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

	"showtimes/internal/model"
)

//go:embed templates/*
var templates embed.FS

var funcs = map[string]any{
	"hm":      func(t time.Time) string { return t.In(model.London).Format("15:04") },
	"day":     func(t time.Time) string { return t.In(model.London).Format("Mon 2 Jan") },
	"dayLong": func(t time.Time) string { return t.In(model.London).Format("Monday 2 January") },
	"dayID":   func(t time.Time) string { return t.In(model.London).Format("2006-01-02") },
	"slug": func(s string) string {
		return strings.ToLower(strings.NewReplacer(" ", "-", "(", "", ")", "").Replace(s))
	},
	"join": strings.Join,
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
	Others    map[string][]model.Film
	Days      []Day
	Total     int // films in range
}

// Build arranges films (already limited to [from, to)) into a View.
func Build(films []model.Film, from, to, now time.Time, siteURL string) View {
	v := View{
		Title: "Showtimes · Worthing", Generated: now, From: from, To: to,
		SiteURL: siteURL, Others: map[string][]model.Film{}, Total: len(films),
	}
	cinemas := map[string]bool{}
	for _, f := range films {
		if !cinemas[f.Cinema] {
			cinemas[f.Cinema] = true
			v.Cinemas = append(v.Cinemas, f.Cinema)
		}
		if f.Classic {
			v.Classics = append(v.Classics, f)
		} else {
			v.Others[f.Cinema] = append(v.Others[f.Cinema], f)
		}
	}
	sort.Strings(v.Cinemas)
	sort.SliceStable(v.Classics, func(i, j int) bool {
		return v.Classics[i].Showings[0].Start.Before(v.Classics[j].Showings[0].Start)
	})
	for _, list := range v.Others {
		sort.SliceStable(list, func(i, j int) bool { return list[i].Title < list[j].Title })
	}

	for d := startOfDay(from); d.Before(to); d = d.AddDate(0, 0, 1) {
		next := d.AddDate(0, 0, 1)
		day := Day{Date: d}
		for _, f := range films {
			if df, ok := f.Between(d, next); ok {
				day.Films = append(day.Films, df)
			}
		}
		// Classics first, then by first showing.
		sort.SliceStable(day.Films, func(i, j int) bool {
			a, b := day.Films[i], day.Films[j]
			if a.Classic != b.Classic {
				return a.Classic
			}
			return a.Showings[0].Start.Before(b.Showings[0].Start)
		})
		if len(day.Films) > 0 {
			v.Days = append(v.Days, day)
		}
	}
	return v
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
	switch n := len(v.Classics); n {
	case 0:
		subject = fmt.Sprintf("This week: %d films in Worthing", v.Total)
	case 1:
		subject = fmt.Sprintf("This week: %s + %d more films", v.Classics[0].Title, v.Total-1)
	default:
		subject = fmt.Sprintf("This week: %d classics, %d films in Worthing", n, v.Total)
	}
	var t, h bytes.Buffer
	if err = textTmpl.Execute(&t, v); err != nil {
		return
	}
	if err = emailTmpl.Execute(&h, v); err != nil {
		return
	}
	return subject, t.String(), h.String(), nil
}
