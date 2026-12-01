# Lab-expand worker report

## Changed files

- `directives/lab-expand.json`: one-lab expansion using existing smelt, make,
  ghost building, and power connection steps.
- `mod/script/labrow.lua`: discovers the powered lab chain's end, checks the
  extension footprint, creates lab and inserter ghosts, and verifies the built
  lab and feeder.
- `cmd/factorio-victory-epm/supervisor.go`: requests the directive in place of
  a science-line hold; caps at 12 placed labs and suppresses a failed attempt
  until the lab count changes.
- `cmd/factorio-victory-epm/supervisor_test.go`: request, cap, failure, and
  completion coverage.
- `bridge/labgrow_integration_test.go`: compile and fresh-world integration
  coverage; no item grants or real machine creation.
- `docs/lab-expand.md`: behavior and validation notes.

## Checks

- `cd cmd/factorio-victory-epm && go test ./...`: PASS.
- `cd bridge && go test ./...`: FAIL. One run reached directive validation and
  reported `lab-expand.json: step 2: nothing knows how to "lab_expand_prepare"`.
  A later run with `GOCACHE=/tmp/labgrow-go-cache` stopped earlier because this
  sandbox denies the loopback listener used by `TestOllamaBrainSendsTheSharedPrompt`.
- `cd bridge && GOCACHE=/tmp/labgrow-go-cache go test -run '^$' ./...`: PASS;
  the bridge package and new integration test compile.
- `git diff --check`: PASS.
- `CREWMATE_INTEGRATION=1 go test -timeout 90m -run LabGrow -v`: not run;
  it needs the two registration edits below before it can compile/run.

## Required coordinator integration

Add this require among the imports at the top of `mod/script/plan.lua`:

```lua
local Labrow = require("script.labrow")
```

Add these handlers after `local HANDLERS = {}` in `mod/script/plan.lua`:

```lua
HANDLERS.lab_expand_prepare = function(plan, body, step)
  local site, err = Labrow.locate(body, step.radius)
  if not site then return fail(plan, err) end
  plan.lab_expand = site
  record(plan, "found", string.format("fed lab row of %d; next lab at %.1f,%.1f",
    site.length, site.lab.x, site.lab.y))
  announce(string.format("extending the powered row of %d labs at %.1f,%.1f.",
    site.length, site.lab.x, site.lab.y), "goal", "lab-expand")
  advance(plan)
end

HANDLERS.lab_expand_mark = function(plan, body, step)
  local site = plan.lab_expand
  if not site then return fail(plan, "lab row extension site was not found") end
  local marked, err = Labrow.mark(body, site)
  if not marked then return fail(plan, err) end
  plan.anchor = site.previous
  plan.site = {{site.lab.x - 8, site.lab.y - 8}, {site.lab.x + 8, site.lab.y + 8}}
  record(plan, "marked", "new lab and lab-to-lab feeder ghosts")
  advance(plan)
end

HANDLERS.lab_expand_verify = function(plan, body, step)
  local site = plan.lab_expand
  if not site then return fail(plan, "lab row extension site was not found") end
  local detail, err = Labrow.verify(body, site)
  if not detail then return fail(plan, err) end
  record(plan, "verified", detail)
  announce(detail .. ".", "milestone")
  advance(plan)
end
```

Add these exact verb strings to the `switch verb` allowlist in
`bridge/directive.go`'s `Directive.validate`:

```go
"lab_expand_prepare", "lab_expand_mark", "lab_expand_verify",
```

Then run the bridge unit suite and the `LabGrow` integration command above.
If the fresh-world test fails during construction, inspect its `plan_status`
step/error and the new lab snapshot; no live campaign state is touched.

## Open items

- The owned paths exclude `mod/script/plan.lua` and `bridge/directive.go`, so
  the directive cannot execute or pass bridge validation until the coordinator
  registers the handlers and allowlist entries.
- The fresh-world integration test has not run. Its deadline is 80 minutes
  within a 90-minute Go test timeout.
- The worker sandbox denies local TCP listeners; the coordinator's host check
  needs to run outside that restriction.
