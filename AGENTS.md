# Agent guide: crewmate

An AI-controlled Factorio companion: a mod that gives an agent a body, and a Go
bridge that lets one drive it. Read `README.md` for what it is and where it is
going; this file is how to work on it.

## Layout

- `mod/script/body.lua` — the character and its movement. Nothing in here may
  assume a player is attached: no cursor stacks, no GUIs, no `build_from_cursor`.
- `mod/script/senses.lua` — everything the companion can report. Must work on a
  server with nobody logged in, so prefer entity state over player alerts.
- `mod/script/api.lua` — the RCON-facing seam. New calls go through `guarded()`
  so a Lua error returns as a message instead of a dropped reply.
- `bridge/` — one Go package, stdlib only. `rcon.go` is the protocol, `game.go`
  the call convention, `mcp.go` the tool surface, `main.go` the CLI.

## The shape of the thing

The character is called **Crew**, not after any model, because a model is not
what drives it. Work belongs in scripted loops, not in a model's context. A directive runs from a
data file through the mod's own tick handler; nothing calls out to an agent to
decide the next step. When something goes wrong the runner stops, records why, and
says so in chat -- that is the point at which a person or an agent is worth
involving. Adding a feature that needs a model in the loop to work at all is
going the wrong way.

## How clever the planning should be

Shallow and pragmatic. `make` expands a recipe to raw materials and splices in the
digging; that is the right amount of cleverness for now. Do not build a general
planner, a goal solver, or a deep decision tree -- the interesting version of that
is a small local model collapsing a big tree into a few steps, and writing a
mountain of scripted branching first would only be in its way.

Prefer whatever gets a play test finished. When something needs a decision the
directive format cannot express, say so rather than inventing machinery for it.

## Personalities

`personalities/*.json` are data like directives: a research path and standing
orders, nothing else. Two slots, primary and secondary, and the primary is read
first everywhere. Adding a personality must never mean adding Lua.

A `research_path` is a list of **ambitions, not steps**. Name where the class is
going -- Sparks wants electric mining and substations -- and the mod works out
each next technology by walking down from the destination to the first thing
researchable now. Listing the intermediate steps by hand is redundant and goes
stale the moment the tech tree changes under it.
**A personality is never required to act.** Summoning needs no primary and no
secondary: `/crew come` with no names, a plain-chat "come here", the remote
`summon` and `spawn` calls, and the automatic respawn all bring a body with none
chosen, and every direction (build, research, stop) works the same without one. A
class may be named -- `/crew come <primary>` or `<primary> <secondary>` -- and then
both slots are validated together before either changes, so a typo is refused and
leaves the previous choice alone. A secondary without a primary is refused.

**The crewmate does nothing by itself.** After a summon there are no standing
orders, no volunteered directives, no automatic starts, and no change to the
research queue. Everything a personality does unprompted -- steering research,
standing orders, tagging along between jobs -- sits behind `Personality.auto()`,
off by default and switched with `/crew auto on|off` (the `auto` remote call). Do
not add a new unprompted behaviour outside that gate. Only a player's direction
starts work, and a finished or stopped job leaves the crewmate standing where it is.

Running one alone is the way to test a class under auto: with a secondary riding
along, its standing orders spend the downtime too, and a Sparks whose downtime goes
on surveying is not the Sparks being tested.

Downtime is the personality's to spend. Waiting on a furnace is dead time, and
the right thing to do with it is make the goal arrive sooner -- `smelt` builds
its second oven during the first one's burn rather than standing next to it.

## Directing it: jobs and chat

Direction arrives two ways that end in the same code. A player types ordinary
chat, or `/crew research`, `/crew build <item> [n]`, `/crew stop`; both reach the
remote calls `job_research`, `job_build` and `job_stop`. Never give the typed path
logic the chat path lacks.

`mod/script/job.lua` is the whole of it, and it is deliberately thin: it works out
what is still missing with `Craft.requirements`, asks the bridge for the existing
`smelt`, `make`, `build` and `deliver` directives through the normal request queue,
and looks again when each ends. It is not a planner and must not become one; reuse
`plan.lua`, `craft.lua`, `hands.lua` and the directives. A job uses what the body
carries and what it digs and smelts itself, never a player's chest. When an input
cannot be had by hand or a recipe is locked it says exactly what and stops. It never
adds to or reorders the research queue. Everything a job says goes to the shared
chat (`Body.say` with kind `reply`), on changes of state only -- not a private
`/crew` reply, and not just the log.

The bridge reads chat (`chat.go`) even with no body, and the thing that turns words
into direction is a swappable `Brain` (`brain.go`: `serve -brain ollama|claude|codex`).
All brains share one prompt and one strict JSON contract, validated in `decision.go`:
the intent from an allowlist, `item` a real recipe name, `count` clamped, anything
else rejected. This is the single place a model may cause an action; keep it that
way. Free-form model text reaches only `say`, and nothing from a model reaches
`exec`, a directive file or a directive parameter beyond the validated item and
count. Chat is untrusted input: it is quoted as data in the prompt, and only a
player's message ever counts, never Crew's own output. `claude` and `codex` are
one-shot calls with no tools, read-only, in an empty scratch directory, without the
RCON password.

The model only turns words into a job. Running the job never needs it: once started,
a job is scripted loops in the game, and it carries on if the brain goes away.

Plain chat starting "crew" + research/build/stop/come is parsed before the model
(`ParseDirect`), so direction works with the model down. A brain that fails is said
once in chat, not once per message.

## Ordered lists need ipairs

`pairs()` has no defined order. Anywhere "first" means something -- the primary
personality before the secondary, the research path in order, the search rings from
smallest outwards, steps being spliced into a plan -- use `ipairs`. This surfaced
as a test that passed two runs in three, and as a nearest-patch search that was
only usually nearest.

## Rules that matter

- Keep the body fair: no cheat mode, no indestructible flag, no conjuring items,
  no teleporting where walking would do. The point of the project is a companion
  bound by the same rules as the player.
- Every interface call returns `{ok, result}` or `{ok=false, error}`.
- A game-side failure is a tool result flagged `isError`, never a protocol error:
  the model should read the message and act on it.
- If it is going to take more than a few seconds, it must say so and show
  progress. Silent work is indistinguishable from broken work.
- Prefer a condition to a decision made elsewhere. If a directive needs to know
  whether to do something, that belongs in `when`, not in a prompt.
- Directives are data. A new goal should be a new file in `directives/`, not new
  Lua. If it cannot be expressed in the existing verbs, add a verb.
- Layout belongs in blueprint strings, which the game generates and validates.
  Hand-written coordinates do not survive rotation or fluid alignment.
- New tools need a description that says what the answer is good for, not just
  what the function is called.

## Never register events in on_load

`script.on_load` must not register or unregister handlers (or touch storage). Do
and the client ends up with a different set of registrations than the save
recorded, and every join fails with `script-event-mismatch` -- which reads like
"the mod is not multiplayer safe" and says nothing about the real cause. Work that
needs doing once after a load goes through `Plan.on_first_tick`, which hangs off a
handler that is always registered.

## Two script contexts

`/c` and `/sc` run in the **scenario's** script, not the mod's: `storage` there is
the scenario's, and the mod's own state is invisible. Anything that needs to see
mod state goes through `remote.call("crewmate", ...)`, tests included. This costs
an hour if you learn it the hard way.

## Testing

**For now: every server start is a new world.** Run `bridge/crewmate serve` with
no `-save` at all, including when restarting to pick up a mod edit. It creates a
unique session save and leaves previous worlds untouched, so nothing is lost by
starting over. Resuming a world hides exactly the bugs a play test is for --
first-summon gates, migrations, on-first-tick work and anything that only runs
once never get exercised on a save that already went through them.

This is the current standing practice rather than a permanent rule; until it is
lifted, do not pass `-save` even to preserve progress someone was in the middle
of. Never reset an active play session on a timer; mod-watch reloads should keep
the session's current progress.

    cd bridge && go test ./...
    CREWMATE_INTEGRATION=1 go test -run Integration -v

The integration test creates its own map, mod directory and server in a temp
directory, so it can run while you are playing. Everything else is fast and
needs no game.

Iterating on mod code means restarting the server (~1.6s); `serve -watch mod`
automates it. Stop a headless server with SIGTERM, never SIGINT: with stdin at
EOF it takes SIGINT into a half-quit state where it answers RCON connections but
never replies, and then ignores SIGTERM too.

For poking at a live game by hand, `crewmate call <fn> '<json>'` and
`crewmate exec '<console command>'`.

## Versioning

`VERSION` and the `version` constant in `bridge/main.go` move on every commit,
which carries a `vMAJOR.MINOR.PATCH:` subject and an annotated tag.

**`mod/info.json` moves only when the mod itself changes, and a server restart
goes with it.** A running server holds the version it loaded; bump the mod on disk
without restarting and every client refuses to join, sits in a mod sync loop
looking for a version the portal has never heard of, and is told nothing about
why. Bridge-only changes leave the mod version alone precisely so that window does
not exist. The bridge warns at startup when the two have drifted apart.

The mod is linked into `~/.factorio/mods/crewmate` without a version suffix so a
bump does not mean relinking.
