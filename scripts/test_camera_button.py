from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock, patch

import camera_button as camera


def status(following=True, original=True, target="guard"):
    return dict(player="quartermeat", connected=True, following=following, target=target,
                controller=5 if following else 1, has_original_character=original, zoom=0.7)


class TestCamera(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        marker = patch.object(camera, "RETURN", Path(tmp.name) / "camera-return.json")
        marker.start()
        self.addCleanup(marker.stop)
        for name in ("call", "session", "lock", "spawn", "native"):
            mock = patch.object(camera, name)
            setattr(self, name, mock.start())
            self.addCleanup(mock.stop)
        self.session.return_value = ("client", "viewer")
        self.native.return_value = 0
        self.camera = camera.Camera("quartermeat")

    def test_round_trip(self):
        self.call.side_effect = [status(), status(False), status(), status(), status(), status(target="crew")]
        self.camera.update("Play")
        self.native.assert_called_with("play")
        self.native.return_value = 123
        self.camera.update("Spectate")
        self.call.assert_called_with("camera_follow", dict(player="quartermeat", target="guard", zoom=0.7))
        self.native.assert_called_with("spectate")
        self.native.return_value = 0
        self.camera.update()
        self.assertEqual(self.camera.update("Next")["target"], "crew")
        self.lock.assert_called_once_with()
        self.spawn.assert_not_called()

    def test_explicit_spawn(self):
        self.call.return_value = status(original=False)
        with self.assertRaises(RuntimeError):
            self.camera.update("Play")
        self.spawn.assert_not_called()
        self.call.side_effect = [status(original=False), status(False)]
        self.camera.update("Spawn & Play")
        self.spawn.assert_called_once()
        self.native.assert_called_with("play")

    def test_invalid_restore(self):
        self.call.side_effect = [status(), status(original=False)]
        with self.assertRaises(RuntimeError):
            self.camera.update("Play")
        self.native.assert_called_once_with("status")

    def test_manual_exit_and_overlay_restart(self):
        self.call.side_effect = [status(), status(False), status(False), status()]
        self.camera.update("Play")
        restarted = camera.Camera("quartermeat")
        for pid in (456, -1, 0):
            self.native.return_value = pid
            restarted.update()
        self.call.assert_called_with("camera_follow", dict(player="quartermeat", target="guard", zoom=0.7))
        self.assertFalse(camera.RETURN.exists())

    def test_client_change(self):
        self.call.side_effect = [status(), status(False)]
        self.session.side_effect = [("client", "viewer"), ("other", "viewer")]
        with self.assertRaises(RuntimeError):
            self.camera.update("Play")
        self.native.assert_called_once_with("status")

    def test_launch_failure_recovery(self):
        self.call.side_effect = [status(), status(False), status(False), status()]
        self.native.side_effect = [0, RuntimeError("failed"), -1, 0]
        with self.assertRaises(RuntimeError):
            self.camera.update("Play")
        self.camera.update()
        self.camera.update()
        self.call.assert_called_with("camera_follow", dict(player="quartermeat", target="guard", zoom=0.7))

    @patch.object(camera.subprocess, "check_output", return_value="123\nX=-200\nY=4\nWIDTH=3440\n")
    def test_native_position_only_when_focused(self, output):
        self.assertEqual(camera.native_position(123, 90), (1475, 8))
        self.assertIsNone(camera.native_position(456, 90))


class TestNavigation(unittest.TestCase):
    def test_hold_scroll_tap_and_focus_loss(self):
        view = Mock()
        view.held = set()
        view.input_process.poll.return_value = None
        view.input_process.stdout.read.side_effect = [b">w\n+\n", b"", b"<w\n>d\n<d\n-\n", b">a\nreset\n"]
        for _ in range(4):
            camera.Button.navigate(view)
        self.assertEqual(view.camera.request.call_count, 3)
        args = [c.kwargs for c in view.camera.request.call_args_list]
        self.assertEqual(args, [dict(dx=0, dy=-1, wheel=1), dict(dx=0, dy=-1, wheel=0),
                                dict(dx=1, dy=0, wheel=-1)])


class TestSession(unittest.TestCase):
    @patch.object(camera, "process")
    @patch.object(camera.Path, "read_text", side_effect=["21", "42"])
    @patch.object(camera.subprocess, "check_output", return_value="/factorio-watch-local.service")
    def test_view_only(self, output, read, process):
        process.side_effect = [[str(camera.VIEW / "client/config.ini")],
                               ["-ViewOnly", "localhost::5903", str(camera.VIEW / "vncpasswd"),
                                "-AcceptClipboard=0", "-SendClipboard=0"]]
        self.assertEqual(camera.session(), ("21", "42"))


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
