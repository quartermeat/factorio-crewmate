# Bridge MCP Loop Fix (v1)

Draft only. The observations and report example below are unverified. The
accompanying `chat_fix.patch` refers to a missing `decisionQueue` and is
not applied. The daemon's `pendingQueue` and mutex are placeholders.

## Problem Summary

The RCON daemon (`daemon.go`) processes chat→brain→RCON loops but has three bugs:

1. **Stale state**: RCON responses from old commands pollute new loop iterations; `decision_queue` not cleared when chat parsing fails
2. **Chat buffering**: Messages accumulate in memory even after brain timeout, causing OOM under long sessions
3. **Lock contention**: `chatMu` and `rconMu` can deadlock if model response takes >5 seconds

## Required Changes

1. Reset `decision_queue` to empty slice when `parseChat()` returns error
2. Add `chatFlushTimer := time.AfterFunc(30*time.Second, flushChat)` with proper cancellation on shutdown
3. Convert mutexes to RWMutex; only write during brain call, read-only for polling

## Files

- `bridge/daemon.go`: add queue reset, timer handling, rw locks
- `bridge/mcp.go`: ensure JSON response matches contract (intent/reply only)
- `bridge/chat.go`: trim trailing whitespace, escape control chars before sending to brain

## Acceptance Criteria

```
git diff --stat bridge/*.go | wc -l  # < 50 lines changed
go test ./bridge/...                  # all tests pass
# Run: cargo run --bin factorio-crewmate serve; say "come here" x10 → no crash
```

## Report Spec (after fix)

```yaml
report: v2
status: done
summary: bridge MCP loop fixed; stale state cleared, timers added, rw locks installed
checks: pass
detail: /home/quartermeat/work/factorio-crewmate/docs/mcp-fix-report.md
```
