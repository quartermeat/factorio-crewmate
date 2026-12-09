import json
from pathlib import Path
import tempfile
import unittest

import pilot_guard as g


def plan(*steps):
    return ["call", "run_plan", json.dumps({"name": "t", "steps": list(steps)})]


class GuardTests(unittest.TestCase):
    def test_spent_budget_refuses_every_handcraft_path(self):
        self.assertIn("Lazy Bastard", g.check(0, plan({"do": "craft", "item": "pipe", "count": 4})))
        self.assertIn("Lazy Bastard", g.check(0, plan({"do": "make", "item": "inserter"})))
        self.assertIsNotNone(g.check(0, ["directive", "build"]))
        self.assertIsNotNone(g.check(0, ["call", "request", "{}"]))
        self.assertIsNone(g.check(0, plan({"do": "place", "entity": "gun-turret", "x": 1, "y": 2})))
        self.assertIsNone(g.check(None, plan({"do": "craft", "item": "pipe", "count": 99})))

    def test_partial_budget_and_debit(self):
        self.assertIsNone(g.check(5, plan({"do": "craft", "item": "pipe", "count": 5})))
        self.assertIsNotNone(g.check(5, plan({"do": "craft", "item": "pipe", "count": 6})))
        with tempfile.TemporaryDirectory() as d:
            (Path(d) / "mate.crafts-left").write_text("5\n")
            g.main(["x", d, "mate", "spent", *plan({"do": "craft", "item": "pipe", "count": 3})])
            self.assertEqual((Path(d) / "mate.crafts-left").read_text().strip(), "2")
            self.assertEqual(g.main(["x", d, "mate", "check", *plan({"do": "craft", "count": 3})]), 3)

    def test_console_is_read_only(self):
        self.assertIsNone(g.check(0, ["exec", "/sc local t={} table.insert(t,1) if f.technologies.x.researched==true then rcon.print(1) end"]))
        for bad in ["/c rcon.print(1)", "/sc game.surfaces[1].create_entity{name='lab'}",
                    "/sc e.insert{name='coal',count=5}", "/sc f.technologies.x.researched=true", "/sc p.teleport({0,0})"]:
            self.assertIsNotNone(g.check(None, ["exec", bad]), bad)


if __name__ == "__main__":
    unittest.main()
