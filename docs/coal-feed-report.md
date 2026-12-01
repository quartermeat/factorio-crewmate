# Coal-feed worker report

## Changed files

- `directives/coal-feed.json`: selects a radius and starts the boiler scan.
- `mod/script/coalfeed.lua`: selects force boilers without belt-fed inserters, marks two electric drills, an output belt, an inward-facing boiler inserter and a steam-network pole run; splices ordinary `make`, `build_ghosts`, `mine`, `fuel_all` and `power_link` steps; verifies belt refilling and steam generation. Empty boilers receive five mined coal once as bootstrap. A repeat scan is a no-op after all selected boilers are fed.
- `bridge/coalfeed_integration_test.go`: compile check and a fresh peaceful Space Age campaign test. The test builds `red-science-power`, builds the feed, reruns it to check idempotence, and observes forty game minutes without hand insertion.

## Required coordinator integration

The worker-owned paths exclude the two dispatch files. Add these exact entries before tests or gameplay:

In `bridge/directive.go`, add `"coal_feed_scan", "coal_feed_verify"` to the allowed verbs in `Directive.validate`.

In `mod/script/plan.lua`, alongside the existing `require` calls:

```lua
local Coalfeed = require("script.coalfeed")
```

Alongside the other handlers, add:

```lua
HANDLERS.coal_feed_scan = function(plan, body, step)
  local state, detail = Coalfeed.scan(body, plan, step)
  if not state then return fail(plan, detail) end
  record(plan, state, detail)
  if state == "planned" then announce("coal feed: " .. detail .. ".", "goal", "coal-feed") end
  advance(plan)
end

HANDLERS.coal_feed_verify = function(plan, body, step)
  local state, detail = Coalfeed.verify(body, plan, step)
  if state == "waiting" then return end
  if not state then return fail(plan, detail) end
  record(plan, "verified", detail)
  announce("coal feed: " .. detail .. ".", "milestone")
  advance(plan)
end
```

`mod/control.lua` needs no change because `plan.lua` requires the module. The mod changed, so the coordinator should bump `mod/info.json` and restart the test server when integrating.

## Checks

- `cd bridge && go test ./...`: **failed as expected**. `LoadDirectives` rejects `coal_feed_scan` until the coordinator adds the `bridge/directive.go` allowlist entries above. All other failures stem from that shared loader.
- `GOCACHE=/tmp/coalfeed-go-cache go test -run '^TestCoalFeedIntegration$' ./...`: passed (integration test skipped without `CREWMATE_INTEGRATION=1`; Go code compiles).
- `git diff --check`: passed.
- `luac -p mod/script/coalfeed.lua`: unavailable (`luac` not installed).
- `CREWMATE_INTEGRATION=1 go test -timeout 70m -run CoalFeed -v`: not run; requires the dispatch entries before the directive can start.

## Open items

- Integration remains unverified in Factorio until the two coordinator-owned dispatch entries are added. If the live campaign has adjacent chained boilers, this version gives each unfed boiler its own drill and belt route; it does not share an upstream coal line between boilers.
- A failed belt or pole route can leave already marked ghosts from the attempted drill row. The plan stops with a precise error and can be retried after clearing those ghosts.
