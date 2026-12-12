#!/usr/bin/env bash
set -e

usage() {
    echo "Usage: $0 SIZE"
    echo "  FIRST_PORT=4170   First of SIZE consecutive loopback ports for the peers"
    echo "  WEB_PORT=8080     Viewer port (0 selects an available port)"
    echo "  JOIN_DELAY=4      Seconds between joins (0 starts peers back to back)"
}

if [[ $# == 1 && ( $1 == --help || $1 == -h ) ]]; then
    usage
    exit 0
fi

size=${1:-}
first=${FIRST_PORT:-4170}
web=${WEB_PORT:-8080}
delay=${JOIN_DELAY:-4}
if [[ $# != 1 || ! $size =~ ^[1-9][0-9]{0,4}$ || ! $first =~ ^[1-9][0-9]{0,4}$ ||
      ! $web =~ ^(0|[1-9][0-9]{0,4})$ || ! $delay =~ ^(0|[1-9][0-9]{0,4})$ ]]; then
    usage >&2
    exit 2
fi
last=$(( first + size - 1 ))
if (( last > 65535 || web > 65535 || (first <= web && web <= last) )); then
    echo "Choose peer and viewer ports within 1–65535 with no overlap, or set WEB_PORT=0." >&2
    exit 2
fi

cd -- "$(dirname -- "$0")"
run_dir=$(mktemp -d "${TMPDIR:-/tmp}/chord-ring.XXXXXX")
pids=()
names=()
cleanup() {
    local pid
    for pid in $(jobs -pr) $(jobs -ps); do
        kill "$pid" 2>/dev/null || true
        kill -CONT "$pid" 2>/dev/null || true
    done
    wait
    rm -rf -- "$run_dir"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

go build -o "$run_dir/" . ./cmd/topology
cd -- "$run_dir"

# A peer's interactive CLI exits on EOF. Keep the FIFO open for the entire run.
mkfifo stdin
exec 3<>stdin

check_children() {
    local i
    for i in "${!pids[@]}"; do
        if ! kill -0 "${pids[i]}" 2>/dev/null; then
            echo "${names[i]} exited." >&2
            cat "${names[i]}.log" >&2
            exit 1
        fi
    done
}

start() {
    local name=$1 ready=$2 line attempt pid
    shift 2
    "$@" <&3 3>&- >"$name.log" 2>&1 &
    pid=$!
    pids+=("$pid")
    names+=("$name")
    for ((attempt=0; attempt<300; attempt++)); do
        check_children
        if [[ -f $name.log ]] && IFS= read -r line < "$name.log" && [[ $line == "$ready"* ]]; then
            echo "$line  [$name, PID $pid]"
            return
        fi
        sleep 0.1
    done
    echo "Timed out waiting for $name to start." >&2
    cat "$name.log" >&2
    exit 1
}

start viewer "Open http" ./topology -ports "$first-$last" -web-port "$web"
echo "Press Ctrl-C to stop the viewer and all peers."
start "peer-$first" "Created new" ./chord -a 127.0.0.1 -p "$first"
for ((port=first+1; port<=last; port++)); do
    for ((elapsed=0; elapsed<delay; elapsed++)); do
        check_children
        sleep 1
    done
    start "peer-$port" "Joined ring" ./chord -a 127.0.0.1 -p "$port" -ja 127.0.0.1 -jp "$first"
done

# Peers can now be killed independently to observe the remaining ring.
wait "${pids[0]}" || { cat viewer.log >&2; exit 1; }
