# Crash-site salvage

The `salvage` directive searches within 64 tiles of Crew's starting position by default. Its single plan verb visits crash-site entities, takes every item from container inventories into Crew's inventory, then mines minable wrecks at their normal mining speed. It aims for the closest accessible edge of large wrecks and records each transfer, mined wreck, and skipped target in the plan log.

Use `crewmate run salvage` or pass `{"do":"salvage","radius":64}` in a plan. A blocked wreck is skipped after 15 seconds without movement. Inventory-full targets are also skipped, leaving their contents in place. The directive completes after all remaining candidates have been visited or skipped.
