#!/usr/bin/env bash
set -euo pipefail

repo=$(cd "$(dirname "$0")/.." && pwd)
state=${CREWMATE_CAMPAIGN_HOME:-"$HOME/.local/share/crewmate-campaign"}
binary="$state/crewmate"
pidfile="$state/bridge.pid"
password_file="$state/rcon-password"
rcon=${CREWMATE_CAMPAIGN_RCON:-127.0.0.1:27016}
port=${CREWMATE_CAMPAIGN_PORT:-34198}
source_mods="$HOME/.factorio/mods"

bridge_running() {
    [[ -f "$pidfile" ]] || return 1
    local pid
    pid=$(cat "$pidfile")
    [[ "$pid" =~ ^[0-9]+$ ]] || return 1
    [[ -r "/proc/$pid/cmdline" ]] || return 1
    tr '\0' ' ' < "/proc/$pid/cmdline" | grep -Fq "$binary serve"
}

launch_bridge() { # extra serve flags...
    CREWMATE_RCON_PASSWORD=$(cat "$password_file") \
        "$binary" serve -campaign -chat=false -data "$state/data" -mods "$state/mods" \
        -rcon "$rcon" -port "$port" -directives "$repo/directives" \
        -personalities "$repo/personalities" "$@" \
        > "$state/bridge.log" 2>&1 &
    echo $! > "$pidfile"
    sleep 1
    if ! bridge_running; then
        echo "Campaign bridge exited during startup:" >&2
        cat "$state/bridge.log" >&2
        exit 1
    fi
    echo "Campaign bridge PID $(cat "$pidfile"); progress: $state/data/campaign-status.json"
}

current_save() {
    local pid
    pid=$(cat "$state/data/server.pid" 2>/dev/null) || return 1
    tr '\0' '\n' < "/proc/$pid/cmdline" 2>/dev/null | grep -A1 -x -- '--start-server' | tail -1
}

wait_stopped() {
    for _ in $(seq 1 60); do bridge_running || return 0; sleep 1; done
    echo "Campaign bridge did not stop within 60 s" >&2
    return 1
}

case ${1:-} in
restart)
    # Save the running world, stop, rebuild, and continue the same world.
    # Use this to deploy a mod or bridge change without losing progress.
    if ! bridge_running; then echo "Campaign bridge is not running; use resume SAVE" >&2; exit 1; fi
    save=$(current_save) || { echo "Cannot find the running server's save" >&2; exit 1; }
    [[ -f "$save" ]] || { echo "Running save not found: $save" >&2; exit 1; }
    CREWMATE_RCON_PASSWORD=$(cat "$password_file") "$binary" -rcon "$rcon" exec "/server-save"
    sleep 3
    cp -p "$save" "${save%.zip}-before-restart-$(date +%Y%m%d-%H%M%S).zip"
    kill -TERM "$(cat "$pidfile")"
    wait_stopped
    (cd "$repo/bridge" && go build -o "$binary" .)
    launch_bridge -resume -save "$save"
    ;;
resume)
    # After a reboot: continue a verified campaign from an explicit save.
    save=${2:-}
    if [[ -z "$save" ]]; then
        echo "usage: $0 resume SAVE.zip   (candidates, newest first:)" >&2
        ls -t "$state"/data/sessions/*/*.zip 2>/dev/null >&2 || true
        exit 2
    fi
    if bridge_running; then echo "Campaign bridge already running" >&2; exit 1; fi
    (cd "$repo/bridge" && go build -o "$binary" .)
    launch_bridge -resume -save "$save"
    ;;
start)
    if bridge_running; then
        echo "Campaign bridge already running: $(cat "$pidfile")" >&2
        exit 1
    fi
    if [[ "$rcon" != 127.0.0.1:27016 || "$port" != 34198 ]]; then
        echo "Campaign requires loopback RCON 27016 and game port 34198" >&2
        exit 1
    fi
    mkdir -p "$state/data" "$state/mods"
    chmod 700 "$state"
    python3 - "$source_mods" "$state/mods" "$repo/mod" <<'PY'
import json
import pathlib
import sys

source, target, crew = map(pathlib.Path, sys.argv[1:])
listing = json.loads((source / "mod-list.json").read_text())
enabled = {entry["name"] for entry in listing["mods"] if entry["enabled"]}
required = {"base", "crewmate", "space-age", "quality", "recycler", "elevated-rails"}
if not required <= enabled:
    sys.exit("Installed mod list must enable " + ", ".join(sorted(required - enabled)))
for name in sorted(enabled - required):
    matches = list(source.glob(name + "_*"))
    if len(matches) != 1:
        sys.exit(f"Cannot stage enabled mod {name}: expected one installed match, found {len(matches)}")
    link = target / matches[0].name
    if link.is_symlink() and link.resolve() == matches[0].resolve():
        continue
    if link.exists() or link.is_symlink():
        sys.exit(f"Refusing to replace campaign mod {link}")
    link.symlink_to(matches[0])
link = target / "crewmate"
if link.is_symlink() and link.resolve() != crew.resolve():
    sys.exit(f"Refusing to replace campaign mod {link}")
if not link.exists():
    link.symlink_to(crew)
(target / "mod-list.json").write_text(json.dumps(listing, indent=2) + "\n")
print("Campaign mods:", ", ".join(sorted(enabled)))
PY
    if [[ ! -f "$password_file" ]]; then
        python3 -c 'import secrets,sys; print(secrets.token_hex(24))' > "$password_file"
        chmod 600 "$password_file"
    fi
    (cd "$repo/bridge" && go build -o "$binary" .)
    if [[ -f "$state/data/campaign-status.json" ]]; then
        mv "$state/data/campaign-status.json" "$state/data/campaign-status-$(date +%s%N).json"
    fi
    launch_bridge
    ;;
status)
    if bridge_running; then echo "bridge: running ($(cat "$pidfile"))"; else echo "bridge: stopped"; fi
    if [[ -f "$state/data/campaign-status.json" ]]; then
        cat "$state/data/campaign-status.json"
    else
        echo "No campaign observation yet."
    fi
    ;;
observe)
    if ! bridge_running; then echo "Campaign bridge is not running" >&2; exit 1; fi
    export CREWMATE_RCON_PASSWORD
    CREWMATE_RCON_PASSWORD=$(cat "$password_file")
    "$binary" -rcon "$rcon" call status
    "$binary" -rcon "$rcon" call plan_status
    ;;
stop)
    if ! bridge_running; then echo "Campaign bridge is not running" >&2; exit 1; fi
    pid=$(cat "$pidfile")
    kill -TERM "$pid"
    echo "Sent SIGTERM to campaign bridge $pid; it will stop its own server."
    ;;
*)
    echo "usage: $0 start|restart|resume SAVE|status|observe|stop" >&2
    exit 2
    ;;
esac
