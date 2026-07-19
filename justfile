_default:
    @just --list

# Generate Go code from .templ files and sqlc queries
generate:
    templ generate ./...
    sqlc generate

# Wipe and reseed the dev database with sample recipes
seed:
    go run ./cmd/seed

# Import a Mealie export (unpacked to recipes/<slug>/<slug>.json). Use -wipe for a clean slate.
import *ARGS:
    go run ./cmd/import {{ARGS}}

# Tidy go.mod / go.sum
tidy: generate
    go mod tidy

# Build the single binary
build: generate
    go build -o mise ./cmd/mise

# Build and run on :8080
run: build
    ./mise

# Live-reload dev loop (regenerate templ + rerun on change)
dev:
    templ generate --watch --cmd "go run ./cmd/mise"

# Remove build output and generated templ code
clean:
    rm -f mise
    find . -name '*_templ.go' -delete
