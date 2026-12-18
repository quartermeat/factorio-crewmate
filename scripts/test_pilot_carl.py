import json
from unittest.mock import patch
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
    @patch.object(pilot_carl, "GUARD", False)
    @patch.object(pilot_carl, "ask_model")
    def test_opening_reaches_crew_with_live_bottleneck(self, model):
        observation = {**OBS, "mining": {"drills": 1, "stuck": [
            {"id": 4, "name": "electric-mining-drill", "x": 2, "y": 3,
             "status": "waiting_for_space_in_destination"}]}}
        observation["alerts"] = pilot_carl.mining_alerts(observation)
        pilot_carl.ask_carl(observation)
        prompt = model.call_args.args[0]
        self.assertIn("Follow a full belt downstream", prompt)
        self.assertIn("every handcrafted intermediate", prompt)
        self.assertIn(json.dumps(observation, separators=(",", ":")), prompt)
        self.assertNotIn("assign Mate an output inserter", prompt)

    def test_work_chat(self):
        _, plan = pilot_carl.validate(dict(action="transfer", source=30, target=20,
            item="logistic-science-pack", count=2, reason="private"), OBS)
        self.assertEqual(plan["name"], "transfer 2 logistic-science-pack")
        with patch.object(pilot_carl, "call") as call:
            self.assertTrue(pilot_carl.notify("assign", "build\n [turrets]"))
            call.assert_called_once_with("say", {"message": "Task for Mate: build turrets", "kind": "reply"})
            call.side_effect = RuntimeError("private")
            self.assertFalse(pilot_carl.notify("error"))

    def test_recipe_protects_human_and_pins_machine_through_execution(self):
        machine = dict(id=10, name="assembling-machine-1", x=7, y=8)
        decision = dict(action="recipe", target=10, recipe="iron-gear-wheel")
        for target in (machine, dict(machine, human=True)):
            with self.assertRaisesRegex(ValueError, "protected"):
                pilot_carl.validate(decision, {"machines": [target]})
        _, plan = pilot_carl.validate(decision, {"machines": [dict(machine, human=False)]})
        find, change = plan["steps"][-2:]
        self.assertEqual(find["unit_number"], 10)
        self.assertEqual(change["unit_number"], 10)
        self.assertTrue(change["protect_player"])

    def test_fresh_world_empty_lua_tables(self):
        with tempfile.TemporaryDirectory() as directory, patch.object(pilot_carl, "PILOT", Path(directory)), \
                patch.object(pilot_carl, "game", return_value="false"), \
                patch.object(pilot_carl, "call", side_effect=[{}, {"tick": 0, "body": {"missing": True}}, {}]), \
                patch.object(pilot_carl, "query", return_value={}):
            obs = pilot_carl.observe()
        self.assertEqual(obs["machines"], [])
        self.assertEqual(obs["inventory"], {})
        self.assertEqual(obs["required_packs"], [])
        self.assertEqual(pilot_carl.lab_options(obs), [])


    @patch.object(pilot_carl, "stop", return_value=False)
    @patch.object(subprocess, "Popen")
    def test_model_runs_carl_in_worker_mode(self, popen, _stop):
        process = popen.return_value
        process.returncode = 0
        process.communicate.return_value = ('{"action":"wait"}', "")
        with patch.dict(os.environ, {"PILOT_CARL_MODEL": "test-model"}):
            self.assertEqual(pilot_carl.ask_model("choose"), {"action": "wait"})
        argv = popen.call_args.args[0]
        self.assertEqual(argv[0], "bwrap")
        self.assertEqual(argv[argv.index("--") + 1:], [
            str(pilot_carl.HOME / "carl"), "-worker", "-context-limit", "16384",
            "-model", "test-model", "-cwd", str(pilot_carl.HOME / "pilot"),
            "-prompt-file", str(pilot_carl.HOME / "pilot/prompt.txt"),
        ])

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
        idle = pilot_carl.alerts({**OBS, "power":{"steam-engine":2}, "research":{"current":None,"queue":[]}})
        self.assertTrue(idle and "RESEARCH IDLE" in idle[0])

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

    def test_root_shortage_traces_past_the_trickle(self):
        machines=[{"id":1,"name":"lab","x":0,"y":0,"input":{}},
                  {"id":2,"name":"assembling-machine-2","x":0,"y":0,"recipe":"chemical-science-pack","makes":["chemical-science-pack"],
                   "need":{"engine-unit":2,"advanced-circuit":3,"sulfur":1},"input":{"advanced-circuit":6,"sulfur":74},"output":{}},
                  {"id":3,"name":"assembling-machine-2","x":0,"y":0,"recipe":"engine-unit","makes":["engine-unit"],
                   "need":{"steel-plate":1,"iron-gear-wheel":1,"pipe":2},"input":{"iron-gear-wheel":15,"pipe":4},"output":{}},
                  {"id":4,"name":"iron-chest","x":0,"y":0,"output":{"steel-plate":12}}]
        obs={"machines":machines,"inventory":{},"required_packs":["chemical-science-pack"]}
        found=pilot_carl.root_shortages(obs)
        self.assertEqual(len(found),1)
        self.assertIn("chemical-science-pack <- engine-unit <- steel-plate", found[0])
        self.assertIn("u4 iron-chest output 12", found[0])
        obs["machines"]=machines[:3]
        self.assertIn("Nothing makes or holds steel-plate", pilot_carl.root_shortages(obs)[0])
        machines[0]["input"]={"chemical-science-pack":1}
        self.assertEqual(pilot_carl.root_shortages({**obs,"machines":machines}),[])

    def test_history_is_bounded_and_records_errors(self):
        history=[]
        for i in range(12):
            pilot_carl.remember(history,{"action":"transfer","source":4857,"item":"advanced-circuit","count":i,"reason":"x"},"error: empty")
        self.assertEqual(len(history),pilot_carl.HISTORY)
        self.assertEqual(history[-1],{"action":"transfer","source":4857,"item":"advanced-circuit","count":11,"outcome":"error: empty"})

    def test_defense_alerts_rank_attack_ammo_perimeter_and_research(self):
        machines=[{"id":7,"name":"gun-turret","x":5,"y":6,"input":{"firearm-magazine":3}},
                  {"id":8,"name":"gun-turret","x":9,"y":6,"input":{"firearm-magazine":50}},
                  {"id":9,"name":"iron-chest","x":0,"y":0,"output":{"piercing-rounds-magazine":40}}]
        obs={"machines":machines,"inventory":{},"available_tech":["laser-turret"],
             "defense":{"enemies":4,"nearest":[30,40,"big-biter"],"nests":200,"turrets":9,"walls":0,"evolution":0.72,
                        "missing_tech":["laser-turret"]}}
        found=pilot_carl.defense_alerts(obs)
        self.assertEqual([a.split(":")[0] for a in found],
                         ["DEFENSE - UNDER ATTACK","DEFENSE - LOW AMMO","DEFENSE - THIN PERIMETER","DEFENSE - RESEARCH"])
        self.assertIn("u7 (5,6) 3", found[1]); self.assertNotIn("u8", found[1]); self.assertIn("u9 iron-chest", found[1])
        quiet={**obs,"machines":machines[1:],"defense":{"enemies":0,"nests":8,"turrets":12,"missing_tech":[]}}
        self.assertEqual(pilot_carl.defense_alerts(quiet),[])
        command,args=pilot_carl.validate({"action":"transfer","source":9,"target":7,"item":"piercing-rounds-magazine","count":20},obs)
        self.assertEqual(args["steps"][-1]["into"],"gun-turret")

    def test_repair_alerts_rebuild_then_heal(self):
        obs={"machines":[{"id":3,"name":"iron-chest","x":0,"y":0,"output":{"repair-pack":12}}],"inventory":{},
             "repair":{"damaged":69,"worst":[{"name":"chemical-plant","x":-7,"y":-29,"pct":64}],
                       "ghosts":{"transport-belt":{"count":11,"x":7,"y":-48},"small-electric-pole":{"count":1,"x":1,"y":1}}}}
        with tempfile.TemporaryDirectory() as d:
            old = pilot_carl.PILOT
            pilot_carl.PILOT = Path(d)
            try:
                self.assertEqual(len(pilot_carl.repair_alerts(obs)), 1)  # no heal orders before the verb is live
                (Path(d) / "repair-verb-live").write_text("")
                found=pilot_carl.repair_alerts(obs)
            finally:
                pilot_carl.PILOT = old
        self.assertTrue(found[0].startswith("REPAIR - DESTROYED: 11 transport-belt near (7,-48)"))
        self.assertIn("chemical-plant (-7,-29) 64%", found[1]); self.assertIn("u3 iron-chest output 12", found[1])
        self.assertEqual(pilot_carl.repair_alerts({**obs,"repair":{"damaged":2,"worst":[{"name":"x","x":0,"y":0,"pct":90}],"ghosts":{}}}),[])

    def test_mining_alert_groups_stuck_drills_and_furnaces(self):
        obs={"mining":{"drills":8,"stuck":[{"id":1,"name":"electric-mining-drill","x":22,"y":69,"status":"waiting_for_space_in_destination"},
                                           {"id":2,"name":"electric-mining-drill","x":25,"y":69,"status":"waiting_for_space_in_destination"},
                                           {"id":3,"name":"stone-furnace","x":23,"y":72,"status":"no_fuel"}]}}
        found=pilot_carl.mining_alerts(obs)
        self.assertTrue(found[0].startswith("MINING STALL: 2 of 8 drills stuck."))
        self.assertIn("1 no_fuel (insert coal): u3 stone-furnace (23,72)", found[0])
        self.assertEqual(pilot_carl.mining_alerts({"mining":{"drills":8,"stuck":[]}}),[])

    def test_nest_alert_targets_nearest_cluster_unless_under_attack(self):
        obs={"inventory":{"gun-turret":8,"piercing-rounds-magazine":110},
             "defense":{"enemies":0,"nests_200":7,"nest_targets":[{"x":90,"y":-40,"d":95,"spawners":3,"worms":1}]}}
        old = pilot_carl.PILOT
        with tempfile.TemporaryDirectory() as d:
            pilot_carl.PILOT = Path(d)
            try:
                found=pilot_carl.nest_alerts(obs)
                self.assertTrue(found[0].startswith("NESTS: 7 spawners within 200 tiles. Nearest cluster at (90,-40)"))
                self.assertIn('"do":"creep","x":90,"y":-40,"turrets":8,"per_turret":12}', found[0])
                self.assertNotIn("make them", found[0])
                self.assertIn("make them", pilot_carl.nest_alerts({**obs,"inventory":{}})[0])
                self.assertEqual(pilot_carl.nest_alerts({**obs,"defense":{**obs["defense"],"enemies":3}}),[])
                (Path(d) / "nests-hold").write_text("")
                held = pilot_carl.nest_alerts(obs)
                self.assertEqual(len(held), 1)
                self.assertTrue(held[0].startswith("NESTS HOLD"))
                self.assertNotIn("run_plan", held[0])
            finally:
                pilot_carl.PILOT = old

    def test_research_that_needs_a_pack_nobody_makes_is_not_offered(self):
        techs=["engine",{"name":"defender"}]
        self.assertEqual(pilot_carl.affordable(techs,["defender"]),["engine"])
        self.assertEqual(pilot_carl.affordable(techs,{}),["engine","defender"])  # empty Lua table
        self.assertEqual(pilot_carl.affordable(techs,["engine","defender"]),["engine","defender"])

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


class GuardRoleTest(unittest.TestCase):
    def setUp(self):
        self.saved = pilot_carl.GUARD
        pilot_carl.GUARD = True
        self.obs = {"machines": [{"id": 5, "name": "gun-turret", "x": 1, "y": 2, "input": {}},
                                 {"id": 6, "name": "assembling-machine-1", "x": 4, "y": 4,
                                  "output": {"piercing-rounds-magazine": 30}}],
                    "inventory": {"gun-turret": 1, "stone-furnace": 2, "repair-pack": 3},
                    "available_tech": ["gate"], "research": {"queue": []}, "lab_options": []}

    def tearDown(self):
        pilot_carl.GUARD = self.saved

    def test_guard_refuses_economy_moves(self):
        for decision in ({"action": "queue", "tech": "gate"},
                         {"action": "recipe", "target": 6, "recipe": "gear"},
                         {"action": "place", "item": "stone-furnace", "x": 0, "y": 0}):
            with self.assertRaises(ValueError):
                pilot_carl.validate(decision, self.obs)

    def test_guard_reloads_and_repairs(self):
        kind, plan = pilot_carl.validate({"action": "transfer", "source": 6, "target": 5,
                                          "item": "piercing-rounds-magazine", "count": 20}, self.obs)
        self.assertEqual(plan["steps"][-1]["into"], "gun-turret")
        kind, plan = pilot_carl.validate({"action": "repair", "x": 1, "y": 2}, self.obs)
        self.assertEqual(plan["steps"], [{"do": "repair", "x": 1, "y": 2, "radius": 8}])
        kind, plan = pilot_carl.validate({"action": "place", "item": "gun-turret", "x": 3, "y": 3}, self.obs)
        self.assertEqual(plan["steps"][0]["entity"], "gun-turret")


class AmmoTests(unittest.TestCase):
    def setUp(self):
        self.gun = dict(id=1, x=1, y=1, name="gun-turret", input={"firearm-magazine": 3})
        self.factory = dict(id=2, x=4, y=4, name="assembling-machine-1", recipe="firearm-magazine",
                            need={"iron-plate": 4}, input={}, output={})
        self.obs = dict(machines=[self.gun, self.factory], inventory={"iron-plate": 2450},
                        defense={"turrets": 1})

    @patch.object(pilot_carl, "ask_model", side_effect=pilot_carl.NoDecision)
    def test_missing_decision_feeds_existing_assembler(self, model):
        self.assertIn("Feed the existing", pilot_carl.defense_alerts(self.obs)[0])
        decision = pilot_carl.choose(self.obs)
        self.assertEqual(pilot_carl.validate(decision, self.obs)[1]["steps"], [
            {"do": "insert", "into": "assembling-machine-1", "x": 4, "y": 4,
             "item": "iron-plate", "count": 100}])
        self.obs["mailbox"] = "Hold position"
        with self.assertRaises(pilot_carl.NoDecision):
            pilot_carl.choose(self.obs)

    def test_no_unnecessary_or_impossible_feed(self):
        for changes in [dict(unpowered=True), dict(input={"iron-plate": 4}),
                        dict(output={"firearm-magazine": 1}), dict(recipe="piercing-rounds-magazine")]:
            obs = {**self.obs, "machines": [self.gun, {**self.factory, **changes}]}
            self.assertIsNone(pilot_carl.ammo_feed(obs))
        self.obs["inventory"]["iron-plate"] = 3
        self.assertIsNone(pilot_carl.ammo_feed(self.obs))
        self.factory["input"]["iron-plate"] = 1
        self.assertEqual(pilot_carl.ammo_feed(self.obs)["count"], 3)
        self.gun["input"]["firearm-magazine"] = 20
        self.assertIsNone(pilot_carl.ammo_feed(self.obs))

    @patch.object(pilot_carl, "GUARD", True)
    @patch.object(pilot_carl, "ask_model", side_effect=pilot_carl.NoDecision)
    def test_guard_has_no_turret_source_or_feed(self, model):
        with self.assertRaises(pilot_carl.NoDecision):
            pilot_carl.choose(self.obs)
        view = json.loads(model.call_args.args[0].removeprefix(pilot_carl.GUARD_PROMPT))
        self.assertEqual(view["sources"], [])
        self.assertEqual(view["targets"][0]["loaded"], 3)
        self.assertIn("Never take from turrets", pilot_carl.defense_alerts(self.obs)[0])
