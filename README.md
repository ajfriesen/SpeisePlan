# mise

A fast, mobile-only weekly meal planner for a two-person household. Plan the week
in one pass, minimal taps. Server-rendered Go + templ + (later) SQLite + Datastar.

## Develop

Requires [Nix](https://nixos.org) with flakes enabled. The flake devshell pins the whole toolchain (Go, templ, sqlc, goose, just, sqlite).

With [direnv](https://direnv.net) (recommended) the shell loads automatically on
`cd`, so `just` just works:

```sh
direnv allow       # one-time, loads the flake devshell via .envrc
just run           # generate templ, build, and serve on :8080
just               # list all recipes
```

Without direnv, enter the devshell manually first:

```sh
nix develop
just run
```

Then open <http://localhost:8080> (built and tuned for phone-width, ~440px).

## Status

Milestone 1 — scaffold + look: the plan view (header, staging, filter, library)
renders from hard-coded sample data, styled to match `mise-meal-planner.jsx`.
No database or interactivity yet; see `mise-build-plan.md` for the roadmap.
