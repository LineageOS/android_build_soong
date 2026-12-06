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

import io
import json
import os
import sys
import unittest
from pathlib import Path
from unittest.mock import patch, MagicMock

# Add the SDK root to sys.path for absolute imports
sdk_root = Path(__file__).resolve().parent.parent
if str(sdk_root) not in sys.path:
    sys.path.insert(0, str(sdk_root))


class TestInterface(unittest.TestCase):
    def test_missing_target_configuration_cli(self) -> None:
        """Verify cli.main() handles missing target configuration without UnboundLocalError on ctx."""
        from interface.cli import main
        clean_env = {k: v for k, v in os.environ.items() if k not in ("TARGET_PRODUCT", "TARGET_RELEASE", "TARGET_BUILD_VARIANT")}
        mock_stdout = io.StringIO()
        with patch.dict('os.environ', clean_env, clear=True), patch('sys.argv', ["build_sdk", "build", '{"targets": ["nothing"]}']), patch('sys.stdout', mock_stdout), self.assertRaises(SystemExit) as cm:
            main()

        self.assertEqual(cm.exception.code, 1)
        output = mock_stdout.getvalue().strip()
        response = json.loads(output)
        self.assertEqual(response.get("status"), "error")
        self.assertIn("Target configuration missing", response.get("message", ""))
        self.assertNotIn("configuration", response, "Configuration dict should not be included when ctx is None")

    def test_check_env_consistency_non_reanalysis_error(self) -> None:
        """Verify non-reanalysis errors during _check_env_consistency raise ToolError without configuration change prompt."""
        from interface.defs import _check_env_consistency
        from api.build import BuildResult, BuildFailure
        from interface.errors import ToolError

        with patch("api.build.build_targets") as mock_build:
            mock_build.return_value = BuildResult(
                success=False,
                exit_code=1,
                failure_details=[BuildFailure(message="Android.bp:10:1: syntax error")]
            )
            mock_ctx = MagicMock()
            with self.assertRaises(ToolError) as cm:
                _check_env_consistency(mock_ctx, confirm_env_change=False)
            self.assertIn("Environment consistency check failed", str(cm.exception))
            self.assertNotIn("Configuration change detected", str(cm.exception))

    def test_build_reanalysis_error(self) -> None:
        """Verify run_build raises ToolError on reanalysis required."""
        from interface.defs import run_build, BuildArgs
        from api.build import BuildResult, BuildFailure
        from interface.errors import ToolError

        with patch("api.build.build_targets") as mock_build:
            mock_build.return_value = BuildResult(
                success=False,
                exit_code=1,
                failure_details=[BuildFailure(message="Reanalysis will run due to changes in build graph.\nRerun the tool with 'confirm_env_change=True' if this is intended.")]
            )
            args = BuildArgs(targets=["nothing"], confirm_env_change=False)
            mock_ctx = MagicMock()
            with self.assertRaises(ToolError) as cm:
                run_build(mock_ctx, args)
            self.assertIn("Configuration change detected", str(cm.exception))

    def test_cli_no_args(self) -> None:
        """Verify cli.main() prints help and exits with status 1 when no subcommand is given."""
        from interface.cli import main
        with patch('sys.argv', ["build_sdk"]), self.assertRaises(SystemExit) as cm:
            main()
        self.assertEqual(cm.exception.code, 1)


if __name__ == "__main__":
    unittest.main()
