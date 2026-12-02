# Coal-feed worker report

## Diagnosis

The round-2 host run reached `coal_feed_verify` after building the belt-fed inserter and pole run. The inserter correctly picked up from the belt and dropped into the boiler. Verification still reported zero powered drills and no engine output. It compared both the drills and engine against the electric network ID saved before the new pole run was built. Factorio can renumber electric networks as poles connect, so that snapshot is not a valid verification reference. The pole helper can also skip a blocked waypoint without reporting a broken run.

## Changes

- `mod/script/coalfeed.lua`: verify drill networks against the current nearby steam engine networks. Keep the engine output requirement, but evaluate it on current networks. Tighten the steam-to-drill small-pole spacing from six tiles to four to give the helper more room to nudge around obstacles.
- `directives/coal-feed.json`: match the pole-spacing description to the construction code.
- `bridge/coalfeed_integration_test.go`: on failure, log pole, drill, and steam engine positions and network IDs, statuses, and output. Summarize belts by count to keep the diagnostic readable.

## Checks

- `cd bridge && go test ./...`: passed.
- `git diff --check`: passed.
- `cd bridge && CREWMATE_INTEGRATION=1 go test -timeout 70m -run CoalFeed -v`: blocked before game startup by sandbox listener restriction (`listen tcp 127.0.0.1:0: socket: operation not permitted`).

## Open

The coordinator needs to rerun the host CoalFeed integration test. This worker cannot confirm the full coal loop in the sandbox.

No commit or version bump was made.
