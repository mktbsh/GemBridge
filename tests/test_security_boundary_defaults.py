from pathlib import Path
from tempfile import TemporaryDirectory
from types import SimpleNamespace
from unittest import TestCase
from unittest.mock import patch
import os
import stat

from gateway import exec_policy, file_ops
from gateway.mcp.dispatch import authorize_capability


class FilePermissionsTests(TestCase):
    @staticmethod
    def mode(path):
        return stat.S_IMODE(path.stat().st_mode)

    @staticmethod
    def write(path, value):
        file_ops._atomic_write_bytes(path, value)

    @staticmethod
    def new_path(directory):
        return Path(directory) / "notes.txt"

    def test_atomic_write_publishes_expected_bytes(self):
        with TemporaryDirectory() as directory:
            path = self.new_path(directory)
            self.write(path, b"old")
            self.write(path, b"new")
            self.assertEqual(path.read_bytes(), b"new")
            self.assertEqual(list(path.parent.iterdir()), [path])

    def test_posix_permissions_and_failed_restore(self):
        if os.name == "nt":
            self.skipTest("POSIX file modes are not available")
        with TemporaryDirectory() as directory:
            path = self.new_path(directory)
            self.write(path, b"old")
            self.assertEqual(self.mode(path) & 0o077, 0)
            path.chmod(0o640)
            self.write(path, b"new")
            self.assertEqual(self.mode(path), 0o640)
            with patch.object(file_ops.os, "fchmod", side_effect=PermissionError):
                with self.assertRaises(PermissionError):
                    self.write(path, b"not published")
            self.assertEqual(path.read_bytes(), b"new")
            self.assertEqual(self.mode(path), 0o640)
            self.assertEqual(list(path.parent.iterdir()), [path])


class ExecutionBoundaryTests(TestCase):
    def test_go_proxy_settings_follow_proxy_policy(self):
        with TemporaryDirectory() as directory:
            context = SimpleNamespace(
                get_workspace_root=lambda: Path(directory),
                env_passthrough_keys={"GOPROXY"},
                bin_dir=Path(directory),
                home_dir=Path(directory),
                extra_path_dirs=[],
            )
            with patch.dict(os.environ, {"GOPROXY": "https://proxy.example,direct"}, clear=True):
                self.assertEqual(exec_policy._safe_subprocess_env(context)["GOPROXY"], "https://proxy.example,direct")
            with patch.dict(os.environ, {"GOPROXY": "https://user:placeholder@proxy.example"}, clear=True):
                self.assertNotIn("GOPROXY", exec_policy._safe_subprocess_env(context))

    def test_mcp_requires_a_known_effective_profile(self):
        runtime = SimpleNamespace(mcp_hub=None)
        allowed, status, _ = authorize_capability(runtime, None, "read_file", {}, "unknown", False)
        self.assertFalse(allowed)
        self.assertEqual(status, 403)
