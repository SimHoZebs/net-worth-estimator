import importlib.util
import os
import tempfile
import unittest
from unittest.mock import MagicMock, patch
from pathlib import Path

spec = importlib.util.spec_from_file_location("runtime", Path(__file__).with_name("runtime.py"))
runtime = importlib.util.module_from_spec(spec)
spec.loader.exec_module(runtime)


class RuntimeTests(unittest.TestCase):
    def setUp(self):
        self.provider = MagicMock()
        self.api = MagicMock()
        self.provider.poll.return_value = None
        self.api.poll.return_value = None
        self.handlers = {}

    def signal(self, signum, handler):
        self.handlers[signum] = handler

    def stop_on_sleep(self, _seconds):
        self.handlers[runtime.signal.SIGTERM](None, None)

    def test_api_starts_before_optional_provider_and_shutdown_is_graceful(self):
        launched = []

        def launch(args, **kwargs):
            launched.append(args[0])
            return self.api if args == ["/app/api-boot.sh"] else self.provider

        with patch.object(runtime.signal, "signal", self.signal), \
             patch.object(runtime.subprocess, "Popen", side_effect=launch) as popen, \
             patch.object(runtime.time, "sleep", self.stop_on_sleep):
            self.assertEqual(runtime.run(), 0)
        self.assertEqual(launched, ["/app/api-boot.sh", runtime.sys.executable])
        self.assertEqual(popen.call_count, 2)
        self.provider.terminate.assert_called_once()
        self.api.terminate.assert_called_once()
        self.provider.wait.assert_called_once()
        self.api.wait.assert_called_once()

    def test_provider_exit_after_startup_leaves_api_running(self):
        self.provider.poll.return_value = 1
        self.provider.returncode = 1
        with patch.object(runtime.signal, "signal", self.signal), \
             patch.object(runtime.subprocess, "Popen", side_effect=[self.api, self.provider]), \
             patch.object(runtime.time, "sleep", self.stop_on_sleep):
            self.assertEqual(runtime.run(), 0)
        self.assertEqual(self.api.poll.call_count, 2)
        self.api.terminate.assert_called_once()
        self.provider.wait.assert_called_once()
        self.provider.terminate.assert_not_called()

    def test_provider_launch_failure_leaves_api_running(self):
        with patch.object(runtime.signal, "signal", self.signal), \
             patch.object(runtime.subprocess, "Popen", side_effect=[self.api, OSError("missing ML")]) as popen, \
             patch.object(runtime.time, "sleep", self.stop_on_sleep):
            self.assertEqual(runtime.run(), 0)
        self.assertEqual(popen.call_count, 2)
        self.api.terminate.assert_called_once()

    def test_seed_failure_leaves_api_running(self):
        with patch.object(runtime.signal, "signal", self.signal), \
             patch.object(runtime.subprocess, "Popen", return_value=self.api) as popen, \
             patch.object(runtime, "maybe_install_seed", side_effect=RuntimeError("bad seed")), \
             patch.object(runtime.time, "sleep", self.stop_on_sleep):
            self.assertEqual(runtime.run(), 0)
        self.assertEqual(popen.call_count, 1)
        self.api.terminate.assert_called_once()

    def test_disabled_provider_is_not_started_and_api_uses_deterministic_mode(self):
        def launch(args, **kwargs):
            self.assertEqual(args, ["/app/api-boot.sh"])
            self.assertNotIn("ML_JUDGMENT_URL", kwargs["env"])
            return self.api

        with patch.dict(os.environ, {"ML_DISABLE": "1", "ML_JUDGMENT_URL": "http://127.0.0.1:8766"}), \
             patch.object(runtime.signal, "signal", self.signal), \
             patch.object(runtime.subprocess, "Popen", side_effect=launch) as popen, \
             patch.object(runtime.time, "sleep", self.stop_on_sleep):
            self.assertEqual(runtime.run(), 0)
        self.assertEqual(popen.call_count, 1)
        self.api.terminate.assert_called_once()

    def test_api_exit_stops_provider_and_reports_failure(self):
        self.api.poll.return_value = 0
        self.api.returncode = 0
        with patch.object(runtime.signal, "signal"), \
             patch.object(runtime.subprocess, "Popen", side_effect=[self.api, self.provider]):
            with self.assertRaisesRegex(RuntimeError, "API child exited"):
                runtime.run()
        self.provider.terminate.assert_called_once()

    def test_maintenance_marker_serves_readiness_without_starting_writers(self):
        with tempfile.TemporaryDirectory() as directory:
            marker = Path(directory) / "waypoint-maintenance"
            marker.write_text("")
            docroot = Path(directory) / "maintenance"
            with patch.object(runtime, "MAINTENANCE_MARKER", str(marker)), \
                 patch.object(runtime, "MAINTENANCE_ROOT", str(docroot)), \
                 patch.object(runtime.signal, "signal") as install_signal, \
                 patch.object(runtime.subprocess, "Popen") as popen, \
                 patch.object(runtime.os, "execv") as execv:
                self.assertEqual(runtime.run(), 0)
            self.assertEqual((docroot / "readyz").read_text(), "maintenance\n")

        execv.assert_called_once()
        executable, argv = execv.call_args.args
        self.assertEqual(executable, runtime.sys.executable)
        self.assertEqual(argv[:3], [runtime.sys.executable, "-m", "http.server"])
        self.assertEqual(argv[argv.index("--directory") + 1], str(docroot))
        popen.assert_not_called()
        install_signal.assert_not_called()


if __name__ == "__main__":
    unittest.main()
