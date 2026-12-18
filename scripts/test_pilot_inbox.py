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
