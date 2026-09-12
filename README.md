# SpeisePlan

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

| Variable              | Default   | Purpose                                                   |
|-----------------------|-----------|-----------------------------------------------------------|
| `SPEISEPLAN_ADDR`     | `:8080`   | Listen address.                                           |
| `SPEISEPLAN_DATA`     | `data`    | Writable dir for `speiseplan.db` and uploaded `photos/`.  |
| `SPEISEPLAN_PASSWORD` | *(unset)* | Shared secret: passkey bootstrap/recovery, or (without passkeys) HTTP basic auth. |
| `SPEISEPLAN_API_TOKEN` | *(generated)* | Bearer token for the JSON API. Generated on first start if unset. |
| `SPEISEPLAN_RP_ID`    | *(unset)* | Enable **passkeys**: the public host (no scheme/port).    |
| `SPEISEPLAN_ORIGIN`   | *(unset)* | Allowed https origin(s), comma-separated.                 |
| `SPEISEPLAN_RP_NAME`  | `SpeisePlan` | Passkey display name.                                  |
| `SPEISEPLAN_INSECURE_COOKIES` | *(unset)* | Drop the `Secure` cookie flag (local http testing only). |

Migrations run automatically on startup; past-dated staged meals and expired
sessions are pruned.

### Login (passkeys)

Set `SPEISEPLAN_RP_ID` + `SPEISEPLAN_ORIGIN` + `SPEISEPLAN_PASSWORD` to require login.
WebAuthn needs HTTPS, so terminate TLS at your reverse proxy for that host and point
`RP_ID`/`ORIGIN` at it. First visit `/setup`: pick a username, enter the shared
password, and create a passkey. After that, "Sign in with passkey" (usernameless) is
the day-to-day login; the shared password (`/login` → username + password) is the
fallback if a device is lost — then re-add a passkey and delete the old one under
`/account`.

## JSON API

A small read-only API lets other software read the plan — most usefully the
[Home Assistant integration](https://github.com/ajfriesen/ha-speiseplan-integration),
which turns it into sensors and image entities for dashboards and e-paper displays.

Authenticate with `Authorization: Bearer <token>`. The token is generated on first
start and shown, along with this instance's ID, on **`/settings`** — a page that is
reachable in both auth modes. Set `SPEISEPLAN_API_TOKEN` (or the add-on's `api_token`
option) to pin your own instead.

| Endpoint | Returns |
|----------|---------|
| `GET /api/v1/info` | `{app, version, instance_id, timezone, utc_offset_seconds, today, days}` |
| `GET /api/v1/plan?days=N` | The planning window (`N` clamped to 1–14, default 7) |
| `GET /api/v1/recipes/{id}/photo` | The recipe photo as image bytes |

`/api/v1/plan` always returns exactly `N` day entries, empty ones included, so callers
can index by offset:

```json
{
  "generated_at": "2026-09-12T18:03:11+02:00",
  "timezone": "Europe/Berlin",
  "today": "2026-09-12",
  "days": [
    {"offset": 0, "date": "2026-09-12", "weekday": "Friday", "meals": [
      {"id": 12, "recipe_id": 7, "name": "Lasagne", "minutes": 45, "tag": "pasta",
       "day": "2026-09-12", "url": "https://example.com/lasagne",
       "image": "/photos/7.webp?v=1757000000", "image_external": false,
       "photo_url": "/api/v1/recipes/7/photo",
       "updated_at": "2026-09-12T08:30:00Z"}
    ]}
  ],
  "unassigned": [],
  "meals": []
}
```

A day can hold more than one meal — there are no breakfast/lunch/dinner slots.
`unassigned` holds meals staged without a day yet, and `meals` is every assigned meal
flat and ordered.

`/api/v1/recipes/{id}/photo` serves locally stored and externally hosted photos alike:
external URLs are fetched server-side (scheme allowlist, `image/*` only, 5 MB cap, 10s
timeout), so clients never have to classify `image` themselves and the token never
reaches a third-party host.

The token only works for `GET` on `/api/` and `/photos/`; everything else still needs a
normal login. An unset token authenticates nothing.

> The instance ID lives in `speiseplan.db`. Restoring a backup with a different database
> changes it, and Home Assistant will then treat this as a new device.

## Build & deploy

Everything except the SQLite db and uploaded photos is embedded in the binary
(static assets, fonts, templates), so deployment is one file plus a data dir.

```sh
just build                       # -> ./speiseplan
# or a fully static cross build:
CGO_ENABLED=0 go build -o speiseplan ./cmd/speiseplan
```

Copy `speiseplan` to an always-on machine (home server / mini PC) and run it:

```sh
SPEISEPLAN_DATA=/var/lib/speiseplan SPEISEPLAN_PASSWORD=ourhousehold ./speiseplan
```

It responds to `SIGINT`/`SIGTERM` with a graceful shutdown. `speiseplan version`
prints the build.

### Releases & self-update (bare-binary deploys)

Releases are cut with **[GoReleaser](https://goreleaser.com)** on a tag push: the
`release` GitHub Actions workflow builds `linux`/`darwin` × `amd64`/`arm64`
binaries and publishes a GitHub release. Each binary bakes in its version and
`owner/repo` (from `GITHUB_REPOSITORY`), so a **versioned** build auto-updates on
startup from GitHub releases and re-execs the new binary.

```sh
git tag v1.3.0 && git push --tags     # -> Actions builds + publishes the release
goreleaser check                       # validate .goreleaser.yaml locally
goreleaser release --snapshot --clean  # local dry-run build
```

At runtime, `SPEISEPLAN_UPDATE_REPO` overrides the baked repo, `SPEISEPLAN_UPDATE_TOKEN`
authenticates (private repos / rate limits), `SPEISEPLAN_UPDATE_HOST` targets GitHub
Enterprise, and `SPEISEPLAN_UPDATE=off` disables updates. Updating is best-effort —
a failed check just logs and keeps the current version running. The Docker image is
a `dev` build and does **not** self-update (update it via image pulls).

### Run as a systemd service

The bare binary runs cleanly under systemd. Keep the binary and data under one
writable dir (`/var/lib/speiseplan`) so auto self-update can rewrite it in place;
the re-exec after an update keeps the same PID, so systemd isn't disturbed.

```sh
# 1. dedicated user + dir
sudo useradd --system --home /var/lib/speiseplan --shell /usr/sbin/nologin speiseplan
sudo mkdir -p /var/lib/speiseplan/data
sudo chown -R speiseplan:speiseplan /var/lib/speiseplan

# 2. get the binary (self-update needs a versioned RELEASE build, not a dev build).
#    Download the latest release for this machine from GitHub:
REPO=ajfriesen/SpeisePlan
TAG=$(curl -fsSL "https://api.github.com/repos/$REPO/releases/latest" | grep '"tag_name"' | head -1 | cut -d'"' -f4)
ARCH=$(uname -m); [ "$ARCH" = x86_64 ] && ARCH=amd64; [ "$ARCH" = aarch64 ] && ARCH=arm64
curl -fsSL "https://github.com/$REPO/releases/download/$TAG/speiseplan_${TAG#v}_linux_$ARCH.tar.gz" | tar xz
#    (or build it yourself in the repo: `just build` -> ./speiseplan; this is a
#     "dev" build that won't self-update)

# install it where the service user can rewrite it (so self-update works)
sudo install -o speiseplan -g speiseplan -m 0755 speiseplan /var/lib/speiseplan/speiseplan

# 3. config (root-owned secret); start from example.env, drop the Docker-only
#    keys (SPEISEPLAN_PORT / PUID / PGID). SPEISEPLAN_DATA is set by the unit.
sudo install -m 0600 example.env /etc/speiseplan.env
sudo editor /etc/speiseplan.env        # set PASSWORD, RP_ID/ORIGIN, UPDATE_REPO, TZ…

# 4. unit + start
sudo cp deploy/speiseplan.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now speiseplan
journalctl -u speiseplan -f
```

The example unit ([`deploy/speiseplan.service`](deploy/speiseplan.service)) runs as
the `speiseplan` user with `ProtectSystem=strict` and `ReadWritePaths=/var/lib/speiseplan`.
Put it behind your TLS-terminating reverse proxy (proxy → `127.0.0.1:8080`); set
`SPEISEPLAN_ADDR=127.0.0.1:8080` in the env file to bind only locally.

### Docker

```sh
cp example.env .env       # edit TZ / SPEISEPLAN_PASSWORD / PUID+PGID
mkdir -p data             # bind-mounted at /data, owned by your user
docker compose build
docker compose up -d      # serves on http://<host>:${SPEISEPLAN_PORT}
```

Import a Mealie export (see below) into the same data volume:

```sh
docker compose run --rm import -wipe   # from ./recipes (unpacked export)
```

### Reachable from both phones (Tailscale)

The two of you don't edit at the same time, so v1 needs no live sync — it just
needs to be reachable. Simplest path:

1. Install [Tailscale](https://tailscale.com) on the server and both phones.
2. Run SpeisePlan on the server (binary or `docker compose up -d`).
3. From a phone on the tailnet, open `http://<server-tailscale-name>:8080`.
4. **Add to Home Screen** — the web app manifest + icons make it launch
   full-screen like a native app.

No public internet exposure required. Set `SPEISEPLAN_PASSWORD` for a shared
password if you want a little extra protection.

## Import from Mealie

Export your Mealie recipes and unpack them into `recipes/` (each recipe as
`recipes/<slug>/<slug>.json`, with optional `<slug>/images/`). Then:

```sh
just import -- -wipe      # imports recipes/ into ./data, clearing any sample seed first
```

`-wipe` starts from a clean slate; without it, re-runs skip recipes whose name
already exists. Ingredients, method, source URL, cook time (best-effort, incl.
German), the first category/tag, and photos are all mapped over.

## Status

Complete: plan/week views, tap-to-stage (scroll-safe), day assignment, recipe
detail (edit + ingredients + method), photos (URL or upload), Mealie import, and a
deployable single binary / Docker image. See `mise-build-plan.md` for the original
spec and the documented v1 non-goals (live cross-device sync, shopping list).
