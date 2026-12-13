#!/usr/bin/env bash
set -eu

usage() {
    echo "Usage: $0 [COUNT]"
    echo "  Store COUNT random text files (default 10) and verify them with Lookup."
    echo "  FIRST_PORT=4170   Port of an existing Chord peer on 127.0.0.1"
}

if [[ $# == 1 && ( $1 == --help || $1 == -h ) ]]; then
    usage
    exit 0
fi

count=${1-10}
first=${FIRST_PORT-4170}
if [[ $# -gt 1 || ! $count =~ ^[1-9][0-9]*$ || ! $first =~ ^[1-9][0-9]{0,4}$ ]] || (( first > 65535 )); then
    usage >&2
    exit 2
fi

cd -- "$(dirname -- "$0")"
# Compile the opt-in driver alongside the peer so it uses the CLI's actual store and lookup paths.
exec go test -tags=chordload -run '^TestPushFiles$' -count=1 -v . -args \
    -file-count "$count" -peer "127.0.0.1:$first"
