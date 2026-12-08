import fcntl
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

import pilot_carl


OBS = {"machines":[{"id":20,"name":"lab","x":1,"y":2,"input":{}},
                   {"id":30,"name":"iron-chest","x":3,"y":1,"output":{"logistic-science-pack":4}}],
       "inventory":{"logistic-science-pack":10}, "research":{"queue":["rocket-silo"]}, "available_tech":["rocket-silo"]}


class DecisionTests(unittest.TestCase):
    def test_lab_options_reflect_actual_required_science_and_supply(self):
        observation = {**OBS, "required_packs":["logistic-science-pack"]}
        self.assertEqual(pilot_carl.lab_options(observation), [
            {"action":"insert", "target":20, "item":"logistic-science-pack", "count":4}])
        observation["inventory"] = {}
        options = pilot_carl.lab_options(observation)
        self.assertEqual(options[0]["action"], "transfer")
        self.assertEqual(pilot_carl.validate({"option":0}, {**observation,"lab_options":options})[1]["steps"][-1]["do"], "insert")

    def test_unpowered_target_is_refused(self):
        obs = {**OBS, "machines":[{**OBS["machines"][0], "unpowered":True}, OBS["machines"][1]]}
        with self.assertRaisesRegex(ValueError, "no power"):
            pilot_carl.validate({"action":"insert","target":20,"count":2,"item":"logistic-science-pack"}, obs)

    def test_alerts_flag_missing_power_plant(self):
        obs = {**OBS, "machines":[{**OBS["machines"][0], "unpowered":True}], "power":{"steam-engine":0,"solar-panel":2}}
        found = pilot_carl.alerts(obs)
        self.assertTrue(any("POWER PLANT GONE" in a for a in found))
        self.assertTrue(any("1 of 1" in a for a in found))
        self.assertEqual(pilot_carl.alerts({**OBS, "power":{"steam-engine":2}}), [])

    def test_assign_posts_once_to_mailbox(self):
        self.assertEqual(pilot_carl.validate({"action":"assign","task":"  build  turrets at the lake "}, OBS),
                         ("assign", "build turrets at the lake"))
        with self.assertRaises(ValueError):
            pilot_carl.validate({"action":"assign","task":"x"}, OBS)
        with tempfile.TemporaryDirectory() as d:
            old = pilot_carl.PILOT
            pilot_carl.PILOT = Path(d)
            try:
                pilot_carl.assignment("build turrets at the lake")
                self.assertIn("To: Mate** ·", (Path(d) / "mailbox.md").read_text())
                with self.assertRaisesRegex(ValueError, "already has"):
                    pilot_carl.assignment("build turrets at the lake")
            finally:
                pilot_carl.PILOT = old

    def test_insert_uses_exact_observed_lab(self):
        command, args = pilot_carl.validate({"action":"insert","target":20,"count":2,"item":"logistic-science-pack"}, OBS)
        self.assertEqual(command,"run_plan")
        self.assertEqual(args["steps"],[{"do":"insert","into":"lab","x":1,"y":2,"item":"logistic-science-pack","count":2}])

    def test_transfer_checks_source_inventory(self):
        d={"action":"transfer","source":30,"target":20,"count":4,"item":"logistic-science-pack"}
        self.assertEqual(pilot_carl.validate(d,OBS)[1]["steps"][-1]["do"],"insert")
        with self.assertRaises(ValueError):
            pilot_carl.validate({**d,"count":5},OBS)

    def test_unsafe_or_unavailable_actions(self):
        for d in [{"action":"exec"},{"action":"job_build"},{"action":"queue","tech":"rocket-silo"},
                  {"action":"insert","target":1,"item":"iron-plate","count":1}]:
            with self.assertRaises(ValueError):
                pilot_carl.validate(d,OBS)

    def test_lock_and_stop_preserve_existing_files(self):
        with tempfile.TemporaryDirectory() as directory:
            pilot = Path(directory)
            script = Path(__file__).resolve().parent / "pilot.sh"
            env = {**os.environ, "CREWMATE_PILOT_HOME": directory,
                   "CREWMATE_CAMPAIGN_HOME": str(pilot / "no-campaign")}
            lock = (pilot / "crew-controller.lock").open("w")
            try:
                fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
                blocked = subprocess.run(["bash", str(script), "run-carl"], env=env,
                                         capture_output=True, text=True, timeout=5)
                self.assertNotEqual(blocked.returncode, 0)
                self.assertIn("already has a pilot", blocked.stderr)
            finally:
                lock.close()
            (pilot / "STOP").write_text("stop\n")
            (pilot / "RESULT").write_text("previous result\n")
            stopped = subprocess.run(["bash", str(script), "run-carl"], env=env,
                                     capture_output=True, text=True, timeout=5)
            self.assertEqual(stopped.returncode, 0)
            self.assertEqual((pilot / "STOP").read_text(), "stop\n")
            self.assertEqual((pilot / "RESULT").read_text(), "previous result\n")


if __name__ == "__main__":
    unittest.main()
