# Copyright (C) 2026 The Android Open Source Project
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#      http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

import unittest
import tempfile
import shutil
import json
import io
import os
from pathlib import Path
from typing import Optional, Any
from unittest.mock import patch, MagicMock, PropertyMock
from api.env import BuildContext
from api.build import build_targets, parse_build_error_proto, BuildError, strip_ansi_codes
from build_error_proto import build_error_pb2
from build_progress_proto import build_progress_pb2
import time
from api.config import get_build_vars, get_aconfig_flag
from api.ninja import query_ninja_target, depends_on, get_command
from api.module import get_module_info

# Constants for testing
TEST_PRODUCT = "aosp_cf_x86_64_only_phone"
TEST_RELEASE = "trunk_staging"
TEST_VARIANT = "userdebug"

class TestApi(unittest.TestCase):
    _test_root: str
    ctx: BuildContext

    @classmethod
    def setUpClass(cls) -> None:
        """Setup a fake build environment."""
        cls._test_root = tempfile.mkdtemp(prefix="android_build_test_")

        # Initialize Context with OUT_DIR override
        cls.ctx = BuildContext(
            TEST_PRODUCT,
            TEST_RELEASE,
            TEST_VARIANT,
            env_overrides={"OUT_DIR": "out"}
        )

        # Create base directories
        out_dir = Path(cls._test_root) / "out"
        out_dir.mkdir(parents=True, exist_ok=True)

        # Create fake module-info.json
        module_info = {
            "SystemUI": {
                "class": ["APPS"],
                "path": ["frameworks/base/packages/SystemUI"],
                "installed": [str(out_dir / f"{TEST_PRODUCT}/system/priv-app/SystemUI/SystemUI.apk")],
                "compatibility_suites": [],
                "test_config": []
            }
        }
        target_product_out = out_dir / "target/product" / TEST_PRODUCT
        target_product_out.mkdir(parents=True, exist_ok=True)
        with open(target_product_out / "module-info.json", "w") as f:
            json.dump(module_info, f)

        # Create fake combined-*.ninja
        ninja_content = """
build out/target/product/test/system/priv-app/SystemUI/SystemUI.apk: android_app frameworks/base/packages/SystemUI/AndroidManifest.xml
  validation: out/target/product/test/system/priv-app/SystemUI/SystemUI.apk.vdex

build nothing: phony
"""
        with open(out_dir / f"combined-{TEST_PRODUCT}.ninja", "w") as f:
            f.write(ninja_content)

    @classmethod
    def tearDownClass(cls) -> None:
        """Cleanup the temp dir."""
        if hasattr(cls, "_test_root"):
            shutil.rmtree(cls._test_root)

    def setUp(self) -> None:
        # Mock BuildContext.env globally
        self.env_patcher = patch.object(BuildContext, "env", new_callable=PropertyMock)
        self.mock_env = self.env_patcher.start()

        # Ensure paths are absolute and consistent
        root = str(Path(self._test_root).resolve())
        self.mock_env.return_value = {
            "ANDROID_BUILD_TOP": root,
            "OUT_DIR": "out",
            "TARGET_PRODUCT": TEST_PRODUCT,
            "ANDROID_PRODUCT_OUT": str(Path(root) / "out/target/product" / TEST_PRODUCT),
            "ANDROID_SOONG_HOST_OUT": "out/host/linux-x86"
        }

    def tearDown(self) -> None:
        self.env_patcher.stop()

    @patch("subprocess.Popen")
    def test_build_targets_success(self, mock_popen: MagicMock) -> None:
        mock_proc = MagicMock()
        mock_proc.returncode = 0
        mock_proc.wait.return_value = 0
        mock_proc.communicate.return_value = ("", "")
        mock_popen.return_value = mock_proc

        result = build_targets(self.ctx, ["nothing"])

        self.assertTrue(result.success)

    @patch("subprocess.Popen")
    def test_build_targets_clean(self, mock_popen: MagicMock) -> None:
        mock_proc = MagicMock()
        mock_proc.returncode = 0
        mock_proc.wait.return_value = 0
        mock_proc.communicate.return_value = ("", "")

        mock_popen.side_effect = [mock_proc, mock_proc]

        result = build_targets(self.ctx, ["nothing"], clean=True)

        self.assertTrue(result.success)
        self.assertEqual(mock_popen.call_count, 2)

    @patch("subprocess.Popen")
    def test_build_targets_failure(self, mock_popen: MagicMock) -> None:
        mock_proc = MagicMock()
        mock_proc.returncode = 1
        mock_proc.wait.return_value = 1
        mock_proc.communicate.return_value = ("", "")

        root = self.mock_env.return_value["ANDROID_BUILD_TOP"]
        build_error_path = Path(root) / "out" / "build_error"
        build_error_path.parent.mkdir(parents=True, exist_ok=True)

        def write_build_error(*args: Any, **kwargs: Any) -> MagicMock:
            pb = build_error_pb2.BuildError()  # type: ignore
            err = pb.action_errors.add()
            err.description = "target"
            err.output = "compiler error"
            err.error = "something broke"
            build_error_path.write_bytes(pb.SerializeToString())
            return mock_proc

        mock_popen.side_effect = write_build_error

        result = build_targets(self.ctx, ["nothing"])

        self.assertFalse(result.success)
        self.assertEqual(result.exit_code, 1)
        self.assertIsNotNone(result.failure_details)
        assert result.failure_details is not None
        self.assertEqual(result.failure_details[0].message, "compiler error")

    @patch("subprocess.Popen")
    def test_build_targets_failure_fallback_stderr(self, mock_popen: MagicMock) -> None:
        mock_proc = MagicMock()
        mock_proc.returncode = 1
        mock_proc.wait.return_value = 1
        mock_proc.communicate.return_value = ("", "error: cts/tests/Android.bp:10:1: module not found")
        mock_popen.return_value = mock_proc

        # Ensure no build_error exists
        root = self.mock_env.return_value["ANDROID_BUILD_TOP"]
        build_error_path = Path(root) / "out" / "build_error"
        if build_error_path.exists():
            build_error_path.unlink()

        result = build_targets(self.ctx, ["nothing"])

        self.assertFalse(result.success)
        self.assertEqual(result.exit_code, 1)
        self.assertIsNotNone(result.failure_details)
        assert result.failure_details is not None
        self.assertIn("error: cts/tests/Android.bp:10:1: module not found", result.failure_details[0].message)

    def test_parse_build_error_proto_success(self) -> None:
        pb = build_error_pb2.BuildError()  # type: ignore
        err = pb.action_errors.add()
        err.description = "//my:target"
        err.command = "javac"
        err.output = "error at line 1"
        err.artifacts.append("out.jar")
        err.error = "exit=1"
        pb.error_messages.append("general error")

        result = parse_build_error_proto(pb.SerializeToString())

        self.assertEqual(len(result), 2)
        self.assertEqual(result[0].target, "//my:target")
        self.assertEqual(result[0].outputs, "out.jar")
        self.assertEqual(result[0].message, "error at line 1")
        self.assertEqual(result[1].message, "general error")

    def test_parse_build_error_proto_with_temp_dir(self) -> None:
        pb = build_error_pb2.BuildError()  # type: ignore
        err = pb.action_errors.add()
        err.description = "//my:target"
        err.command = "javac -g file.java"
        err.output = "error"

        err2 = pb.action_errors.add()
        err2.description = "//my:target2"
        err2.command = "javac -g file2.java"
        err2.output = "error2"

        with tempfile.TemporaryDirectory() as temp_dir:
            result = parse_build_error_proto(pb.SerializeToString(), temp_dir=Path(temp_dir))
            self.assertEqual(len(result), 2)

            path1 = Path(result[0].path_to_command) if result[0].path_to_command else Path("")
            self.assertEqual(path1.name, "command.txt")
            self.assertEqual(path1.read_text(), "javac -g file.java")

            path2 = Path(result[1].path_to_command) if result[1].path_to_command else Path("")
            self.assertEqual(path2.name, "command.1.txt")
            self.assertEqual(path2.read_text(), "javac -g file2.java")

    def test_parse_build_error_proto_empty(self) -> None:
        """Verify empty proto returns an empty list without artificial fallback messages."""
        pb = build_error_pb2.BuildError()
        result = parse_build_error_proto(pb.SerializeToString())
        self.assertEqual(result, [])

    def test_parse_build_error_proto_malformed(self) -> None:
        binary_content = b"malformed binary protobuf"
        result = parse_build_error_proto(binary_content)
        self.assertEqual(len(result), 1)
        self.assertIn("Failed to parse out/build_error protobuf", result[0].message)

    def test_parse_build_error_proto_ansi(self) -> None:
        pb = build_error_pb2.BuildError()
        err = pb.action_errors.add()
        err.description = "//my:target"
        err.output = "\x1b[31;1mFAILED: //.:target\x1b[0m\nsome_file.cpp:1: \x1b[31merror:\x1b[0m undeclared identifier"

        result = parse_build_error_proto(pb.SerializeToString())

        self.assertEqual(len(result), 1)
        self.assertIn("undeclared identifier", result[0].message)
        self.assertNotIn("\x1b[", result[0].message or "")

    def test_strip_ansi_codes_all_sequences(self) -> None:
        """Verify strip_ansi_codes removes 2-byte Fe escapes and CSI color sequences."""
        self.assertEqual(strip_ansi_codes("\x1b[31;1mError!\x1b[0m"), "Error!")
        self.assertEqual(strip_ansi_codes("\x1bMReverse Index"), "Reverse Index")
        self.assertEqual(strip_ansi_codes("\x1b\\String Terminator"), "String Terminator")
        self.assertEqual(strip_ansi_codes("\x1b]OSC Command"), "OSC Command")
        self.assertEqual(strip_ansi_codes("\x1b^Privacy Message"), "Privacy Message")
        self.assertEqual(strip_ansi_codes("\x1b_Application Program"), "Application Program")

    @patch("subprocess.Popen")
    def test_extract_fallback_errors_multiline(self, mock_popen: MagicMock) -> None:
        """Verify multi-line blueprint syntax error details are preserved completely."""
        mock_proc = MagicMock()
        mock_proc.returncode = 1
        mock_proc.wait.return_value = 1
        multiline_err = "FAILED: out/soong/build.ninja\nbuild/soong/Android.bp:50:1: expected '}', found 'EOF'\n  caused by missing brace"
        mock_proc.communicate.return_value = ("", multiline_err)
        mock_popen.return_value = mock_proc

        root = self.mock_env.return_value["ANDROID_BUILD_TOP"]
        build_error_path = Path(root) / "out" / "build_error"
        if build_error_path.exists():
            build_error_path.unlink()

        result = build_targets(self.ctx, ["nothing"])
        self.assertFalse(result.success)
        self.assertIsNotNone(result.failure_details)
        assert result.failure_details is not None
        self.assertEqual(result.failure_details[0].message, multiline_err)

    @patch("subprocess.run")
    def test_get_build_vars(self, mock_run: MagicMock) -> None:
        mock_result = MagicMock()
        mock_result.returncode = 0
        mock_result.stdout = "VAR1='val1'\nVAR2='val2'"
        mock_run.return_value = mock_result

        vars_dict = get_build_vars(self.ctx, "VAR1", "VAR2")
        self.assertEqual(vars_dict.get("VAR1"), "val1")

    @patch("subprocess.run")
    def test_aconfig(self, mock_run: MagicMock) -> None:
        delim = "^|^"
        output = delim.join(["pkg", "name", "ns", "desc", "bug", "ENABLED", "RW", "false", "true", "sys", "{}"])

        mock_result = MagicMock()
        mock_result.returncode = 0
        mock_result.stdout = output

        mock_out_dir = MagicMock()
        mock_out_dir.returncode = 0
        mock_out_dir.stdout = "OUT_DIR='out'"

        mock_run.side_effect = [mock_out_dir, mock_result]

        root = self.mock_env.return_value["ANDROID_BUILD_TOP"]
        aconfig_path = Path(root) / "out/host/linux-x86/bin/aconfig"
        aconfig_path.parent.mkdir(parents=True, exist_ok=True)
        aconfig_path.touch()

        db_path = Path(root) / "out/soong/.intermediates/all_aconfig_declarations.pb"
        db_path.parent.mkdir(parents=True, exist_ok=True)
        db_path.touch()

        with patch("api.config.build_targets") as mock_build:
            flag = get_aconfig_flag(self.ctx, "pkg", "name")

        self.assertEqual(flag.state, "ENABLED")

    @patch("subprocess.run")
    def test_ninja_query(self, mock_run: MagicMock) -> None:
        mock_out_dir = MagicMock()
        mock_out_dir.returncode = 0
        mock_out_dir.stdout = "OUT_DIR='out'"

        mock_result = MagicMock()
        mock_result.returncode = 0
        mock_result.stdout = """
target:
  input: rule
    dep
    | implicit_dep
    || order_only_dep
  outputs:
    out
  validations:
    validation_a
    validation_b
  validation for:
    validation_for_a
    validation_for_b
"""

        mock_run.side_effect = [mock_out_dir, mock_result]

        q = query_ninja_target(self.ctx, "target")
        self.assertIn("dep", q.explicit_deps)
        self.assertIn("implicit_dep", q.implicit_deps)
        self.assertIn("order_only_dep", q.order_only_deps)
        self.assertIn("validation_a", q.validations)
        self.assertIn("validation_b", q.validations)
        self.assertIn("validation_for_a", q.validations_for)
        self.assertIn("validation_for_b", q.validations_for)

    @patch("subprocess.run")
    def test_check_dependency(self, mock_run: MagicMock) -> None:
        mock_out_dir = MagicMock()
        mock_out_dir.returncode = 0
        mock_out_dir.stdout = "OUT_DIR='out'"

        mock_result = MagicMock()
        mock_result.returncode = 0
        mock_result.stdout = "target\nsource"

        mock_run.side_effect = [mock_out_dir, mock_result]

        is_dep, chain = depends_on(self.ctx, "source", "target")
        self.assertTrue(is_dep)

    @patch("subprocess.run")
    def test_get_command(self, mock_run: MagicMock) -> None:
        mock_out_dir = MagicMock()
        mock_out_dir.returncode = 0
        mock_out_dir.stdout = "OUT_DIR='out'"

        mock_result = MagicMock()
        mock_result.returncode = 0
        mock_result.stdout = "command"

        mock_run.side_effect = [mock_out_dir, mock_result, mock_out_dir, mock_result]

        cmds = get_command(self.ctx, "target")
        self.assertEqual(cmds, ["command"])

    @patch("api.module.get_build_vars")
    def test_module_info(self, mock_get_build_vars: MagicMock) -> None:
        root = self.mock_env.return_value["ANDROID_BUILD_TOP"]
        mock_get_build_vars.return_value = {"PRODUCT_OUT": str(Path(root) / "out/target/product" / TEST_PRODUCT)}

        mod_info = get_module_info(self.ctx, "SystemUI")
        self.assertEqual(mod_info.name, "SystemUI")

    def test_get_lock_file_path_relative(self) -> None:
        from api.build import get_lock_file_path
        lock_path = get_lock_file_path(self.ctx)
        expected = Path(self._test_root) / "out/.lock"
        self.assertEqual(lock_path, expected)

    def test_get_lock_file_path_absolute(self) -> None:
        from api.build import get_lock_file_path
        abs_out = Path(self._test_root) / "custom_out"
        old_out = self.mock_env.return_value.get("OUT_DIR")
        try:
            self.mock_env.return_value["OUT_DIR"] = str(abs_out)
            lock_path = get_lock_file_path(self.ctx)
            self.assertEqual(lock_path, abs_out / ".lock")
        finally:
            self.mock_env.return_value["OUT_DIR"] = old_out

    def test_check_build_lock_no_lock(self) -> None:
        from api.build import check_build_lock
        check_build_lock(self.ctx)

    def test_check_build_lock_unlocked_file_passes(self) -> None:
        from api.build import check_build_lock
        lock_file = Path(self._test_root) / "out/.lock"
        lock_file.touch()
        try:
            check_build_lock(self.ctx)
        finally:
            if lock_file.exists():
                lock_file.unlink()

    def test_check_build_lock_with_lock_raises_build_error(self) -> None:
        import fcntl
        from api.build import check_build_lock, BuildError
        lock_file = Path(self._test_root) / "out/.lock"
        lock_file.touch()
        f = open(lock_file, "w")
        fcntl.flock(f.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
        try:
            with self.assertRaises(BuildError) as cm:
                check_build_lock(self.ctx)
            err = cm.exception
            self.assertEqual(err.exit_code, 1)
            self.assertIn("A build is already in progress", str(err))
            self.assertIsNotNone(err.failures)
            assert err.failures is not None
            self.assertEqual(len(err.failures), 1)
            self.assertEqual(err.failures[0].target, "out/.lock")
            self.assertEqual(err.failures[0].outputs, str(lock_file))
        finally:
            fcntl.flock(f.fileno(), fcntl.LOCK_UN)
            f.close()
            if lock_file.exists():
                lock_file.unlink()

    @patch("subprocess.Popen")
    def test_build_targets_fails_fast_when_locked(self, mock_popen: MagicMock) -> None:
        import fcntl
        from api.build import build_targets, BuildError
        lock_file = Path(self._test_root) / "out/.lock"
        lock_file.touch()
        f = open(lock_file, "w")
        fcntl.flock(f.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
        try:
            with self.assertRaises(BuildError):
                build_targets(self.ctx, ["SystemUI"])
            mock_popen.assert_not_called()
        finally:
            fcntl.flock(f.fileno(), fcntl.LOCK_UN)
            f.close()
            if lock_file.exists():
                lock_file.unlink()

if __name__ == "__main__":
    unittest.main()
