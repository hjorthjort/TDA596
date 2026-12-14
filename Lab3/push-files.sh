#!/usr/bin/env bash
set -eu
source "$(dirname -- "$0")/cloud.sh"

usage() {
    echo "Usage: $0 [--cloud] [COUNT]"
    echo "  Store COUNT random text files (default 10) and verify them with Lookup."
    echo "  FIRST_PORT=4170   Local peer port or first port in the cloud deployment"
    cloud_help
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
if $cloud; then
    cloud_init 1 all
    contact=$(cloud_contact "$first")
    run_dir=$(mktemp -d "${TMPDIR:-/tmp}/chord-push.XXXXXX")
    trap 'rm -rf -- "$run_dir"' EXIT
    CGO_ENABLED=0 GOOS=linux GOARCH="${cloud_arch[0]}" go test -c -ldflags='-s -w' -tags=chordload -o "$run_dir/push" .
    # Lookups contact the private addresses returned by peers, so run inside the VPC.
    "${cloud_ssh[@]}" -C "${cloud_hosts[0]}" "
        set -e
        dir=\$(mktemp -d ./chord-push.XXXXXX)
        trap 'rm -rf -- \"\$dir\"' EXIT
        cat > \"\$dir/push\"
        chmod 700 \"\$dir/push\"
        \"\$dir/push\" -test.run '^TestPushFiles$' -test.v -file-count $count -peer $contact
    " < "$run_dir/push"
    exit
fi
exec go test -tags=chordload -run '^TestPushFiles$' -count=1 -v . -args \
    -file-count "$count" -peer "127.0.0.1:$first"
