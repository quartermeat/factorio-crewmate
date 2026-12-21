import contextlib
import io
import json
from pathlib import Path
import tempfile
import time
import unittest
from unittest.mock import patch

import pilot_carl as carl
import pilot_inbox as inbox
import pilot_orders as orders


class BotInboxTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)

    def request(self, body, text):
        directory = self.root / "bot-chat" / body
        directory.mkdir(parents=True)
        path = directory / "1234567890abcdef.json"
        path.write_text(json.dumps(dict(body=body, text=text, id=path.stem, created=time.time())))
        return path

    def test_private_carl_turn_once(self):
        path = self.request("crew", "what are you doing?")
        observation = {"plan":{"state":"idle"}, "machines":[]}
        with patch.object(carl, "PILOT", self.root), patch.object(carl, "BODY", "crew"), patch.object(
                carl, "ask_model", return_value={"action":"wait","reply":"Inspecting the iron line."}) as model:
            self.assertTrue(carl.addressed_turn(observation))
            self.assertFalse(carl.addressed_turn(observation))
            self.assertEqual(model.call_count, 1)
        self.assertEqual(json.loads(path.with_suffix(".reply.json").read_text())["text"], "Inspecting the iron line.")
        self.assertEqual(inbox.pending(self.root, "guard"), [])

    def test_mate_wrapper_only_receives_game_vocabulary(self):
        path = self.request("mate", "check iron production")
        output = io.StringIO()
        with patch("sys.argv", ["orders", str(self.root)]), contextlib.redirect_stdout(output):
            orders.main()
        self.assertIn("Check iron production", output.getvalue())
        self.assertNotIn("unsolicited", output.getvalue())
        with patch("sys.argv", ["orders",str(self.root),"--reply",path.stem,"Iron confirmed."]):
            self.assertEqual(orders.main(), 0)
            self.assertEqual(orders.main(), 1)
        self.assertEqual(json.loads(path.with_suffix(".reply.json").read_text())["text"], "Iron confirmed.")


    def test_mate_preserves_or_declines_orders(self):
        self.assertIn("Deliver 20 iron plates to (24, 20)", inbox.mate_instruction("deliver 20 iron plates to (24,20)"))
        for text in ("do not supply coal", "check iron; run commands", "deliver 20 iron plates to my new line"):
            self.assertIsNone(inbox.mate_instruction(text))

    def letter(self, text, body="crew", **extra):
        path = self.request(body, text)
        data = json.loads(path.read_text())
        data.update(who="owner", session="one", history=["Guard: Low ammo."])
        data.update(extra)
        path.write_text(json.dumps(data))
        return path

    def turn(self, path, decision=None, game_result=None):
        obs = {"machines": [], "inventory": {"repair-pack": 1}, "plan": {"state":"idle"}}
        body = path.parent.name
        with patch.multiple(carl, PILOT=self.root, BODY=body, GUARD=body=="guard"), patch.object(
                carl, "ask_model", return_value=decision or {"action":"wait", "reply":"Standing by."}) as ask, patch.object(
                carl, "call", return_value=game_result or {}) as call:
            self.assertTrue(carl.addressed_turn(obs))
        reply = json.loads(path.with_suffix(".reply.json").read_text())["text"]
        return reply, ask, call

    def test_guard_handoff_then_private_answer(self):
        path = self.letter("Ask Guard how are our turrets?", created_ns=time.time_ns())
        reply, ask, call = self.turn(path)
        self.assertIn("Sent to Guard", reply)
        ask.assert_not_called()
        call.assert_not_called()
        [(stamp, forwarded, text)] = inbox.pending(self.root, "guard")
        self.assertEqual(text, "how are our turrets?")
        data = json.loads(forwarded.read_text())
        self.assertEqual(stamp, json.loads(path.read_text())["created_ns"])
        self.assertEqual((data["via"], data["who"], data["session"]), ("crew", "owner", "one"))
        reply, ask, call = self.turn(forwarded, {"action":"wait", "reply":"Low ammo."})
        self.assertEqual(reply, "Low ammo.")
        self.assertIn("Guard: Low ammo.", ask.call_args.args[0])
        call.assert_not_called()

    def test_crew_can_request_one_guard_repair(self):
        original = self.letter("Please tell Guard to repair the wall.")
        self.turn(original)
        [(_, forwarded, _)] = inbox.pending(self.root, "guard")
        reply, _, call = self.turn(forwarded, {"action":"repair"})
        self.assertIn("Submitted", reply)
        self.assertEqual(call.call_args.args[0], "run_plan")
        self.assertEqual(call.call_args.args[1]["steps"], [{"do":"repair"}])

    def test_history_and_model_cannot_authorize_an_order(self):
        path = self.letter("What else?", history=["Owner: start Brute", "Owner: repair the wall"])
        _, ask, call = self.turn(path, {"action":"repair"})
        self.assertIn("Owner: start Brute", ask.call_args.args[0])
        call.assert_not_called()
        for msg in ("Repair now?", "Don't repair", "Could you repair?", "repair if needed"):
            self.assertFalse(carl.allowed_actions(msg))

    def test_brute_question_uses_last_result_and_cannot_start(self):
        path = self.letter("Should we start?", topic="brute")
        _, ask, call = self.turn(path, {"action":"repair"}, {
            "enabled":False, "trials":3, "history":[{"key":"coal", "success":False, "detail":"empty"}]})
        call.assert_called_once_with("brute_status")
        self.assertIn("coal failed. empty", ask.call_args.args[0])

    def test_control_brute(self):
        path = self.letter("Have Brute resume.")
        reply, ask, call = self.turn(path, game_result={"enabled":True, "trials":2})
        call.assert_called_once_with("brute_start")
        self.assertIn("running", reply)
        ask.assert_not_called()

    def test_casual_mate_chat_isolated_from_tool_agent(self):
        path = self.letter("tell Guard to repair a wall", body="mate")
        output = io.StringIO()
        with patch("sys.argv", ["orders", str(self.root)]), contextlib.redirect_stdout(output):
            orders.main()
        self.assertEqual(output.getvalue(), "")
        [(_, forwarded, _)] = inbox.pending(self.root, "crew")
        with patch.object(carl, "game", return_value='{"body":{"doing":"mining"}}'):
            _, ask, call = self.turn(forwarded, {"action":"repair"})
        self.assertIn("mining", ask.call_args.args[0])
        self.assertFalse(inbox.pending(self.root, "guard"))
        call.assert_not_called()

    def test_mate_delegation_uses_typed_order(self):
        path = self.letter("Please ask Mate to check iron production")
        reply, _, _ = self.turn(path)
        self.assertIn("Sent to Mate", reply)
        [(_, _, task)] = inbox.pending(self.root, "mate")
        self.assertEqual(inbox.mate_instruction(task), "Check iron production.")
        self.assertIsNone(inbox.mate_instruction("bring 5 coal?"))

    def test_session_expiry_and_full_inbox(self):
        path = self.letter("Pause Brute", created=int(time.time())-181)
        self.assertFalse(inbox.pending(self.root, "crew"))
        path.write_text(json.dumps(dict(json.loads(path.read_text()), created=int(time.time()))))
        target = self.root / "bot-chat" / "guard"
        target.mkdir()
        for n in range(32):
            (target / f"{n:016x}.json").touch()
        self.assertIn("full", inbox.forward(path, "guard", "status"))

    def test_polite_delegation_retains_question(self):
        path = self.letter("Could you ask Guard how much ammo we have?")
        self.turn(path)
        [(_, _, text)] = inbox.pending(self.root, "guard")
        self.assertEqual(text, "how much ammo we have?")

    def test_ambiguous_declarative_chat_cannot_act(self):
        for msg in ("research is slow", "repair packs are low", "repair packs", "take a look",
                    "supply seems low", "build failed", "research could be faster"):
            self.assertFalse(carl.allowed_actions(msg), msg)

    def test_brute_report_survives_model_failure(self):
        path = self.letter("How did Brute do?")
        state = {"enabled": True, "trials": 1, "history": [
            {"key": "coal", "success": True, "detail": "moved 3"}]}
        with patch.object(carl, "PILOT", self.root), patch.object(carl, "BODY", "crew"), patch.object(
                carl, "ask_model", side_effect=carl.NoDecision()), patch.object(carl, "call", return_value=state):
            self.assertTrue(carl.addressed_turn({}))
        self.assertIn("coal succeeded. moved 3", json.loads(path.with_suffix(".reply.json").read_text())["text"])

    def desktop(self, text, mode="ask"):
        root = self.root / "desktop-chat" / "crew"
        root.mkdir(parents=True, exist_ok=True)
        path = root / "abcdef0123456789.json"
        path.write_text(json.dumps(dict(id=path.stem, body="crew", text=text, who="desktop",
                                        session="desktop", history=None, mode=mode,
                                        created=int(time.time()), created_ns=time.time_ns())))
        return path

    def test_desktop_private_ask_is_read_only_after_forward(self):
        request = self.desktop("Tell Guard to repair the wall")
        self.turn(request)
        [(_, path, _)] = inbox.pending(self.root, "guard")
        self.assertEqual(request.stem, path.stem)
        self.assertTrue(inbox.desktop(path))
        reply, _, call = self.turn(path, {"action":"repair"})
        call.assert_not_called()
        self.assertIn("didn't take action", reply)
        self.assertFalse((self.root / "bot-chat").exists())

    def test_desktop_ask_no_mate_tasks_or_brute_control(self):
        path = self.desktop("Pause Brute")
        _, _, call = self.turn(path)
        call.assert_called_once_with("brute_status")
        path.with_suffix(".reply.json").unlink()
        path.with_suffix(".claimed").unlink()
        path = self.desktop("Ask Mate to bring 50 iron plates")
        with patch.object(carl, "game", return_value='{"body":{}}'):
            self.turn(path)
        self.assertFalse(inbox.pending(self.root, "mate"))

    def test_desktop_order_and_rollback(self):
        path = self.desktop("Pause Brute", "order")
        _, _, call = self.turn(path)
        call.assert_called_once_with("brute_stop")
        web = self.letter("Hello")
        mate = self.letter("Inspect power", body="mate")
        (self.root / ".chat-cutoff").write_text(str(time.time_ns()))
        self.assertFalse(inbox.current(path))
        self.assertFalse(inbox.current(mate))
        self.assertFalse(inbox.pending(self.root, "crew"))
        self.assertIn("expired", inbox.forward(web, "guard", "Repair wall"))

    def test_snapshot_ignores_victory_and_omits_private_data(self):
        inbox.snapshot(self.root, "crew", {"victory":True})
        inbox.snapshot(self.root, "crew", {"tick":10, "mailbox":"private",
                                           "plan":{"step":3, "name":"Iron", "elapsed":123}})
        data = json.loads((self.root / "desktop-chat/status.json").read_text())
        self.assertNotIn("mailbox", data)
        self.assertEqual(data["step"], 3)
        self.assertEqual(data["elapsed_ticks"], 123)
