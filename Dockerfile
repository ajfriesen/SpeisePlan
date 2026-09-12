# syntax=docker/dockerfile:1

# --- build stage ---
FROM golang:1.25-alpine AS build
ARG VERSION=dev
WORKDIR /src

# Cache module downloads.
COPY go.mod go.sum ./
RUN go mod download

# Build. templ output is gitignored, so generate it here; sqlc output is committed.
# The @version suffix matters: without it the CLI resolves inside this module and
# needs go.sum entries for its own deps, which go mod tidy prunes. Keep in sync
# with the templ version in go.mod.
COPY . .
RUN go run github.com/a-h/templ/cmd/templ@v0.3.1020 generate ./...
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/speiseplan ./cmd/speiseplan \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/speiseplan-import ./cmd/import

# --- runtime stage ---
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata jq su-exec \
 && addgroup -S speiseplan && adduser -S -G speiseplan speiseplan \
 && mkdir -p /data && chown speiseplan:speiseplan /data

COPY --from=build /out/speiseplan /out/speiseplan-import /usr/local/bin/
COPY deploy/docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh

# No USER: the entrypoint chowns /data and drops to speiseplan itself,
# so root-owned bind mounts (e.g. Home Assistant add-on data) still work.
# Self-update is off by default; in-container updates don't survive recreation.
ENV SPEISEPLAN_ADDR=:8080 \
    SPEISEPLAN_DATA=/data \
    SPEISEPLAN_UPDATE=off
EXPOSE 8080
VOLUME ["/data"]

# The server. Run the importer with: docker compose run --rm import
ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh"]
CMD ["speiseplan"]
