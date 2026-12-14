#!/usr/bin/env bash
set -e

# Strip the launcher-only flag before the shared --cloud option is parsed.
manual=false
args=()
for arg in "$@"; do
    if [[ $arg == --manual ]]; then manual=true; else args+=("$arg"); fi
done
set -- "${args[@]}"
source "$(dirname -- "$0")/cloud.sh"

usage() {
    echo "Usage: $0 [--cloud [--manual]] SIZE"
    echo "  Pass 0 for SIZE to start only the viewer (scans up to 11 ports)."
    echo "  --manual          Prepare cloud hosts and start each peer yourself with ./start.sh"
    echo "  FIRST_PORT=4170   First port to scan or start peers on"
    echo "  WEB_PORT=8080     Viewer port (0 selects an available port)"
    echo "  JOIN_DELAY=4      Seconds between automatic joins (0 starts peers back to back)"
    cloud_help
}

if [[ $# == 1 && ( $1 == --help || $1 == -h ) ]]; then
    usage
    exit 0
fi

size=${1:-}
first=${FIRST_PORT:-4170}
web=${WEB_PORT:-8080}
delay=${JOIN_DELAY:-4}
if [[ $# != 1 || ! $size =~ ^(0|[1-9][0-9]{0,4})$ || ! $first =~ ^[1-9][0-9]{0,4}$ ||
      ! $web =~ ^(0|[1-9][0-9]{0,4})$ || ! $delay =~ ^(0|[1-9][0-9]{0,4})$ ]]; then
    usage >&2
    exit 2
fi
if $manual && { ! $cloud || (( size == 0 )); }; then
    echo "--manual requires --cloud and a positive ring size." >&2
    exit 2
fi
if (( size == 0 )); then
    # Match the standalone viewer's 4170–4180 window at the chosen starting port.
    last=$(( first + 10 > 65535 ? 65535 : first + 10 ))
else
    last=$(( first + size - 1 ))
fi
if (( first > 65535 || last > 65535 || web > 65535 || (first <= web && web <= last) )); then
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
    if $cloud; then cloud_cleanup; fi
    rm -rf -- "$run_dir"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

if $cloud || (( size == 0 )); then
    go build -o "$run_dir/" ./cmd/topology
    exec 3</dev/null
else
    go build -o "$run_dir/" . ./cmd/topology
    # A peer's interactive CLI exits on EOF. Keep the FIFO open for the entire run.
    mkfifo "$run_dir/stdin"
    exec 3<>"$run_dir/stdin"
fi
if $cloud; then
    cloud_init "$size"
    if (( size == 0 && last - first + 1 > ${#cloud_hosts[@]} )); then
        last=$((first + ${#cloud_hosts[@]} - 1))
    fi
    cloud_forward "$first" "$((last - first + 1))"
    if (( size > 0 )); then cloud_prepare "$first" "$size" ring; fi
fi
cd -- "$run_dir"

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

viewer_args=(-ports "$first-$last" -web-port "$web")
if $cloud; then
    for i in "${!cloud_ips[@]}"; do
        viewer_args+=(-public-ip "${cloud_ips[i]}=${cloud_hosts[i]##*@}")
    done
fi
start viewer "Open http" ./topology "${viewer_args[@]}"
if (( size == 0 )); then
    echo "Press Ctrl-C to stop the viewer."
elif $manual; then
    echo "Prepared $size cloud hosts. No Chord peers have started."
    echo "Run ./start.sh --create in any one pane, then ./start.sh in each other pane when ready."
    echo "Keep this launcher open. Ctrl-C here stops the viewer and all peers."
    cloud_attach_command
else
    echo "Press Ctrl-C to stop the viewer and all peers."
    if $cloud; then
        cloud_start "$first"
    else
        start "peer-$first" "Created new" ./chord -a 127.0.0.1 -p "$first"
    fi
    for ((port=first+1; port<=last; port++)); do
        for ((elapsed=0; elapsed<delay; elapsed++)); do
            check_children
            sleep 1
        done
        if $cloud; then
            cloud_start "$port" -ja "${cloud_ips[0]}" -jp "$first"
        else
            start "peer-$port" "Joined ring" ./chord -a 127.0.0.1 -p "$port" -ja 127.0.0.1 -jp "$first"
        fi
    done
    if $cloud; then cloud_attach_command; fi
fi

# Peers can now be killed independently to observe the remaining ring.
wait "${pids[0]}" || { cat viewer.log >&2; exit 1; }
