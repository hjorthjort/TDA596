#!/usr/bin/env bash
set -eu

if (( $# < 4 )) || [[ ! $1 =~ ^[a-zA-Z0-9][a-zA-Z0-9_-]*$ || ! $2 =~ ^[1-9][0-9]{0,4}$ ]] ||
    (( $2 + $# - 4 > 65535 )); then
    echo "Usage: $0 SESSION FIRST_PORT KEYFILE|- USER@PUBLIC_IP[,PRIVATE_IP] ..." >&2
    exit 2
fi

session=$1
port=$2
first=$port
key=$3
shift 3
target="=$session:"
# Older printed commands have just the SSH destination, without a private IP.
peers=$port
for peer in "$@"; do
    peers+=" ${peer%%,*}"
done
ssh_path=$(command -v ssh)
# Minimal EC2 images may lack the terminfo entry for tmux-256color.
ssh_args=(/usr/bin/env TERM=screen "$ssh_path" -tt -o BatchMode=yes -o StrictHostKeyChecking=accept-new)
if [[ $key != - ]]; then
    ssh_args+=(-i "$key")
fi

# Keep the peer identity in a pane option, since SSH can change the pane title.
commands=()
live=()
window=
create=(new-session -d -s "$session")
if tmux has-session -t "$target" 2>/dev/null; then
    if [[ $(tmux show-options -qv -t "$target" @chord-peers) != "$peers" ]]; then
        echo "tmux session $session already exists and belongs to another run." >&2
        exit 1
    fi
    create=(new-window -d -t "$target")
    # Older launchers made a separate window per peer. Join those panes without
    # reconnecting SSH, leaving any unrelated windows alone.
    panes=$(tmux list-panes -s -t "$target" -F '#{pane_id} #{window_id} #{window_panes} #{window_name} #{@chord-peer}')
    while read -r pane id count name label; do
        if [[ -z $label && $count == 1 && $name == peer-* ]]; then label=$name; fi
        [[ $label =~ ^peer-([1-9][0-9]{0,4})$ ]] || continue
        p=${BASH_REMATCH[1]}
        (( p >= port && p < port + $# )) || continue
        live[p]=$pane
        if [[ -z $window ]]; then
            window=$id
        elif [[ $id != "$window" ]]; then
            commands+=(join-pane -h -s "$pane" -t "$window" ';' select-layout -t "$window" tiled ';')
        fi
    done <<< "$panes"
fi

# Retile after each split so the next one has room even in a small terminal.
for peer in "$@"; do
    host=${peer%%,*}
    addresses="Public ${host##*@}"
    if [[ $peer == *,* ]]; then addresses+="  Private ${peer#*,}"; fi
    pane=${live[port]-}
    if [[ -z $pane ]]; then
        # Manual deployments open at a shell before the first Screen exists.
        connect=("${ssh_args[@]}" -- "$host" "
            cd '$session/peer' || exit 1
            if screen -ls '$session-$port' | grep -Fq '.$session-$port'; then
                screen -d -r '$session-$port'
            elif [ '$port' = '$first' ]; then
                echo 'First peer. Run ./start.sh to start the ring or rejoin.'
            else
                echo 'Run ./start.sh to join once peer-$first is up.'
            fi
            exec \"\${SHELL:-/bin/bash}\" -il")
        if [[ -z $window ]]; then
            window="${target}=peers"
            commands+=("${create[@]}" -n peers -- "${connect[@]}" ';'
                       set-option -t "$target" @chord-peers "$peers" ';')
        else
            commands+=(split-window -h -t "$window" -- "${connect[@]}" ';'
                       select-layout -t "$window" tiled ';')
        fi
        pane=$window
    fi
    commands+=(set-option -p -t "$pane" @chord-peer "peer-$port" ';'
               set-option -p -t "$pane" @chord-ips "$addresses" ';')
    port=$((port + 1))
done

# The active peer's full addresses stay visible even when the panes are narrow.
commands+=(rename-window -t "$window" peers ';'
           set-option -w -t "$window" pane-border-status top ';'
           set-option -w -t "$window" pane-border-format ' #{@chord-peer}  #{@chord-ips} ' ';'
           set-option -t "$target" status-right-length 80 ';'
           set-option -t "$target" status-right ' #{@chord-peer}  #{@chord-ips} ' ';')
target="${target}=peers"
if [[ -n ${TMUX:-} ]]; then
    commands+=(switch-client -t "$target")
else
    commands+=(attach-session -t "$target")
fi
# Balance the grid once tmux knows the attached terminal's size.
exec tmux "${commands[@]}" ';' select-layout -t "$target" tiled ';' select-pane -t "$target.{top-left}"
