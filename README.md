# mise

A fast, mobile-only weekly meal planner for a two-person household. Plan the week
in one pass, minimal taps. Server-rendered Go + templ + SQLite + Datastar, shipped
as a single self-contained binary.

## Develop

Requires [Nix](https://nixos.org) with flakes enabled. The flake devshell pins the
whole toolchain (Go, templ, sqlc, goose, just, sqlite).

With [direnv](https://direnv.net) (recommended) the shell loads automatically on
`cd`, so `just` just works:

```sh
direnv allow       # one-time, loads the flake devshell via .envrc
just seed          # wipe + insert ~16 sample recipes (dev only)
just run           # generate templ + sqlc, build, and serve on :8080
just               # list all recipes
```

Without direnv, enter the devshell manually first (`nix develop`, then `just run`).

Open <http://localhost:8080> — built and tuned for phone width (~440px).

## Configuration

All optional, via environment variables:

| Variable        | Default   | Purpose                                             |
|-----------------|-----------|-----------------------------------------------------|
| `MISE_ADDR`     | `:8080`   | Listen address.                                     |
| `MISE_DATA`     | `data`    | Writable dir for `mise.db` and uploaded `photos/`.  |
| `MISE_PASSWORD` | *(unset)* | If set, require HTTP basic auth (any user + this pw).|

Migrations run automatically on startup; past-dated staged meals are pruned.

## Build & deploy

Everything except the SQLite db and uploaded photos is embedded in the binary
(static assets, fonts, templates), so deployment is one file plus a data dir.

```sh
just build                       # -> ./mise
# or a fully static-ish cross build:
CGO_ENABLED=0 go build -o mise ./cmd/mise
```

Copy `mise` to an always-on machine (home server / mini PC) and run it:

```sh
MISE_DATA=/var/lib/mise MISE_PASSWORD=ourhousehold ./mise
```

It responds to `SIGINT`/`SIGTERM` with a graceful shutdown.

### Reachable from both phones (Tailscale)

The two of you don't edit at the same time, so v1 needs no live sync — it just
needs to be reachable. Simplest path:

1. Install [Tailscale](https://tailscale.com) on the server and both phones.
2. Run `mise` on the server (e.g. `MISE_ADDR=:8080 ./mise`).
3. From a phone on the tailnet, open `http://<server-tailscale-name>:8080`.
4. **Add to Home Screen** — the web app manifest + icons make it launch
   full-screen like a native app.

No public internet exposure required. Set `MISE_PASSWORD` for a shared password
if you want a little extra protection.

## Status

Milestones 1–9 complete: plan/week views, tap-to-stage (scroll-safe), day
assignment, recipe detail (edit + ingredients + method), photos (URL or upload),
and a deployable single binary. See `mise-build-plan.md` for the full spec and the
documented v1 non-goals (live cross-device sync, shopping list).
