#!/usr/bin/env bash
set -eu

usage() {
    echo "Usage: $0 [SLOTS [STEPS]]"
    echo "  Randomly join or crash peers in SLOTS extra ports (default 5)."
    echo "  Run for STEPS changes or until Ctrl-C if omitted."
    echo "  FIRST_PORT=4170   Existing loopback peer to join through"
    echo "  CHURN_PORT=4180   First extra port (defaults to FIRST_PORT + 10)"
    echo "  CHURN_DELAY=5     Seconds between changes"
}

if [[ $# == 1 && ( $1 == --help || $1 == -h ) ]]; then
    usage
    exit 0
fi

slots=${1-5}
steps=${2-0}
first=${FIRST_PORT-4170}
delay=${CHURN_DELAY-5}
if [[ $# -gt 2 || ! $slots =~ ^[1-9][0-9]{0,4}$ || ! $first =~ ^[1-9][0-9]{0,4}$ ||
      ! $delay =~ ^(0|[1-9][0-9]{0,4})$ || ( $# == 2 && ! $steps =~ ^[1-9][0-9]{0,8}$ ) ]]; then
    usage >&2
    exit 2
fi
start=${CHURN_PORT-$((first + 10))}
if [[ ! $start =~ ^[1-9][0-9]{0,4}$ ]] || (( first > 65535 || start + slots - 1 > 65535 )); then
    echo "Choose ports within 1–65535." >&2
    exit 2
fi
last=$((start + slots - 1))
if (( start <= first && first <= last )); then
    echo "Choose extra ports that exclude the existing peer on $first." >&2
    exit 2
fi

cd -- "$(dirname -- "$0")"
run_dir=$(mktemp -d "${TMPDIR:-/tmp}/chord-churn.XXXXXX")
cleanup() {
    local pid
    for pid in $(jobs -pr) $(jobs -ps); do
        kill -KILL "$pid" 2>/dev/null || true
    done
    wait 2>/dev/null || true
    rm -rf -- "$run_dir"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

go build -o "$run_dir/chord" .
cd -- "$run_dir"
# Keep the interactive peers' stdin open, as in run-ring.sh.
mkfifo stdin
exec 3<>stdin

# Waiting on a background sleep lets the signal traps run even during long delays.
pause_churn() {
    sleep "$1" &
    wait "$!"
}

join_peer() {
    local port=$1 pid attempt line id
    # A reused port represents a new peer, with its own position and empty storage.
    id=$(od -An -N 20 -tx1 /dev/urandom | tr -d '[:space:]')
    mkdir "peer-$port" || exit 1
    : > "peer-$port.log"
    (
        cd "peer-$port" || exit 1
        exec ../chord -a 127.0.0.1 -p "$port" -i "0x$id" -ja 127.0.0.1 -jp "$first"
    ) <&3 3>&- > "peer-$port.log" 2>&1 &
    pid=$!
    for ((attempt=0; attempt<300; attempt++)); do
        if ! kill -0 "$pid" 2>/dev/null; then
            wait "$pid" 2>/dev/null || true
            cat "peer-$port.log" >&2
            rm -rf -- "peer-$port"
            return 1
        fi
        if IFS= read -r line < "peer-$port.log" && [[ $line == "Joined ring"* ]]; then
            peers[port]=$pid
            echo "Joined 127.0.0.1:$port (PID $pid, ID $id)"
            return
        fi
        sleep 0.1
    done
    echo "Timed out waiting for peer $port to join." >&2
    exit 1
}

crash_peer() {
    local port=$1 pid=${peers[$1]}
    # Only signal a job still owned by this shell. Never look up PIDs by port.
    if ! jobs -pr | grep -qx "$pid"; then
        echo "Peer $port exited unexpectedly." >&2
        cat "peer-$port.log" >&2
        exit 1
    fi
    kill -KILL "$pid"
    wait "$pid" 2>/dev/null || true
    unset 'peers[port]'
    rm -rf -- "peer-$port"
    echo "Crashed 127.0.0.1:$port (PID $pid)"
}

echo "Joining via 127.0.0.1:$first. Include ports $start-$last in the viewer."
echo "Press Ctrl-C to stop the extra peers."
peers=()
for ((step=1; steps == 0 || step <= steps; step++)); do
    live=()
    free=()
    for ((port=start; port<=last; port++)); do
        if [[ -n ${peers[port]-} ]]; then
            live+=("$port")
        else
            free+=("$port")
        fi
    done
    if (( ${#live[@]} == 0 || (${#free[@]} > 0 && RANDOM % 2 == 0) )); then
        port=${free[RANDOM % ${#free[@]}]}
        # A recently crashed peer can still be in the surviving nodes' routing tables.
        retries=0
        until join_peer "$port"; do
            if ! grep -q '^Error: join failed:' "peer-$port.log"; then
                echo "Peer $port failed to join via $first." >&2
                exit 1
            fi
            if (( retries >= 2 )); then
                echo "Peer $port failed to join after three attempts." >&2
                if (( steps > 0 )); then exit 1; fi
                break
            fi
            retries=$((retries + 1))
            echo "Retrying peer $port after two seconds of stabilization ($retries/2)." >&2
            pause_churn 2
        done
    else
        crash_peer "${live[RANDOM % ${#live[@]}]}"
    fi
    if (( step != steps )); then
        pause_churn "$delay"
    fi
done
