# syntax=docker/dockerfile:1

# --- build stage ---
FROM golang:1.25-alpine AS build
WORKDIR /src

# Cache module downloads.
COPY go.mod go.sum ./
RUN go mod download

# Build. templ output is gitignored, so generate it here; sqlc output is committed.
COPY . .
RUN go run github.com/a-h/templ/cmd/templ generate ./...
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/speiseplan ./cmd/speiseplan \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/speiseplan-import ./cmd/import

# --- runtime stage ---
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -S speiseplan && adduser -S -G speiseplan speiseplan \
 && mkdir -p /data && chown speiseplan:speiseplan /data

COPY --from=build /out/speiseplan /out/speiseplan-import /usr/local/bin/

USER speiseplan
ENV SPEISEPLAN_ADDR=:8080 \
    SPEISEPLAN_DATA=/data
EXPOSE 8080
VOLUME ["/data"]

# The server. Run the importer with: docker compose run --rm import
ENTRYPOINT ["speiseplan"]
