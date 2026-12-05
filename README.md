# showtimes

What's on at Worthing's two independent cinemas, the [Connaught (WTM)](https://wtm.uk/whats-on/) and the [Dome](https://www.domecinema.co.uk/), in one place. New films come first; classics and reruns are flagged so they're easy to find.

**Live page:** https://alexburry.github.io/showtimes/

Every morning at 07:00 UTC a GitHub Actions job:

- **rebuilds the webpage** with the next two weeks: films *opening soon* at the top, then day by day with new films before classics. Filter by cinema or by classics & reruns.
- **emails a digest on Sundays**, ahead of both cinemas' cheap Monday tickets: films opening this week, then what's still showing (each film once, with the days at each cinema and a link to times and booking), and a short list of classics at the end.
- **optionally pushes an alert** ([ntfy](https://ntfy.sh)) the first time a classic is listed. Off unless `NTFY_TOPIC` is set.

## Where the listings come from

| Cinema | Source | Links go to |
| --- | --- | --- |
| Connaught (WTM) | Spektrix's public API (`system.spektrix.com/worthingtheatres/api/v3`) | the film's page on wtm.uk, which lists every date with a Book button |
| Dome | the homepage, which holds every listed day (served as Windows-1252) | Admit-One's booking page for that exact showing |

A film showing at both cinemas is merged into one entry in the email and the *opening soon* section, matching titles regardless of accents, punctuation and extras like "+ Introduction".

## How classics are spotted

A classic is a film released at least `CLASSIC_MIN_AGE` years ago (default 3; this deployment uses 10). Neither cinema gives release years, so they come from [TMDB](https://www.themoviedb.org/), with checks so a new film isn't mistaken for an older one of the same name:

- **WTM** lists directors, so a TMDB match must have the same director (one wrong letter allowed in each name, as listings have typos like "Vincente Minelli").
- **The Dome** doesn't, so a match needs the exact title and a running time within 6 minutes. If TMDB has a same-titled film from this year or last, that one is assumed.
- Titles containing "anniversary", "restoration", "remastered", "re-release" or "4K" count as reruns even without a match.

Found years are cached in `data/tmdb-cache.json` for good; films without one (often brand-new releases or event screenings) are looked up again on each run.

## State in the repo

The job commits `data/` back to `main` when it changes (`chore(data): update listings state`), so pull before working locally. It holds only film titles, TMDB IDs and dates:

- `data/tmdb-cache.json`: release-year lookups
- `data/seen.json`: classics already alerted (only with alerts on). The first run records what's listed without alerting, to avoid a flood.

## Setup

1. **TMDB:** sign up at themoviedb.org → Settings → API, and copy the *API Read Access Token*.
2. **Email:** any SMTP account. For Gmail, turn on 2-Step Verification, create an [app password](https://myaccount.google.com/apppasswords), and use `smtp.gmail.com` port `587`.
3. **Repository secrets** (Settings → Secrets and variables → Actions → *Secrets*):

   | Secret | Example |
   | --- | --- |
   | `TMDB_TOKEN` | `eyJhbGciOi…` |
   | `SMTP_HOST` / `SMTP_PORT` | `smtp.gmail.com` / `587` |
   | `SMTP_USERNAME` / `SMTP_PASSWORD` | your address / the app password |
   | `MAIL_FROM` | your address |
   | `RECIPIENTS` | `you@example.com, friend@example.com` |
   | `NTFY_TOPIC` *(optional)* | a long random name, e.g. `showtimes-` + `openssl rand -hex 8` |

   Recipients are only sent as BCC and never logged; the email's visible "To" is `MAIL_FROM`. Edit `RECIPIENTS` to add or remove people. Anyone who knows the ntfy topic can read it, so treat it like a password.

4. **Variables** (*Variables* tab): `SITE_URL` (the Pages address, linked from the email) and optionally `CLASSIC_MIN_AGE`.
5. **Pages:** Settings → Pages → Source: *GitHub Actions*.
6. **Test:** Actions → *showtimes* → *Run workflow*, ticking *Send the email digest now*. This emails everyone in `RECIPIENTS`.

The email and alerts switch on by themselves once their secrets exist.

## Running locally

```sh
go test ./...
go run ./cmd/showtimes -digest -dry-run      # add -alerts to preview alerts
xdg-open public/index.html public/digest-preview.html
```

`-dry-run` prints the email and alerts instead of sending them, writes an HTML preview of the email, and leaves `data/` untouched. Without `TMDB_TOKEN` it uses the cached release years only. Other flags: `-days` (page range, default 14), `-digest-days` (email range, default 7).

## Code

| Path | |
| --- | --- |
| `cmd/showtimes` | entry point: fetch, annotate, render, notify |
| `internal/wtm`, `internal/dome` | one package per cinema |
| `internal/classic` | TMDB lookups and title matching |
| `internal/site` | webpage and email templates |
| `internal/notify` | SMTP and ntfy |
| `internal/state` | which classics have been alerted |

To add a cinema, write a package with `Fetch(ctx, client, from, to) ([]model.Film, error)` and add it to `sources` in `cmd/showtimes/main.go`. Prefer an official feed or the cinema's own public pages.
