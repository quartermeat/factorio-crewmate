# Playing and spectating

Use the controls in the top right of the Factorio viewer. **Next** switches
between Crew, Mate, Guard and Brute. **Play** opens Factorio fullscreen on the main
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

`zoom` is optional and defaults to 0.6. `target` (`crew`, `mate`, `guard` or `brute`) picks the body to
follow; `camera_next '{"player":"quartermeat"}'` moves to the next body that exists
(Crew, Mate, Guard, Brute). `scripts/camera_button.py` provides the viewer controls.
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

## Following the team

Open the in-game chat history to review what Crew, Mate, Guard and Brute are doing. The name identifies the pilot. Look for the plan, step, material or destination, then the outcome. The local server keeps a separate event history in `script-output/crewmate/events.jsonl`.

## Talking to Codex

Type a regular chat message to talk to the in-game Codex EPM. No prefix is needed for a question. The listener sends its replies to your player and keeps them out of the two Carl pilots' prompts. Your own regular chat remains visible to other people on the server.

To leave fullscreen, send this line by itself.

    EPM, exit game

This returns the managed client to the viewer. The server and the three agents keep playing. Use **Spectate** if chat is unavailable. A separately launched Factorio client stays under your control.

### Asking Codex to work in the background

Join through **Play** and use ordinary chat without a slash. Start the line with `EPM, work` and describe a Factorio task. For example, send

    EPM, work Investigate why research sometimes stalls and propose a fix.

Watch for a private ticket acknowledgement. You can keep playing or leave while Codex works. To check back, send

    EPM, status

Each task runs in a separate copy of the Factorio project. Codex can investigate, prepare changes and run tests there. Changes need EPM review before they reach the live game. A task does not reopen the desktop conversation. Keep sensitive details out of team chat.

Click the tiled viewer to focus it. Use the mouse wheel to zoom and hold WASD to pan. Panning leaves the follow target. Click **Next** to follow the next avatar at your current zoom.

### Talking to your crew

In managed **Play**, open ordinary game chat and type `What's holding up production?` Crew answers by default. Other players can see what you type. The replies come privately to you.

Try a short conversation. Wait for each answer so the next pilot has it in context.

1. `Guard, how are we doing on ammo?`
2. `Which turret needs it most?`
3. `Crew, what did Guard just tell us?`

Naming a pilot switches the conversation. Use a comma or colon for an unambiguous switch. The listener remembers up to eight recent lines, including delivered replies. After three minutes of silence the next message starts a fresh conversation with Crew. Changing Play sessions or rolling the world back also clears the conversation.

- `Crew, status` reads Crew's live character state. Status works for all four bots.
- `Guard, which defenses need supplies?` sends a question to Guard's pilot.
- `Mate, check iron production` sends an inspection order to Mate.
- `Brute, start`, `Brute, pause`, and `Brute, status` control the trial loop.

### Asking Crew to coordinate

| What you type | What happens |
| --- | --- |
| `Crew, ask Guard how our walls are doing` | Crew forwards the question. Guard replies privately from its own observations. |
| `Crew, tell Mate to inspect power` | Mate receives a supported inspection request. |
| `Crew, what did Brute try?` | Crew can explain Brute’s current trial and last recorded result. |
| `Crew, pause Brute` | Crew asks the game to pause Brute’s trials and reports the returned state. |

Crew can pass a request on once. Guard cannot forward it again. Mate accepts a limited set of inspection and hauling requests. Crew handles broader questions about Mate using character status. Brute runs scripted trials, so Crew speaks for it. When requesting a change, name the task in the current message. A previous request in the conversation is context only.

A queued acknowledgement means the pilot has a message waiting. It does not confirm that work has finished. New conversation requests expire after three minutes. Use `/epm` to address your linked coordinator.
