package site

import (
	"strings"
	"testing"
	"time"

	"showtimes/internal/model"
)

func at(day, hour int) time.Time {
	return time.Date(2026, 12, day, hour, 0, 0, 0, model.London) // 5 Dec 2026 is a Saturday
}

func shows(times ...time.Time) []model.Showing {
	var s []model.Showing
	for _, t := range times {
		s = append(s, model.Showing{Start: t})
	}
	return s
}

func TestDaySpans(t *testing.T) {
	from, to := at(5, 9), at(12, 0)
	for _, c := range []struct {
		days []int
		want string
	}{
		{[]int{5, 6, 7, 8, 9, 10, 11}, "Every day"},
		{[]int{5, 6, 7, 8, 9, 10}, "Sat–Thu"},
		{[]int{5, 7, 8, 9}, "Sat, Mon–Wed"},
		{[]int{6, 7}, "Sun, Mon"},
		{[]int{11}, "Fri"},
	} {
		var ts []time.Time
		for _, d := range c.days {
			ts = append(ts, at(d, 19), at(d, 14)) // two a day, out of order
		}
		if got := daySpans(shows(ts...), from, to); got != c.want {
			t.Errorf("days %v: got %q, want %q", c.days, got, c.want)
		}
	}
}

func TestBuildEmailSections(t *testing.T) {
	now, to := at(5, 9), at(12, 0)
	films := []model.Film{
		// Same film at both cinemas, spelt differently: one entry.
		{Cinema: "Dome", Title: "André Rieu’s Concert", Showings: shows(at(6, 14))},
		{Cinema: "WTM", Title: "Andre Rieu's Concert", FirstShown: at(6, 11), Showings: shows(at(6, 11))},
		// Already on at one cinema, opening later at the other: still showing.
		{Cinema: "Dome", Title: "Ebenezer", Showings: shows(at(5, 14), at(6, 14))},
		{Cinema: "WTM", Title: "Ebenezer", FirstShown: at(8, 15), Showings: shows(at(8, 15))},
		// WTM's first date wins over its first listed showing.
		{Cinema: "WTM", Title: "Behemoth!", FirstShown: at(1, 18), Showings: shows(at(7, 18))},
		{Cinema: "WTM", Title: "Nuisance Bear", FirstShown: at(11, 18), Showings: shows(at(11, 18), at(11, 20))},
		{Cinema: "WTM", Title: "White Christmas", Year: 1954, Classic: true, Showings: shows(at(6, 14))},
	}
	v := Build(films, now, to, now, "https://example.test/")

	var opening, showing []string
	for _, l := range v.Opening {
		opening = append(opening, l.Title+" "+l.Opens.Format("Mon"))
	}
	for _, l := range v.Showing {
		showing = append(showing, l.Title)
	}
	if got, want := strings.Join(opening, "|"), "André Rieu’s Concert Sun|Nuisance Bear Fri"; got != want {
		t.Errorf("opening = %q, want %q", got, want)
	}
	if got, want := strings.Join(showing, "|"), "Behemoth!|Ebenezer"; got != want {
		t.Errorf("showing = %q, want %q", got, want)
	}
	if n := len(v.Opening[0].At); n != 2 {
		t.Errorf("merged film has %d cinemas, want 2", n)
	}
	if len(v.Classics) != 1 {
		t.Errorf("classics = %d, want 1", len(v.Classics))
	}

	subject, text, html, err := Digest(v)
	if err != nil {
		t.Fatal(err)
	}
	// The one-off concert has a single showing per cinema but two in all,
	// so it still counts as an opening.
	if want := "Opening this week: André Rieu’s Concert and Nuisance Bear · 1 classic"; subject != want {
		t.Errorf("subject = %q, want %q", subject, want)
	}
	for _, body := range []string{text, html} {
		if strings.Index(body, "Nuisance Bear") > strings.Index(body, "White Christmas") {
			t.Error("classics should come after new films")
		}
	}
}
