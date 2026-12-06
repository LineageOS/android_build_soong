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

import subprocess
import re
import dataclasses
import tempfile
import fcntl
from typing import Any, Callable, Optional
from pathlib import Path
from .env import BuildContext
from .constants import SOONG_UI_BASH
from interface.errors import ToolError
from build_error_proto import build_error_pb2

ProgressCallbackType = Callable[[float, Optional[float], Optional[float]], None]

class BuildError(ToolError):
    """Custom exception for build failures."""
    def __init__(self, message: str, exit_code: int, logs: str, failures: Optional[list["BuildFailure"]] = None) -> None:
        super().__init__(message)
        self.exit_code = exit_code
        self.logs = logs
        self.failures = failures

@dataclasses.dataclass(frozen=True)
class BuildFailure:
    """Represents a specific failure in the build."""
    message: str
    target: Optional[str] = None
    outputs: Optional[str] = None
    path_to_command: Optional[str] = None

@dataclasses.dataclass(frozen=True)
class BuildResult:
    """Represents the outcome of a build."""
    success: bool
    exit_code: int
    failure_details: Optional[list[BuildFailure]] = None

def strip_ansi_codes(text: str) -> str:
    """Removes ANSI escape sequences from a string."""
    ansi_escape = re.compile(r'\x1B(?:[@-Z\\-_]|\[[0-?]*[ -/]*[@-~])')
    return ansi_escape.sub('', text)

def parse_build_error_proto(binary_content: bytes, temp_dir: Optional[Path] = None) -> list[BuildFailure]:
    """
    Parses the binary out/build_error protobuf file into structured BuildFailures.
    Returns a list of BuildFailure objects.
    """
    try:
        build_error = build_error_pb2.BuildError()
        build_error.ParseFromString(binary_content)
    except Exception as e:
        return [BuildFailure(message=f"Failed to parse out/build_error protobuf: {e}")]

    structured_failures = []
    command_counter = 0

    # 1. Parse individual action compilation failures
    for err in build_error.action_errors:
        clean_output = strip_ansi_codes(err.output.strip() if err.output else "")

        command_val = err.command.strip() if err.command else None
        path_to_command = None

        if temp_dir and command_val:
            filename = "command.txt" if command_counter == 0 else f"command.{command_counter}.txt"
            command_counter += 1
            command_file = temp_dir / filename
            command_file.write_text(command_val, encoding='utf-8')
            path_to_command = str(command_file)

        failure = BuildFailure(
            target=err.description.strip() if err.description else "",
            outputs=", ".join(err.artifacts) if err.artifacts else "",
            message=clean_output or (err.error.strip() if err.error else "Build action failed."),
            path_to_command=path_to_command
        )
        structured_failures.append(failure)

    # 2. Parse general build error messages
    for msg in build_error.error_messages:
        msg_clean = msg.strip()
        # Skip redundant non-error Ninja status notices
        if msg_clean.startswith("ninja: no work") or msg_clean == "ninja:":
            continue
        structured_failures.append(BuildFailure(message=msg_clean))

    return structured_failures

def get_lock_file_path(ctx: BuildContext) -> Path:
    """Returns the absolute path to the out/.lock file for the given BuildContext."""
    env = ctx.env
    android_build_top = env.get('ANDROID_BUILD_TOP', "")
    out_dir = env.get("OUT_DIR", "out")
    lock_file = Path(out_dir)
    if not lock_file.is_absolute():
        if not android_build_top:
            raise ToolError("ANDROID_BUILD_TOP not found in environment.")
        lock_file = Path(android_build_top) / out_dir
    return lock_file / ".lock"

def check_build_lock(ctx: BuildContext) -> None:
    """
    Checks if a build lock file (out/.lock) exists and is currently locked by another Soong process.
    If an exclusive lock cannot be acquired (fcntl raises BlockingIOError / PermissionError),
    it means a build is currently in progress, so we raise BuildError with structured BuildFailure details.
    """
    lock_file = get_lock_file_path(ctx)
    if not lock_file.exists():
        return
    try:
        f = open(lock_file, "r")
    except (PermissionError, OSError):
        return
    try:
        try:
            fcntl.flock(f.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
            fcntl.flock(f.fileno(), fcntl.LOCK_UN)
        except OSError:
            msg = (
                f"A build is already in progress (lock file '{lock_file}' is locked by another Soong process). "
                "Concurrent build invocations are not allowed in the same workspace. "
                "Please wait for the active build to finish before requesting another build."
            )
            failure = BuildFailure(message=msg, target="out/.lock", outputs=str(lock_file))
            raise BuildError(message=msg, exit_code=1, logs="", failures=[failure])
    finally:
        f.close()

def _clean_stale_error_files(ctx: BuildContext) -> None:
    """Removes stale build_error and error.log files before starting a build."""
    env = ctx.env
    android_build_top = env.get('ANDROID_BUILD_TOP', "")
    out_dir = env.get("OUT_DIR", "out")
    if not android_build_top:
        return
    for name in ("build_error", "error.log"):
        p = Path(android_build_top) / out_dir / name
        p.unlink(missing_ok=True)

def _execute_build_command(ctx: BuildContext, targets: list[str], enforce_no_reanalysis: bool = False, progress_callback: Optional[ProgressCallbackType] = None) -> tuple[int, str]:
    """Helper to run a single Soong build command."""
    check_build_lock(ctx)
    _clean_stale_error_files(ctx)
    env = ctx.env
    android_build_top = env.get('ANDROID_BUILD_TOP')
    if not android_build_top:
        raise BuildError("ANDROID_BUILD_TOP not found in environment.", 1, "")

    soong_ui_path = Path(android_build_top) / SOONG_UI_BASH
    command = [str(soong_ui_path), "--make-mode"]
    if enforce_no_reanalysis:
        command.append("--enforce-no-env-changes")
    command.extend(targets)

    process = subprocess.Popen(
        command,
        env=env,
        cwd=android_build_top,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.PIPE,
        encoding='utf-8',
        text=True,
        errors='replace'
    )

    _, stderr = process.communicate()
    stderr_str = stderr if isinstance(stderr, str) else ""
    return process.returncode, stderr_str

def _extract_fallback_errors(ctx: BuildContext, stderr: Optional[str] = None) -> list[BuildFailure]:
    """Extracts fallback error details from stderr when build_error proto has no action errors."""
    if stderr and stderr.strip():
        clean_stderr = strip_ansi_codes(stderr.strip())
        return [BuildFailure(message=clean_stderr)]

    return [BuildFailure(message="Build failed with no action errors or general messages in protobuf.")]

def _create_failed_result(ctx: BuildContext, exit_code: int, stderr: Optional[str] = None) -> BuildResult:
    """Helper to parse logs and create a failure result."""
    env = ctx.env
    android_build_top = env.get('ANDROID_BUILD_TOP', "")
    out_dir = env.get("OUT_DIR", "out")
    build_error_path = Path(android_build_top) / out_dir / "build_error"

    failure_details: list[BuildFailure] = []

    # Create a unique temp directory for this build's commands
    temp_dir = None
    try:
        temp_dir_str = tempfile.mkdtemp(prefix="build_failures_")
        temp_dir = Path(temp_dir_str)
    except Exception as e:
         # Fallback to not using temp files if mkdtemp fails
         pass

    if build_error_path.exists():
        try:
            with open(build_error_path, "rb") as f:
                failure_details = parse_build_error_proto(f.read(), temp_dir=temp_dir)
        except Exception as e:
            failure_details = [BuildFailure(message=f"Failed to read out/build_error protobuf: {e}")]

    # Fallback to stderr if no meaningful protobuf error was parsed
    if not failure_details:
        failure_details = _extract_fallback_errors(ctx, stderr)

    return BuildResult(success=False, exit_code=exit_code, failure_details=failure_details)

def build_targets(ctx: BuildContext, targets: list[str], clean: bool = False, enforce_no_reanalysis: bool = False, progress_callback: Optional[ProgressCallbackType] = None) -> BuildResult:
    """
    Executes an Android build for the given targets.

    Use this to compile code, generate artifacts, or run phony targets like 'nothing' or 'module-info'.
    Returns a BuildResult object with success status and failure details if applicable.

    Args:
        ctx: Evaluated build configuration.
        targets: List of build targets (e.g., 'SystemUI', 'nothing'). These can be module names or Ninja targets.
        clean: If True, runs 'installclean' before building.
        enforce_no_reanalysis: If True, blocks re-running analysis and throws an error if reanalysis is required.
        progress_callback: Optional callback for progress reporting.
    """
    # Step 1: Installclean if requested
    if clean:
        exit_code, stderr = _execute_build_command(ctx, ["installclean"], enforce_no_reanalysis=False, progress_callback=None)
        if exit_code != 0:
            return _create_failed_result(ctx, exit_code, stderr)

    # Step 2: Main Build
    exit_code, stderr = _execute_build_command(ctx, targets, enforce_no_reanalysis=enforce_no_reanalysis, progress_callback=progress_callback)

    if exit_code == 0:
        return BuildResult(success=True, exit_code=0)

    return _create_failed_result(ctx, exit_code, stderr)
