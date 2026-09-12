#!/bin/sh
# Docker entrypoint. Two extra jobs over plain `exec speiseplan`:
#  1. Home Assistant add-on support: if /data/options.json exists, map the
#     add-on options to SPEISEPLAN_* env vars and hard-disable self-update.
#  2. If started as root (HA add-ons; plain `docker run`), fix /data
#     ownership and drop to the speiseplan user. If started with --user
#     (docker-compose PUID/PGID setups), we are not root and just exec.
set -eu

OPTIONS=/data/options.json

if [ -f "$OPTIONS" ]; then
    export SPEISEPLAN_UPDATE=off

    val="$(jq -r '.password // empty' "$OPTIONS")"
    [ -n "$val" ] && export SPEISEPLAN_PASSWORD="$val"

    val="$(jq -r '.api_token // empty' "$OPTIONS")"
    [ -n "$val" ] && export SPEISEPLAN_API_TOKEN="$val"

    val="$(jq -r '.timezone // empty' "$OPTIONS")"
    [ -n "$val" ] && export TZ="$val"
fi

if [ "$(id -u)" = "0" ]; then
    if [ "$(stat -c %u /data)" != "$(id -u speiseplan)" ]; then
        chown -R speiseplan:speiseplan /data
    fi
    exec su-exec speiseplan:speiseplan "$@"
fi

exec "$@"
