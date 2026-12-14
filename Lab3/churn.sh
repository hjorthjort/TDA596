#!/usr/bin/env bash
set -eu
source "$(dirname -- "$0")/cloud.sh"

usage() {
    echo "Usage: $0 [--cloud] [SLOTS [STEPS]]"
    echo "  Randomly join or crash peers in SLOTS extra ports (default 5)."
    echo "  Run for STEPS changes or until Ctrl-C if omitted."
    echo "  FIRST_PORT=4170   Local peer port or first port in the cloud deployment"
    echo "  CHURN_PORT=4180   First extra port (defaults to FIRST_PORT + 10)"
    echo "  CHURN_DELAY=5     Seconds between changes"
    cloud_help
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
    if $cloud; then cloud_cleanup; fi
    rm -rf -- "$run_dir"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

if $cloud; then
    cloud_init "$slots" all
    cloud_forward "$start" "$slots"
    cloud_prepare "$start" "$slots" churn
else
    go build -o "$run_dir/chord" .
    # Keep local interactive peers' stdin open, as in run-ring.sh.
    mkfifo "$run_dir/stdin"
    exec 3<>"$run_dir/stdin"
fi
cd -- "$run_dir"

# Waiting on a background sleep lets the signal traps run even during long delays.
pause_churn() {
    sleep "$1" &
    wait "$!"
}

join_peer() {
    local port=$1 pid attempt line id contact
    # A reused port represents a new peer, with its own position and empty storage.
    id=$(od -An -N 20 -tx1 /dev/urandom | tr -d '[:space:]')
    if $cloud; then
        contact=$(cloud_contact "$first") || exit 1
        if ! cloud_start "$port" -i "0x$id" -ja "${contact%:*}" -jp "${contact#*:}" > "peer-$port.log" 2>&1; then
            cat "peer-$port.log" >&2
            cloud_stop "$((port - start))" reset || exit 1
            return 1
        fi
        peers[port]=live
        echo "Joined ${cloud_ips[port-start]}:$port (screen $cloud_session-$port, ID $id)"
        return
    fi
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
    if $cloud; then
        cloud_stop "$((port - start))" reset
        unset 'peers[port]'
        echo "Crashed ${cloud_ips[port-start]}:$port"
        return
    fi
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

if $cloud; then
    echo "Joining through a reachable cloud peer. Include ports $start-$last in the viewer."
else
    echo "Joining via 127.0.0.1:$first. Include ports $start-$last in the viewer."
fi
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
                echo "Peer $port failed to join." >&2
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
