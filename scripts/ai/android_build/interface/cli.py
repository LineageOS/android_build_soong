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

import argparse
import dataclasses
import os
import sys
import json
from typing import Any, Optional
import traceback
from pathlib import Path
import io
import contextlib
import time
import shutil
from google.protobuf.message import DecodeError
from build_progress_proto import build_progress_pb2

# Add the SDK root to sys.path for absolute imports
# This file is in interface/cli.py, so root is two levels up
sdk_root = Path(__file__).resolve().parent.parent
if str(sdk_root) not in sys.path:
    sys.path.insert(0, str(sdk_root))

from interface.errors import ToolError
from api.constants import find_repo_root
from api.env import BuildContext
from api.build import ProgressCallbackType, BuildError
# Import defs to ensure tools are registered
import interface.defs
from interface.registry import TOOLS

def main() -> None:
    android_build_top = find_repo_root()

    parser = argparse.ArgumentParser(description="Android Build AI Agent Interface")
    parser.add_argument("--debug", action="store_true", help="Enable debug output (tracebacks)")
    subparsers = parser.add_subparsers(dest="command", help="Available commands")

    # Dynamically generate subcommands from the registry
    for tool_name in TOOLS:
        subparser = subparsers.add_parser(tool_name, help=f"Run {tool_name}")
        subparser.add_argument("args_json", type=str, help="JSON arguments for the tool")

    # Add static peek-progress subcommand for human observability
    progress_parser = subparsers.add_parser("peek-progress", help="Peek at the active build progress")
    progress_parser.add_argument("--watch", action="store_true", help="Stream a live, animating progress bar on the console")

    args = parser.parse_args()

    if not args.command:
        parser.print_help()
        sys.exit(1)

    if args.command == "peek-progress":
        # peek-progress runs outside the dynamic tool registry
        out_dir = os.environ.get("OUT_DIR", "out")
        progress_file_path = android_build_top / out_dir / "build_progress.pb"

        def format_time(seconds: int) -> str:
            if seconds < 60:
                return f"{seconds}s"
            minutes, secs = divmod(seconds, 60)
            if minutes < 60:
                return f"{minutes}m {secs}s"
            hours, mins = divmod(minutes, 60)
            return f"{hours}h {mins}m {secs}s"

        # ANSI Terminal Styling Codes
        COLOR_GREEN = "\033[32m"
        COLOR_GREY = "\033[90m"
        COLOR_CYAN = "\033[36m"
        STYLE_RESET = "\033[0m"
        CURSOR_UP_ONE = "\033[A"
        CLEAR_LINE = "\033[K"

        # Tracking state for multi-line console overwrites
        is_first_render = True

        def render_progress_bar(finished: int, total: int, est_time_ms: float, running_targets: list[str], start_time: float, width: int = 30) -> None:
            nonlocal is_first_render
            if not total:
                return

            percent = (finished / total)
            filled_length = int(round(width * percent))

            # ANSI styled progress bar (Green for filled, Dark Grey for empty)
            bar_filled = f"{COLOR_GREEN}" + '█' * filled_length + f"{STYLE_RESET}"
            bar_empty = f"{COLOR_GREY}" + '░' * (width - filled_length) + f"{STYLE_RESET}"
            bar = bar_filled + bar_empty

            etr_str = "--"
            if est_time_ms > 0:
                etr_seconds = int(max(0.0, (est_time_ms / 1000.0) - time.time()))
                etr_str = format_time(etr_seconds)
            elif finished > 0:
                elapsed = time.time() - start_time
                throughput = finished / elapsed
                etr_seconds = int((total - finished) / throughput)
                etr_str = format_time(etr_seconds)

            term_columns = shutil.get_terminal_size().columns

            line1 = f"[{bar}] {int(percent * 100)}% ({finished}/{total} actions) | ETR: {etr_str}"

            # Prevent Line-Wrap corruption by truncating outputs to terminal columns
            if len(line1) > term_columns:
                line1 = line1[:term_columns]

            action_lines = []
            for i in range(3):
                val = ""
                if i < len(running_targets):
                    desc = running_targets[i].strip()
                    if desc:
                        val = f"{COLOR_CYAN}{desc}{STYLE_RESET}"
                # Prevent Line-Wrap corruption by truncating to console column size
                if len(val) > term_columns:
                    val = val[:term_columns]
                action_lines.append(val)

            if not is_first_render:
                # Always move up exactly 4 lines to clear and rewrite the full TUI block
                sys.stdout.write(f"\r{CURSOR_UP_ONE}{CLEAR_LINE}"
                                 f"{CURSOR_UP_ONE}{CLEAR_LINE}"
                                 f"{CURSOR_UP_ONE}{CLEAR_LINE}"
                                 f"{CURSOR_UP_ONE}{CLEAR_LINE}")

            # Write all 4 lines cleanly
            sys.stdout.write(f"\r{line1}\n"
                             f"{CLEAR_LINE}{action_lines[0]}\n"
                             f"{CLEAR_LINE}{action_lines[1]}\n"
                             f"{CLEAR_LINE}{action_lines[2]}\n")
            sys.stdout.flush()
            is_first_render = False

        if not progress_file_path.exists():
            print(json.dumps({"status": "error", "message": "No active build progress file found."}))
            sys.exit(1)

        cli_start_time = time.time()
        try:
            while True:
                progress = build_progress_pb2.BuildProgress() # type: ignore[attr-defined]
                progress.ParseFromString(progress_file_path.read_bytes())

                finished = int(progress.finished_actions or 0) # type: ignore[attr-defined]
                total = int(progress.total_actions or 0) # type: ignore[attr-defined]
                est_ms = float(progress.estimated_completion_time_unix_ms or 0) # type: ignore[attr-defined]
                running_targets = list(progress.running_action_descriptions or []) # type: ignore[attr-defined]

                if args.watch:
                    render_progress_bar(finished, total, est_ms, running_targets, cli_start_time)
                    if total > 0 and finished >= total:
                        sys.stdout.write("\nBuild complete.\n")
                        break
                else:
                    print(json.dumps({
                        "status": "success",
                        "finished_actions": finished,
                        "total_actions": total,
                        "estimated_completion_time_ms": est_ms,
                        "running_action_descriptions": running_targets,
                    }))
                    break
                time.sleep(0.5)
        except KeyboardInterrupt:
            sys.exit(130)
        sys.exit(0)

    tool_def = TOOLS[args.command]

    debug_mode = args.debug

    error_response: dict[str, Any] = {}
    ctx: Optional[BuildContext] = None

    try:
        data = json.loads(args.args_json)
        tool_args_obj = tool_def.args_model.from_dict(data)

        product = getattr(tool_args_obj, 'product', None)
        release = getattr(tool_args_obj, 'release', None)
        variant = getattr(tool_args_obj, 'variant', None)
        args_env_vars = getattr(tool_args_obj, 'env_vars', None)
        ctx = BuildContext(product, release, variant, args_env_vars)

        output_text = ""
        error_text = ""
        f_out = io.StringIO()
        f_err = io.StringIO()

        def progress_callback(current: float, total: Optional[float] = None, etr: Optional[float] = None) -> None:
            msg: dict[str, Any] = {"mcp_type": "progress", "current": current}
            if total is not None:
                msg["total"] = total
            if etr is not None:
                msg["estimated_remaining_seconds"] = etr
            assert sys.__stderr__ is not None
            sys.__stderr__.write(json.dumps(msg) + "\n")
            sys.__stderr__.flush()


        try:
            with contextlib.redirect_stdout(f_out), contextlib.redirect_stderr(f_err):
                try:
                    result = tool_def.implementation(ctx, tool_args_obj, progress_callback=progress_callback)
                except TypeError as e:
                    if "unexpected keyword argument 'progress_callback'" in str(e):
                        result = tool_def.implementation(ctx, tool_args_obj)
                    else:
                        raise e

        finally:
            output_text = f_out.getvalue()
            error_text = f_err.getvalue()

        # Build output envelope
        response = {
            "status": "success",
            "configuration": {
                "product": ctx.product,
                "release": ctx.release,
                "variant": ctx.variant
            },
            "result": result
        }
        if output_text:
            response["stdout"] = output_text
        if error_text:
            response["stderr"] = error_text

        print(json.dumps(response, indent=2))

    except BuildError as e:
        error_response = {
            "status": "error",
            "message": str(e),
            "failures": [dataclasses.asdict(f) for f in e.failures] if e.failures else []
        }
        if ctx is not None:
            error_response["configuration"] = {
                "product": ctx.product,
                "release": ctx.release,
                "variant": ctx.variant
            }
        if debug_mode:
            error_response["traceback"] = traceback.format_exc()
        print(json.dumps(error_response, indent=2))
        sys.exit(1)
    except Exception as e:
        error_response = {
            "status": "error",
            "message": str(e)
        }
        if ctx is not None:
            error_response["configuration"] = {
                "product": ctx.product,
                "release": ctx.release,
                "variant": ctx.variant
            }
        if debug_mode:
            error_response["traceback"] = traceback.format_exc()
        print(json.dumps(error_response, indent=2))
        sys.exit(1)

if __name__ == "__main__":
    main()
