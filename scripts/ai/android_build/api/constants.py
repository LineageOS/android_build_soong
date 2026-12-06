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

import os
from pathlib import Path

ACONFIG_BIN_PATH = "bin/aconfig"

ALL_ACONFIG_DECLARATIONS_TARGET = "all_aconfig_declarations"

ALL_ACONFIG_DECLARATIONS_PB_PATH = "soong/.intermediates/all_aconfig_declarations.pb"

ENVSETUP_PATH = "build/envsetup.sh"

NINJA_BIN_PATH = "prebuilts/build-tools/linux-x86/bin/ninja"

SOONG_UI_BASH = "build/soong/soong_ui.bash"

def find_repo_root() -> Path:
    """Dynamically locates the AOSP repository root."""
    if "ANDROID_BUILD_TOP" in os.environ:
        return Path(os.environ["ANDROID_BUILD_TOP"]).resolve()

    current = Path.cwd().resolve()
    for parent in [current, *current.parents]:
        if (parent / SOONG_UI_BASH).exists():
            return parent

    script_path = Path(__file__).resolve()
    for parent in [script_path, *script_path.parents]:
        if (parent / SOONG_UI_BASH).exists():
            return parent

    # Fallback for hermetic CI test sandboxes (e.g. Tradefed)
    return Path.cwd().resolve()
