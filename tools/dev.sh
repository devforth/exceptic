#!/usr/bin/env bash
# `make dev`: everything at http://localhost:$PORT (8000 by default) in one terminal. Vite serves
# the web app there with hot reload and sends the Go server's own addresses (API, ingest, MCP,
# OAuth, health) to the server, which listens on the next port. Ctrl+C stops both; when one of
# them exits, the other is stopped too. After a change in Go, run it again.
# DEV_CPUS and DEV_MEMORY (e.g. 2 and 500M, in .env.local) run the server within those limits,
# as in a container with --cpus and --memory (a systemd scope; Linux with systemd only).
set -u

set -a
[ -f .env ] && . ./.env
[ -f .env.local ] && . ./.env.local
set +a

port=${PORT:-8000}
server_port=$((port + 1))

go build -o bin/exceptic-dev ./cmd/exceptic || exit 1

limits=()

if [ -n "${DEV_CPUS:-}${DEV_MEMORY:-}" ]; then
	if ! command -v systemd-run >/dev/null; then
		echo "DEV_CPUS/DEV_MEMORY need systemd-run" >&2
		exit 1
	fi

	limits=(systemd-run --user --scope --quiet --collect)
	[ -n "${DEV_CPUS:-}" ] && limits+=(-p "CPUQuota=$((DEV_CPUS * 100))%")
	[ -n "${DEV_MEMORY:-}" ] && limits+=(-p "MemoryMax=$DEV_MEMORY" -p MemorySwapMax=0)
	echo "server limits: ${DEV_CPUS:-any} CPUs, ${DEV_MEMORY:-any} memory"
fi

PORT=$server_port "${limits[@]}" bin/exceptic-dev &
server=$!
(cd web && EXCEPTIC_URL="http://localhost:$server_port" exec pnpm dev --port "$port" --strictPort) &
app=$!

trap 'kill "$server" "$app" 2>/dev/null; wait 2>/dev/null' EXIT INT TERM

wait -n "$server" "$app"
