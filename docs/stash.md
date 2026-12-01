# Shared chest

Crew can designate one real wooden or iron chest as a handoff point. The designation persists with the save. If that entity is destroyed, chest operations report the loss; `shared_chest_place` builds and designates a replacement.

The remote calls and MCP tools are:

| Call | Effect |
| --- | --- |
| `shared_chest_place {"near":{"x":0,"y":0}}` | Use the designated chest, or craft and place one near the position. With no position, use Crew's base, a nearby furnace, or Crew's position. |
| `stash {"keep":[{"name":"coal","count":20}]}` | Walk to the chest and deposit main inventory items except the exact keep list. Omit `keep` to retain one fuel stack. Use `[]` to deposit everything. |
| `fetch {"item":"stone","count":10}` | Walk to the chest and take up to ten stone. The plan log and chat report the count taken. |
| `shared_chest_status` | Read the designation, position, surface, and contents as a JSON array. |

The first three calls start plan steps and return immediately. Poll `plan_status` for completion or an error. Directives can use the verbs `shared_chest_place`, `stash`, and `fetch` with the same arguments. `directives/stash.json` shows placement and deposit.

Crew physically walks within build reach and transfers items between its main inventory and the chest inventory. Chest placement uses an item Crew carries, or the existing `make` path to gather wood and craft one. A full chest stops the step with items left in Crew's inventory.
