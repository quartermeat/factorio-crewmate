# Lab-expand worker report

## Changed files

- `mod/script/labrow.lua`: searches the downstream end, upstream end, and sides
  of the powered lab chain for a free lab plus feeder footprint. Every chosen
  feeder points from an existing lab to the new one; blocked candidates are
  skipped before gathering materials. Verification now checks that the feeder
  shares the powered network and actually picks up from the existing lab and
  drops into the new one.
- `directives/lab-expand.json`: connects unpowered inserters as well as labs
  before verification. The host failure showed that a powered new lab can have
  an unpowered feeder.
- `bridge/labgrow_integration_test.go`: requires both observed packs in the new
  lab and research progress after expansion. If construction completed
  `logistics-2` before expansion finished, it resets and requeues that
  technology for this check.
- `docs/lab-expand.md`: describes the placement search and current verb
  registration.

## Checks

- `cd bridge && go test ./...`: PASS.
- `git diff --check`: PASS.
- `cd bridge && CREWMATE_INTEGRATION=1 go test -timeout 90m -run LabGrow -v`:
  BLOCKED before Factorio starts: `listen tcp 127.0.0.1:0: socket: operation
  not permitted`. The worker sandbox denies the test harness's loopback
  listener. The coordinator must run this command on the host.

## Open items

- The prior host integration built a new lab but observed no packs after 80
  minutes. The feeder power and research timing fixes have passed the unit
  suite, but the coordinator still needs to rerun the host integration to
  confirm that packs arrive.

## Artifacts

- No commit or version bump was made.
