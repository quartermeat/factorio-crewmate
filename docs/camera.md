# Viewer camera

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

`zoom` is optional and defaults to 0.6. `target` (`crew` or `mate`) picks the body to
follow; `camera_next '{"player":"quartermeat"}'` moves to the next body that exists
(Crew, then Mate). `scripts/camera_button.py` is a small always-on-top **Next** button
pinned to the VNC viewer's top-right corner that calls `camera_next`; `pilot.sh world`
and `restart` start it alongside the viewer client. The player must already exist in the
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
