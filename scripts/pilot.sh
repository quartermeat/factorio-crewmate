#!/usr/bin/env bash
# Codex pilot: a frontier agent drives Crew directly in a fresh world, and every
# game command it sends is recorded, so a winning run can be turned into a script.
#
#   scripts/pilot.sh world   save + back up the campaign world, stop the scripted
#                            campaign and EPM, host a fresh world (no -campaign)
#   scripts/pilot.sh restart reload the same pilot world on the current code (mod
#                            edits, new verbs), backing up the save first
#   scripts/pilot.sh watch   supervise the desktop viewer without restarting the game
#   scripts/pilot.sh run     keep a Codex session playing until victory or STOP
#   scripts/pilot.sh run-carl  local Carl pilots the existing world (no server restart)
#   scripts/pilot.sh run-guard  a second local Carl protects the base on the Guard body
#   PILOT_AGENT=claude scripts/pilot.sh run|run-mate   Claude pilots (usage-limit fallback)
#   scripts/pilot.sh status  pilot state, last actions, hand-craft ledger
#
# Recording: $pilot/actions.jsonl (every crew command, args, exit, output size),
# $pilot/sessions/*.jsonl (Codex --json event streams), $pilot/journal.md (the
# pilot's own notes). Stop: touch $pilot/STOP.
set -euo pipefail

repo=$(cd "$(dirname "$0")/.." && pwd)
state=${CREWMATE_CAMPAIGN_HOME:-"$HOME/.local/share/crewmate-campaign"}
pilot=${CREWMATE_PILOT_HOME:-"$HOME/.local/state/factorio-pilot"}
binary="$state/crewmate"
pidfile="$state/bridge.pid"
rcon=127.0.0.1:27016
port=34198
mkdir -p "$pilot/bin" "$pilot/sessions"

rcon_call() { CREWMATE_RCON_PASSWORD=$(cat "$state/rcon-password") "$binary" -rcon "$rcon" "$@"; }

# The owner watches over VNC: every world start or restart reconnects the viewer's game
# client (owner ruling 2026-12-09). It waits for RCON, closes the stale client, and starts
# a fresh one on the existing private display. Skipped quietly when no viewer is installed.
viewer=${PILOT_VIEWER:-"$HOME/worktrees/factorio-live-view/scripts/factorio-view.py"}
start_watch() {
    (cd "$repo/bridge" && go build -o "$pilot/bin/" ./cmd/factorio-watch ./cmd/factorio-play) || return 1
    # Play's stop hook starts the newly built monitor when the player exits.
    if [[ ${1:-} != restart && $("$pilot/bin/factorio-play" status) != 0 ]]; then return 0; fi
    systemctl --user stop factorio-watch-monitor.service 2>/dev/null || true
    if [[ ${1:-} == restart ]]; then
        systemctl --user stop factorio-watch-local.service 2>/dev/null || true
    fi
    systemd-run --user --unit=factorio-watch-monitor --working-directory="$pilot/bin" -p Restart=always -p RestartSec=10 "$pilot/bin/factorio-watch"
}

restart_viewer() {
    [[ -f "$viewer" ]] || { echo "no viewer at $viewer; skipping" >&2; return 0; }
    for _ in $(seq 1 90); do rcon_call exec "/sc rcon.print(1)" >/dev/null 2>&1 && break; sleep 2; done
    pkill -TERM -f "factorio-view/client/config.ini" 2>/dev/null || true
    for _ in $(seq 1 20); do pgrep -f "factorio-view/client/config.ini" >/dev/null || break; sleep 1; done
    systemd-run --user --unit "factorio-client-local-$(date +%s)" -p Type=oneshot -p RemainAfterExit=yes \
        /usr/bin/python3 "$viewer" client --mods "$state/mods" --width 858 --height 696 >/dev/null 2>&1 \
        && echo "viewer client relaunched" || echo "viewer relaunch failed; run: python3 $viewer client --mods $state/mods" >&2
    start_watch restart || echo "viewer monitor failed" >&2
    # The Next and Play camera controls pinned to the viewer (owner request 2026-12-09).
    pkill -TERM -f "^/usr/bin/python3 .*/camera_button[.]py" 2>/dev/null || true
    systemd-run --user --unit "factorio-camera-button-$(date +%s)" -p "ExecStopPost=/usr/bin/python3 $repo/scripts/camera_button.py --lock" \
        /usr/bin/python3 "$repo/scripts/camera_button.py" >/dev/null 2>&1 \
        && echo "camera button started" || echo "camera button failed; run: python3 $repo/scripts/camera_button.py" >&2
}

write_shim() {
    for body in crew mate; do
    cat > "$pilot/bin/$body.new" <<EOF
#!/usr/bin/env bash
# Recorded entry point for the $body pilot.
set -o pipefail
# "BODY wait N": pause N seconds (max 300) between polls while plans run in game time.
# Mate also sees new EPM orders after each command, and they cut a wait short.
orders() { [[ $body == mate ]] && python3 "$repo/scripts/pilot_orders.py" "$pilot" "\$@" >&2; }
if [[ $body == mate && \${1:-} == reply ]]; then shift; exec python3 "$repo/scripts/pilot_orders.py" "$pilot" --reply "\$@"; fi
if [[ \${1:-} == wait ]]; then
  for (( left = \${2:-60} > 300 ? 300 : \${2:-60}; left > 0; left -= 5 )); do
    orders --peek && break
    sleep "\$(( left < 5 ? left : 5 ))"
  done
  orders; exit 0
fi
# "BODY chain ITEM [COUNT]": read-only plan from raw resources up to the assembler that makes ITEM.
if [[ \${1:-} == chain ]]; then shift; exec python3 "$repo/scripts/chain.py" $body "\$@"; fi
log="$pilot/actions.jsonl"
if ! refusal=\$(python3 "$repo/scripts/pilot_guard.py" "$pilot" $body check "\$@"); then
  python3 -c 'import json,sys,time; print(json.dumps({"t":time.strftime("%Y-%m-%dT%H:%M:%S%z"),"body":sys.argv[1],"args":sys.argv[3:],"exit":3,"refused":sys.argv[2]}))' "$body" "\$refusal" "\$@" >> "\$log"
  printf '%s\n' "\$refusal" >&2; exit 3
fi
out=\$(CREWMATE_RCON_PASSWORD=\$(cat "$state/rcon-password") "$binary" -rcon $rcon -body $body -directives "$repo/directives" "\$@" 2>&1); code=\$?
python3 -c 'import json,sys,time; print(json.dumps({"t":time.strftime("%Y-%m-%dT%H:%M:%S%z"),"body":sys.argv[1],"args":sys.argv[2:-2],"exit":int(sys.argv[-2]),"bytes":len(sys.argv[-1]),"head":sys.argv[-1][:400]}))' "$body" "\$@" "\$code" "\$out" >> "\$log"
[[ \$code == 0 ]] && python3 "$repo/scripts/pilot_guard.py" "$pilot" $body spent "\$@"
printf '%s\n' "\$out"
orders
exit \$code
EOF
    chmod +x "$pilot/bin/$body.new" && mv "$pilot/bin/$body.new" "$pilot/bin/$body"
    done
}

# drive DIR MARKER BRIEF CONTINUE LOG: one pilot session, by Codex (default) or
# Claude (PILOT_AGENT=claude, the usage-limit fallback). Each agent keeps its own
# session marker so a switch starts fresh from the brief, the journal and the mailbox.
agent=${PILOT_AGENT:-codex}
drive() {
    local dir=$1 marker=$2 brief=$3 cont=$4 log=$5 first=0
    if [[ ! -f "$dir/$marker-$agent" ]]; then touch "$dir/$marker-$agent"; first=1; fi
    local opening
    opening=$(cat "$repo/docs/nauvis-opening.md")
    cont+=$'\n\n'"$opening"
    if [[ $agent == claude ]]; then
        local prompt=$cont
        [[ $first -eq 1 ]] && prompt="$(cat "$brief")

$opening

You take over this body from an earlier pilot whose run stopped. Read the journal and mailbox first, then continue. Use \`crew wait 60\` (or \`mate wait 60\`) to pause between polls."
        local resume=(); [[ $first -eq 0 ]] && resume=(--continue)
        (cd "$dir" && PATH="$pilot/bin:$PATH" claude -p "${resume[@]}" --model "${PILOT_MODEL:-sonnet}" \
            --output-format stream-json --verbose --add-dir "$pilot" "$repo" \
            --allowedTools "Bash(crew:*)" "Bash(mate:*)" "Bash(cat:*)" "Bash(tail:*)" "Bash(head:*)" "Bash(grep:*)" "Bash(date:*)" "Bash(wc:*)" Read Write Edit Grep Glob -- \
            "$prompt") > "$log" 2>&1 || true
    elif [[ $first -eq 1 ]]; then
        (cd "$dir" && PATH="$pilot/bin:$PATH" codex exec --json --skip-git-repo-check \
            -s workspace-write -c sandbox_mode=\"workspace-write\" -c sandbox_workspace_write.network_access=true -c "sandbox_workspace_write.writable_roots=[\"$pilot\"]" "$(cat "$brief")

$opening") > "$log" 2>&1 || true
    else
        (cd "$dir" && PATH="$pilot/bin:$PATH" codex exec resume --last --json --skip-git-repo-check \
            -c sandbox_mode=\"workspace-write\" -c sandbox_workspace_write.network_access=true -c "sandbox_workspace_write.writable_roots=[\"$pilot\"]" "$cont") > "$log" 2>&1 || true
    fi
}

# Pause between sessions. A short log means a usage limit or an error, so back off and
# never spin -- unless the session ended cleanly, which is only a short turn.
pause() {
    local log=$1 left=10
    if [[ $(wc -l < "$log") -lt 20 ]]; then
        left=600
        tail -n 1 "$log" | grep -q '"subtype":"success"' && tail -n 1 "$log" | grep -q '"is_error":false' && left=60
    fi
    while [[ $left -gt 0 ]]; do
        sleep $(( left < 5 ? left : 5 )); left=$(( left - 5 ))
        # A new EPM order ends a clean pause early; a real back-off runs its full course.
        if [[ $left -le 60 ]] && python3 "$repo/scripts/pilot_orders.py" "$pilot" --peek; then break; fi
    done
}

# Serialize campaign lifecycle changes with Play. Close the lock descriptor
# in the background bridge so it cannot block Play for the entire campaign.
if [[ ${1:-} =~ ^(world|restart|watch)$ ]]; then
    exec 8>"$pilot/play.lock"
    flock 8
    if [[ $1 != watch && -x "$pilot/bin/factorio-play" ]]; then
        mode=$("$pilot/bin/factorio-play" status)
        if [[ $mode != 0 ]]; then
            systemctl --user stop factorio-play.service
        fi
    fi
fi

case ${1:-} in
watch) start_watch ;;
world)
    systemctl --user stop factorio-victory-epm.service || true
    systemctl --user disable factorio-victory-epm.service 2>/dev/null || true
    if [[ -f "$pidfile" ]] && kill -0 "$(cat "$pidfile")" 2>/dev/null; then
        rcon_call exec "/server-save" || true
        sleep 3
        save=$(tr '\0' '\n' < "/proc/$(cat "$state/data/server.pid")/cmdline" | grep -A1 -x -- '--start-server' | tail -1 || true)
        [[ -n "$save" && -f "$save" ]] && cp -p "$save" "${save%.zip}-before-pilot-$(date +%Y%m%d-%H%M%S).zip"
        kill -TERM "$(cat "$pidfile")"
        for _ in $(seq 1 60); do kill -0 "$(cat "$pidfile")" 2>/dev/null || break; sleep 1; done
    fi
    (cd "$repo/bridge" && go build -o "$binary" .)
    # Agents play slowly; a quarter of vanilla time-based evolution (owner ruling 2026-12-09).
    CREWMATE_RCON_PASSWORD=$(cat "$state/rcon-password") \
        "$binary" serve -chat=false -data "$state/data" -mods "$state/mods" \
        -map-settings "${PILOT_MAP_SETTINGS:-$repo/ops/pilot/map-settings.json}" \
        -rcon "$rcon" -port "$port" -directives "$repo/directives" \
        -personalities "$repo/personalities" > "$state/bridge.log" 2>&1 8>&- &
    echo $! > "$pidfile"
    write_shim
    restart_viewer
    echo "pilot world hosting (bridge PID $(cat "$pidfile")); shims: $pilot/bin/crew $pilot/bin/mate"
    ;;
restart)
    save=$(tr '\0' '\n' < "/proc/$(cat "$state/data/server.pid")/cmdline" | grep -A1 -x -- '--start-server' | tail -1)
    [[ -f "$save" ]] || { echo "running save not found" >&2; exit 1; }
    rcon_call exec "/server-save"
    sleep 3
    cp -p "$save" "${save%.zip}-before-restart-$(date +%Y%m%d-%H%M%S).zip"
    kill -TERM "$(cat "$pidfile")"
    for _ in $(seq 1 60); do kill -0 "$(cat "$pidfile")" 2>/dev/null || break; sleep 1; done
    (cd "$repo/bridge" && go build -o "$binary" .)
    CREWMATE_RCON_PASSWORD=$(cat "$state/rcon-password") \
        "$binary" serve -chat=false -save "$save" -data "$state/data" -mods "$state/mods" \
        -rcon "$rcon" -port "$port" -directives "$repo/directives" \
        -personalities "$repo/personalities" > "$state/bridge.log" 2>&1 8>&- &
    echo $! > "$pidfile"
    write_shim
    restart_viewer
    echo "pilot world reloaded from $save (bridge PID $(cat "$pidfile"))"
    ;;
run)
    exec 9>"$pilot/crew-controller.lock"
    flock -n 9 || { echo "Crew already has a pilot" >&2; exit 1; }
    write_shim
    rm -f "$pilot/STOP"
    n=0
    while [[ ! -f "$pilot/STOP" ]]; do
        n=$((n + 1))
        log="$pilot/sessions/$(date +%Y%m%d-%H%M%S)-$n.jsonl"
        drive "$pilot" session-started "$repo/docs/PILOT.md" \
            "Continue playing per docs/PILOT.md (re-read it, journal.md and mailbox.md). Do not stop until the game is won." "$log"
        if rcon_call exec '/sc rcon.print(tostring(game.finished or game.finished_but_continuing))' 2>/dev/null | grep -q true; then
            echo "victory" > "$pilot/RESULT"; break
        fi
        pause "$log"
    done
    ;;
run-carl)
    exec 9>"$pilot/crew-controller.lock"
    flock -n 9 || { echo "Crew already has a pilot" >&2; exit 1; }
    [[ ! -e "$pilot/STOP" ]] || { echo "STOP exists; waiting for explicit resume" >&2; exit 0; }
    exec python3 "$repo/scripts/pilot_carl.py"
    ;;
run-guard)
    exec 9>"$pilot/guard-controller.lock"
    flock -n 9 || { echo "Guard already has a pilot" >&2; exit 1; }
    [[ ! -e "$pilot/STOP" ]] || { echo "STOP exists; waiting for explicit resume" >&2; exit 0; }
    PILOT_ROLE=guard exec python3 "$repo/scripts/pilot_carl.py"
    ;;
run-mate)
    write_shim
    mkdir -p "$pilot/mate"
    rm -f "$pilot/STOP-MATE"
    n=0
    while [[ ! -f "$pilot/STOP-MATE" && ! -f "$pilot/STOP" ]]; do
        n=$((n + 1))
        log="$pilot/sessions/mate-$(date +%Y%m%d-%H%M%S)-$n.jsonl"
        drive "$pilot/mate" session-started "$repo/docs/PILOT-MATE.md" \
            "Continue as Mate per docs/PILOT-MATE.md. Read ../journal.md and ../mailbox.md. Keep playing until victory or STOP-MATE." "$log"
        pause "$log"
    done
    ;;
status)
    [[ -f "$pilot/RESULT" ]] && echo "result: $(cat "$pilot/RESULT")"
    echo "actions: $(wc -l < "$pilot/actions.jsonl" 2>/dev/null || echo 0)"
    tail -3 "$pilot/actions.jsonl" 2>/dev/null || true
    tail -20 "$pilot/journal.md" 2>/dev/null || true
    ;;
*)
    echo "usage: $0 world|restart|watch|run|run-carl|run-mate|status" >&2; exit 2 ;;
esac
