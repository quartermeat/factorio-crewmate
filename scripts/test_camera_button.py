import unittest
from unittest.mock import patch, call

import camera_button as camera


def status(following=True, original=True, target="guard"):
    return dict(player="quartermeat", connected=True, following=following, target=target,
                controller=5 if following else 1, has_original_character=original, zoom=0.7)


class TestCamera(unittest.TestCase):
    def setUp(self):
        for name in ("call", "session", "gate", "spawn"):
            mock = patch.object(camera, name)
            setattr(self, name, mock.start())
            self.addCleanup(mock.stop)
        self.session.return_value = ("client", "viewer")
        self.camera = camera.Camera("quartermeat")

    def test_round_trip(self):
        self.call.side_effect = [status(), status(False), status(False), status(), status(), status(target="crew")]
        self.camera.update("Play")
        self.assertTrue(self.camera.active)
        self.camera.update("Spectate")
        self.call.assert_called_with("camera_follow", dict(player="quartermeat", target="guard", zoom=0.7))
        self.assertEqual(self.camera.update("Next")["target"], "crew")
        self.assertEqual(self.gate.call_args_list, [call(False), call(True), call(False)])
        self.spawn.assert_not_called()

    def test_explicit_spawn(self):
        self.call.return_value = status(original=False)
        with self.assertRaises(RuntimeError):
            self.camera.update("Play")
        self.spawn.assert_not_called()
        self.call.side_effect = [status(original=False), status(False)]
        self.camera.update("Spawn & Play")
        self.spawn.assert_called_once()
        self.gate.assert_called_with(True)

    def test_invalid_restore(self):
        self.call.side_effect = [status(), status(original=False)]
        with self.assertRaises(RuntimeError):
            self.camera.update("Play")
        self.assertNotIn(call(True), self.gate.call_args_list)

    def test_client_change(self):
        self.call.side_effect = [status(), status(False), status(False)]
        self.camera.update("Play")
        self.session.return_value = ("other", "viewer")
        self.camera.update()
        self.assertIsNone(self.camera.active)
        self.gate.assert_called_with(False)

    def test_gate_failure(self):
        self.call.side_effect = [status(), status(False)]
        self.gate.side_effect = [RuntimeError("gate failed"), None]
        with self.assertRaises(RuntimeError):
            self.camera.update("Play")
        self.gate.assert_called_with(False)
        self.assertIsNone(self.camera.active)


class TestSpawn(unittest.TestCase):
    @patch.object(camera, "bridge", return_value="created")
    def test_single_fixed_command(self, bridge):
        camera.spawn()
        bridge.assert_called_once()
        verb, command = bridge.call_args.args
        self.assertEqual(verb, "exec")
        self.assertTrue(command.startswith('/sc local p=game.get_player("quartermeat")'))
        self.assertNotIn("\n", command)

    @patch.object(camera, "bridge")
    def test_only_confirmed_creation_succeeds(self, bridge):
        for reply in ("Enemies near spawn", "Cannot execute command", ""):
            with self.subTest(reply=reply):
                bridge.return_value = reply
                with self.assertRaisesRegex(RuntimeError, reply or "No spawn response"):
                    camera.spawn()
