# Playing and spectating

Use the controls in the top right of the Factorio viewer. **Next** switches
between Crew, Mate and Guard. **Play** opens Factorio fullscreen on the main
display and returns you to your own character. The game handles input directly.
If you have no saved character, **Spawn & Play** creates one near the Nauvis
spawn point.

Use **Spectate** at the top center of the focused game to return to the small,
view-only camera. Close the map first if you are in remote view.
Park somewhere safe first. Your character
stays in the world and can be attacked while you watch. The agents keep playing
in both modes. Switching modes reconnects the same player to the running
server. Allow time for Factorio to load the map. The server keeps running
even with zero players connected. Closing the native client also starts the
viewer again.

## Camera interface

A connected player can be made a camera that follows Crew. The mod changes that
player to Factorio's spectator controller, which cannot mine, build, craft, or
change world settings. The player's original character remains in the world
with its inventory; stopping the camera reattaches it. Crew is never teleported.

The choice is saved in the world and applied again when that player joins after
a server restart. The camera tracks Crew every six ticks, including when Crew
changes surface. With no Crew body, the camera stays at its last position.

Use the existing remote interface through the bridge CLI:

```sh
bridge/crewmate call camera_follow '{"player":"quartermeat","zoom":0.6}'
bridge/crewmate call camera_status '{"player":"quartermeat"}'
bridge/crewmate call camera_stop '{"player":"quartermeat"}'
```

`zoom` is optional and defaults to 0.6. `target` (`crew`, `mate` or `guard`) picks the body to
follow; `camera_next '{"player":"quartermeat"}'` moves to the next body that exists
(Crew, Mate, Guard). `scripts/camera_button.py` provides the viewer controls.
Both `pilot.sh world` and `restart` start them alongside the viewer client.
The player must already exist in the
save. Calling `camera_follow` while they are offline records the choice for
their next join. `camera_stop` restores a connected player's saved character;
when called offline, it restores the character at their next join. A player
already using a spectator controller has no original character to restore.

The bridge does not list these calls as MCP tools; use `crewmate call` or
`remote.call("crewmate", "camera_follow", {player="quartermeat"})`.

The headless integration test checks the remote contract using an offline
player. It cannot check spectator input restrictions, character restoration,
visual tracking, or surface transitions without a real second client. Those
remain live-view acceptance checks.

## Character actions

In character mode the local player sees an animated tool at the shoulder. Ore mining uses a pickaxe, trees use an axe and placing a building triggers a short hammer swing. The mod draws these over the existing character. They do not drive movement, harvest items, alter inventory or speed up construction. Ghost placements do not strike. Rapid placement shares a swing across several pieces.

## Following the team

Open the in-game chat history to review what Crew, Mate and Guard are doing. The name identifies the pilot. Look for the plan, step, material or destination, then the outcome. The local server keeps a separate event history in `script-output/crewmate/events.jsonl`.
