#!/usr/bin/env bash
# Codex pilot: a frontier agent drives Crew directly in a fresh world, and every
# game command it sends is recorded, so a winning run can be turned into a script.
#
#   scripts/pilot.sh world   save + back up the campaign world, stop the scripted
#                            campaign and EPM, host a fresh world (no -campaign)
#   scripts/pilot.sh restart reload the same pilot world on the current code (mod
#                            edits, new verbs), backing up the save first
#   scripts/pilot.sh run     keep a Codex session playing until victory or STOP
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

write_shim() {
    for body in crew mate; do
    cat > "$pilot/bin/$body" <<EOF
#!/usr/bin/env bash
# Recorded entry point for the $body pilot.
set -o pipefail
log="$pilot/actions.jsonl"
out=\$(CREWMATE_RCON_PASSWORD=\$(cat "$state/rcon-password") "$binary" -rcon $rcon -body $body -directives "$repo/directives" "\$@" 2>&1); code=\$?
python3 -c 'import json,sys,time; print(json.dumps({"t":time.strftime("%Y-%m-%dT%H:%M:%S%z"),"body":sys.argv[1],"args":sys.argv[2:-2],"exit":int(sys.argv[-2]),"bytes":len(sys.argv[-1]),"head":sys.argv[-1][:400]}))' "$body" "\$@" "\$code" "\$out" >> "\$log"
printf '%s\n' "\$out"
exit \$code
EOF
    chmod +x "$pilot/bin/$body"
    done
}

case ${1:-} in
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
    CREWMATE_RCON_PASSWORD=$(cat "$state/rcon-password") \
        "$binary" serve -chat=false -data "$state/data" -mods "$state/mods" \
        -rcon "$rcon" -port "$port" -directives "$repo/directives" \
        -personalities "$repo/personalities" > "$state/bridge.log" 2>&1 &
    echo $! > "$pidfile"
    write_shim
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
        -personalities "$repo/personalities" > "$state/bridge.log" 2>&1 &
    echo $! > "$pidfile"
    write_shim
    echo "pilot world reloaded from $save (bridge PID $(cat "$pidfile"))"
    ;;
run)
    write_shim
    rm -f "$pilot/STOP"
    n=0
    while [[ ! -f "$pilot/STOP" ]]; do
        n=$((n + 1))
        log="$pilot/sessions/$(date +%Y%m%d-%H%M%S)-$n.jsonl"
        if [[ $n -eq 1 && ! -f "$pilot/session-started" ]]; then
            touch "$pilot/session-started"
            prompt=$(cat "$repo/docs/PILOT.md")
            (cd "$pilot" && PATH="$pilot/bin:$PATH" codex exec --json --skip-git-repo-check \
                -s workspace-write -c sandbox_mode=\"workspace-write\" -c sandbox_workspace_write.network_access=true -c "sandbox_workspace_write.writable_roots=[\"$pilot\"]" "$prompt") > "$log" 2>&1 || true
        else
            (cd "$pilot" && PATH="$pilot/bin:$PATH" codex exec resume --last --json --skip-git-repo-check \
                -c sandbox_mode=\"workspace-write\" -c sandbox_workspace_write.network_access=true -c "sandbox_workspace_write.writable_roots=[\"$pilot\"]" \
                "Continue playing per docs/PILOT.md (re-read it and journal.md). Do not stop until the game is won.") > "$log" 2>&1 || true
        fi
        if rcon_call exec '/sc rcon.print(tostring(game.finished or game.finished_but_continuing))' 2>/dev/null | grep -q true; then
            echo "victory" > "$pilot/RESULT"; break
        fi
        # Back off when Codex exits fast (usage limit or error) so the loop never spins.
        if [[ $(wc -l < "$log") -lt 20 ]]; then sleep 600; else sleep 10; fi
    done
    ;;
run-mate)
    write_shim
    mkdir -p "$pilot/mate"
    rm -f "$pilot/STOP-MATE"
    n=0
    while [[ ! -f "$pilot/STOP-MATE" && ! -f "$pilot/STOP" ]]; do
        n=$((n + 1))
        log="$pilot/sessions/mate-$(date +%Y%m%d-%H%M%S)-$n.jsonl"
        if [[ $n -eq 1 && ! -f "$pilot/mate/session-started" ]]; then
            touch "$pilot/mate/session-started"
            prompt=$(cat "$repo/docs/PILOT-MATE.md")
            (cd "$pilot/mate" && PATH="$pilot/bin:$PATH" codex exec --json --skip-git-repo-check \
                -s workspace-write -c sandbox_mode=\"workspace-write\" -c sandbox_workspace_write.network_access=true -c "sandbox_workspace_write.writable_roots=[\"$pilot\"]" "$prompt") > "$log" 2>&1 || true
        else
            (cd "$pilot/mate" && PATH="$pilot/bin:$PATH" codex exec resume --last --json --skip-git-repo-check \
                -c sandbox_mode=\"workspace-write\" -c sandbox_workspace_write.network_access=true -c "sandbox_workspace_write.writable_roots=[\"$pilot\"]" \
                "Continue as Mate per docs/PILOT-MATE.md. Read ../journal.md and ../mailbox.md. Keep playing until victory or STOP-MATE.") > "$log" 2>&1 || true
        fi
        if [[ $(wc -l < "$log") -lt 20 ]]; then sleep 600; else sleep 10; fi
    done
    ;;
status)
    [[ -f "$pilot/RESULT" ]] && echo "result: $(cat "$pilot/RESULT")"
    echo "actions: $(wc -l < "$pilot/actions.jsonl" 2>/dev/null || echo 0)"
    tail -3 "$pilot/actions.jsonl" 2>/dev/null || true
    tail -20 "$pilot/journal.md" 2>/dev/null || true
    ;;
*)
    echo "usage: $0 world|restart|run|run-mate|status" >&2; exit 2 ;;
esac
