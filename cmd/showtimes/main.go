// Command showtimes gathers Worthing cinema listings, builds a static page,
// sends push alerts for newly announced classics, and (with -digest) emails
// the week's highlights.
//
// Configuration comes from the environment so secrets never live in the repo:
//
//	TMDB_TOKEN        TMDB v4 read token or v3 API key (release years)
//	SITE_URL          public address of the page, linked from the email
//	CLASSIC_MIN_AGE   years old a film must be to count as a classic (default 3)
//	NTFY_TOPIC        ntfy.sh topic for alerts (NTFY_SERVER to self-host)
//	SMTP_HOST, SMTP_PORT, SMTP_USERNAME, SMTP_PASSWORD, MAIL_FROM
//	RECIPIENTS        comma-separated addresses, all sent as BCC
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // the London zone must exist even on minimal runners

	"showtimes/internal/classic"
	"showtimes/internal/dome"
	"showtimes/internal/model"
	"showtimes/internal/notify"
	"showtimes/internal/site"
	"showtimes/internal/state"
	"showtimes/internal/wtm"
)

type source struct {
	name  string
	fetch func(context.Context, *http.Client, time.Time, time.Time) ([]model.Film, error)
}

var sources = []source{
	{"WTM", wtm.Fetch},
	{"Dome", dome.Fetch},
}

func main() {
	var (
		outDir     = flag.String("out", "public", "directory to write the webpage to")
		dataDir    = flag.String("data", "data", "directory for the cache and alert state")
		pageDays   = flag.Int("days", 14, "days of listings on the webpage")
		digestDays = flag.Int("digest-days", 7, "days covered by the email")
		digest     = flag.Bool("digest", false, "send the weekly email digest")
		alerts     = flag.Bool("alerts", false, "push an ntfy alert for each newly listed classic")
		dryRun     = flag.Bool("dry-run", false, "print the email and alerts instead of sending, and don't update state")
	)
	flag.Parse()
	log.SetFlags(0)

	if err := run(*outDir, *dataDir, *pageDays, *digestDays, *digest, *alerts, *dryRun); err != nil {
		log.Fatal(err)
	}
}

func run(outDir, dataDir string, pageDays, digestDays int, sendDigest, sendAlerts, dryRun bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	hc := &http.Client{Timeout: 30 * time.Second}

	now := time.Now().In(model.London)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, model.London)
	to := today.AddDate(0, 0, pageDays)

	// Fetch every cinema at once. One failing still publishes the others,
	// but the run exits non-zero so the failure is visible in CI.
	var (
		mu       sync.Mutex
		films    []model.Film
		failures []error
		wg       sync.WaitGroup
	)
	for _, s := range sources {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := s.fetch(ctx, hc, now, to)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", s.name, err))
				return
			}
			log.Printf("%s: %d films", s.name, len(got))
			films = append(films, got...)
		}()
	}
	wg.Wait()
	if len(films) == 0 {
		return errors.Join(append(failures, errors.New("no listings from any cinema"))...)
	}

	// Release years and classic flags.
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	cache, err := classic.LoadCache(filepath.Join(dataDir, "tmdb-cache.json"))
	if err != nil {
		return err
	}
	checker := &classic.Checker{
		HTTP: hc, Token: os.Getenv("TMDB_TOKEN"), Now: now,
		MinAge: envInt("CLASSIC_MIN_AGE", 3), Cache: cache,
	}
	if checker.Token == "" {
		log.Print("TMDB_TOKEN not set: classics are only spotted from words like 'anniversary' or '4K'")
	}
	if err := checker.Annotate(ctx, films); err != nil {
		log.Printf("some release-year lookups failed (those films won't be flagged):\n%v", err)
	}

	// Webpage.
	siteURL := os.Getenv("SITE_URL")
	page, err := site.Page(site.Build(films, now, to, now, siteURL))
	if err != nil {
		return fmt.Errorf("rendering page: %w", err)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(outDir, "index.html"), page, 0o644); err != nil {
		return err
	}
	log.Printf("wrote %s", filepath.Join(outDir, "index.html"))

	if sendAlerts {
		if err := alertNewClassics(ctx, hc, dataDir, films, now, dryRun); err != nil {
			failures = append(failures, fmt.Errorf("alerts: %w", err))
		}
	}

	if sendDigest {
		digestTo := today.AddDate(0, 0, digestDays)
		var week []model.Film
		for _, f := range films {
			if wf, ok := f.Between(now, digestTo); ok {
				week = append(week, wf)
			}
		}
		subject, text, html, err := site.Digest(site.Build(week, now, digestTo, now, siteURL))
		if err != nil {
			return fmt.Errorf("rendering digest: %w", err)
		}
		if dryRun {
			fmt.Printf("--- digest (not sent) ---\nSubject: %s\n\n%s\n", subject, text)
			if err := os.WriteFile(filepath.Join(outDir, "digest-preview.html"), []byte(html), 0o644); err == nil {
				log.Printf("wrote %s", filepath.Join(outDir, "digest-preview.html"))
			}
		} else {
			mail := notify.SMTP{
				Host: os.Getenv("SMTP_HOST"), Port: os.Getenv("SMTP_PORT"),
				Username: os.Getenv("SMTP_USERNAME"), Password: os.Getenv("SMTP_PASSWORD"),
				From: os.Getenv("MAIL_FROM"), Recipients: notify.ParseRecipients(os.Getenv("RECIPIENTS")),
			}
			if err := mail.Send(subject, text, html); err != nil {
				failures = append(failures, err)
			} else {
				// Count only: CI logs are public, addresses must never appear.
				log.Printf("digest sent to %d recipients", len(mail.Recipients))
			}
		}
	}

	if !dryRun {
		if err := cache.Save(); err != nil {
			return err
		}
	}
	return errors.Join(failures...)
}

// alertNewClassics pushes one notification per classic not announced before.
// On the very first run everything is recorded silently, to avoid a flood.
func alertNewClassics(ctx context.Context, hc *http.Client, dataDir string, films []model.Film, now time.Time, dryRun bool) error {
	seen, err := state.Load(filepath.Join(dataDir, "seen.json"))
	if err != nil {
		return err
	}
	seen.Prune(now, 120*24*time.Hour)
	push := notify.Ntfy{Server: os.Getenv("NTFY_SERVER"), Topic: os.Getenv("NTFY_TOPIC"), HTTP: hc}

	var errs []error
	sent := 0
	for _, f := range films {
		if !f.Classic || seen.Has(f.Key()) {
			continue
		}
		if seen.Fresh {
			seen.Add(f.Key(), now)
			continue
		}
		title := f.Title
		if f.Year > 0 {
			title = fmt.Sprintf("%s (%d)", f.Title, f.Year)
		}
		var when []string
		for i, s := range f.Showings {
			if i == 4 {
				when = append(when, fmt.Sprintf("+%d more", len(f.Showings)-4))
				break
			}
			when = append(when, s.Start.Format("Mon 2 Jan 15:04"))
		}
		body := f.Cinema + "\n" + strings.Join(when, "\n")
		click := f.Showings[0].BookURL
		if dryRun {
			fmt.Printf("--- alert (not sent) ---\n%s\n%s\n%s\n", title, body, click)
			continue
		}
		if err := push.Push(ctx, "Classic: "+title, body, click); err != nil {
			errs = append(errs, err)
			continue // try again next run
		}
		seen.Add(f.Key(), now)
		sent++
	}
	if seen.Fresh {
		log.Print("first run: recorded current classics without alerting")
	} else {
		log.Printf("%d new-classic alerts", sent)
	}
	if !dryRun {
		if err := seen.Save(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}
