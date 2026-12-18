-- The owner created this campaign with a blank Steam profile. Only alias
-- its verified first slot while the real account name is absent.
local Owner = {name = "quartermeat"}

function Owner.resolve(name)
  local player = game.get_player(name)
  if player or name ~= Owner.name then return player end
  local first = game.get_player(1)
  if first and first.name == "" and game.surfaces.nauvis and
      game.surfaces.nauvis.map_gen_settings.seed == 1816403792 then
    return first
  end
end

function Owner.matches(player)
  if player.name ~= "" then return player.name == Owner.name end
  return player.index == 1 and Owner.resolve(Owner.name) == player
end

return Owner
