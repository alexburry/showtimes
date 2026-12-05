# showtimes

What's on at Worthing's independent cinemas, the [Connaught (WTM)](https://wtm.uk/whats-on/) and the [Dome](https://www.domecinema.co.uk/), in one place: new films first, with classics and reruns flagged so they're easy to find.

It runs once a day on GitHub Actions and:

- **publishes a webpage** (GitHub Pages) with the next two weeks: what's opening soon, then day by day with new films before classics, filterable by cinema or classics only, every showtime linking to booking;
- **pushes an alert** (ntfy) the first time a classic or rerun appears in the listings;
- **emails a digest** on Sunday mornings, ahead of the cinemas' cheap Monday tickets: films opening this week, then what's still showing (each film once, with which days at which cinema and a booking link), and a short list of classics at the end.

## How it works

| Cinema | Source |
| --- | --- |
| Connaught (WTM) | Spektrix's public API (`system.spektrix.com/worthingtheatres/api/v3`), links to the film's page on wtm.uk, which lists every date with a Book button |
| Dome | The homepage, which holds every listed day; each showtime links straight to Admit-One's booking page |

Cinemas don't say when a film was made, so release years come from [TMDB](https://www.themoviedb.org/). Matches are checked against the director (WTM lists one) or the running time (Dome), so a new film isn't confused with an older one of the same name. Anything at least `CLASSIC_MIN_AGE` years old (default 3) counts as a classic, as does a title with "anniversary", "restoration", "4K" and so on. Lookups are cached in `data/tmdb-cache.json`.

`data/seen.json` remembers which classics have already been announced. Both files hold only film titles, IDs and dates.

## Setup

1. **TMDB key.** Sign up at themoviedb.org → Settings → API, and copy the *API Read Access Token*.
2. **ntfy.** Install the ntfy app and subscribe to a topic with a long random name, e.g. `showtimes-` followed by `openssl rand -hex 8`. Anyone who knows the name can read it, so treat it like a password and share it only with friends who want alerts.
3. **Email.** Any SMTP account works. For Gmail: turn on 2-step verification, create an [app password](https://myaccount.google.com/apppasswords), and use `smtp.gmail.com`, port `587`.
4. **Repository secrets** (Settings → Secrets and variables → Actions → *Secrets*):

   | Secret | Example |
   | --- | --- |
   | `TMDB_TOKEN` | `eyJhbGciOi…` |
   | `NTFY_TOPIC` | `showtimes-3f9a1c…` |
   | `SMTP_HOST` / `SMTP_PORT` | `smtp.gmail.com` / `587` |
   | `SMTP_USERNAME` / `SMTP_PASSWORD` | your address / the app password |
   | `MAIL_FROM` | your address |
   | `RECIPIENTS` | `you@example.com, friend@example.com` |

   Recipients are only ever sent as BCC and never logged; the email's visible "To" is `MAIL_FROM`. To add or remove a friend, edit `RECIPIENTS`.

5. **Variables** (same page, *Variables* tab): `SITE_URL` = your Pages address, e.g. `https://<you>.github.io/showtimes/`. Optionally `CLASSIC_MIN_AGE`.
6. **Pages:** Settings → Pages → Source: *GitHub Actions*.
7. Run it from the Actions tab (*showtimes* → *Run workflow*; tick *Send the email digest now* to test the email).

Alerts and email switch on by themselves once their secrets exist. The first run records the current classics without alerting, so you don't get a flood.

## Running locally

```sh
export TMDB_TOKEN=...            # optional
go run ./cmd/showtimes -digest -alerts -dry-run
open public/index.html public/digest-preview.html
```

`-dry-run` prints the email and alerts instead of sending them and leaves `data/` untouched. Other flags: `-days` (page range, default 14), `-digest-days` (default 7).

## Adding a cinema

Write a package with `Fetch(ctx, client, from, to) ([]model.Film, error)` and add it to `sources` in `cmd/showtimes/main.go`. Prefer an official feed or the cinema's own public pages.
