import unittest

import chain

RECIPES = {
    "piercing-rounds-magazine": {"recipe": "piercing-rounds-magazine", "category": "crafting", "enabled": True, "yield": 1,
                                 "ingredients": [{"name": "firearm-magazine", "amount": 1, "fluid": False},
                                                 {"name": "steel-plate", "amount": 1, "fluid": False}]},
    "firearm-magazine": {"recipe": "firearm-magazine", "category": "crafting", "enabled": True, "yield": 1,
                         "ingredients": [{"name": "iron-plate", "amount": 4, "fluid": False}]},
    "steel-plate": {"recipe": "steel-plate", "category": "smelting", "enabled": True, "yield": 1,
                    "ingredients": [{"name": "iron-plate", "amount": 5, "fluid": False}]},
    "iron-plate": {"recipe": "iron-plate", "category": "smelting", "enabled": True, "yield": 1,
                   "ingredients": [{"name": "iron-ore", "amount": 1, "fluid": False}]},
    "iron-ore": {"raw": True},
}


class ChainTests(unittest.TestCase):
    def test_chain_reaches_an_assembler_and_shares_stock(self):
        machines = [{"id": 5, "name": "iron-chest", "x": 1, "y": 1, "output": {"iron-plate": 50}}]
        free = [{"id": 9, "name": "assembling-machine-2", "x": 3, "y": 4}]
        lines, steps = chain.plan("piercing-rounds-magazine", 10, RECIPES, machines, {"steel-plate": 10}, free)
        self.assertIn("SET free assembler u9 (3,4) to piercing-rounds-magazine", lines[0])
        self.assertTrue(lines[1].strip().startswith("firearm-magazine x10"))
        self.assertIn("No free powered assembler", lines[1])  # u9 is already claimed
        self.assertIn("Enough: take it", next(l for l in lines if l.strip().startswith("steel-plate")))
        self.assertTrue(steps[-1].startswith("set u9 to piercing-rounds-magazine"))
        plate = next(l for l in lines if l.strip().startswith("iron-plate x40"))
        self.assertIn("Enough", plate)


if __name__ == "__main__":
    unittest.main()
