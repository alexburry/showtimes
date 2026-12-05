package dome

import (
	"strings"
	"testing"
	"time"

	"showtimes/internal/model"
)

// A cut-down copy of the homepage's structure. \x92 is Windows-1252's
// right single quote, which the real page uses.
const fixture = `<html><body>
<div id="panel_20261205" class="whatson_panel">
  <div class="py-4 grid-container-border">
    <img src="/filmimages/small/1.jpg" alt="x">
    <h2 class="text-black"><a href="event/1">ANDR` + "\xc9" + ` RIEU` + "\x92" + `S CONCERT</a></h2>
    <img class="h-12" src="/ratings/UK/PG.png" alt="PG">
    <p class="text-black">Running time: <span>103 mins</span></p>
    <div class="desktop">
      <a class="perfButton" href="https://domeworthing.admit-one.co.uk/performance/100/"><span> 12:30 </span></a>
      <a class="perfButton soldOutPerformance" href="https://domeworthing.admit-one.co.uk/performance/101/"><span> 18:00 </span></a>
    </div>
    <div class="mobile">
      <a class="perfButton" href="https://domeworthing.admit-one.co.uk/performance/100/"><span> 12:30 </span></a>
    </div>
  </div>
</div>
<div id="panel_20261206" class="whatson_panel">
  <div class="py-4 grid-container-border">
    <img src="/filmimages/small/1.jpg" alt="x">
    <h2 class="text-black"><a href="event/1">ANDR` + "\xc9" + ` RIEU` + "\x92" + `S CONCERT</a></h2>
    <a class="perfButton" href="https://domeworthing.admit-one.co.uk/performance/102/"><span>10:00</span></a>
  </div>
</div>
</body></html>`

func TestParse(t *testing.T) {
	from := time.Date(2026, 12, 5, 0, 0, 0, 0, model.London)
	films, err := Parse(strings.NewReader(fixture), from, from.AddDate(0, 0, 7))
	if err != nil {
		t.Fatal(err)
	}
	if len(films) != 1 {
		t.Fatalf("got %d films, want 1 (same film on two days merges)", len(films))
	}
	f := films[0]
	if f.Title != "André Rieu’s Concert" {
		t.Errorf("title = %q", f.Title)
	}
	if f.Certificate != "PG" || f.RuntimeMins != 103 || f.InfoURL != "https://www.domecinema.co.uk/event/1" {
		t.Errorf("details = %q %d %q", f.Certificate, f.RuntimeMins, f.InfoURL)
	}
	if len(f.Showings) != 3 {
		t.Fatalf("got %d showings, want 3 (duplicate mobile button dropped)", len(f.Showings))
	}
	if got := f.Showings[0].Start.Format("2006-01-02 15:04"); got != "2026-12-05 12:30" {
		t.Errorf("first start = %s", got)
	}
	if !f.Showings[1].SoldOut || f.Showings[0].SoldOut {
		t.Error("sold-out flag wrong")
	}
	if got := f.Showings[2].Start.Format("2006-01-02 15:04"); got != "2026-12-06 10:00" {
		t.Errorf("third start = %s", got)
	}
}
