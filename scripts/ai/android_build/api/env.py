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
from typing import Optional
from interface.errors import ToolError

class BuildContext:
    def __init__(self, product: Optional[str] = None, release: Optional[str] = None, variant: Optional[str] = None, env_overrides: Optional[dict[str, str]] = None) -> None:
        """Holds build context information."""
        resolved_product = product or os.environ.get("TARGET_PRODUCT")
        resolved_release = release or os.environ.get("TARGET_RELEASE")
        resolved_variant = variant or os.environ.get("TARGET_BUILD_VARIANT")

        if resolved_product is None or resolved_release is None or resolved_variant is None:
            missing_vars = []
            if resolved_product is None:
                missing_vars.append("TARGET_PRODUCT")
            if resolved_release is None:
                missing_vars.append("TARGET_RELEASE")
            if resolved_variant is None:
                missing_vars.append("TARGET_BUILD_VARIANT")
            raise ToolError(
                f"Target configuration missing. Please pass 'product', 'release', and 'variant' arguments, "
                f"or ensure the environment contains the variables: {', '.join(missing_vars)}. "
                f"To configure your shell, run: source build/envsetup.sh && lunch <target_product>-<target_release>-<target_build_variant>"
            )

        self.product = resolved_product
        self.release = resolved_release
        self.variant = resolved_variant
        self.env_overrides = env_overrides or {}

        # Validate that restricted keys are not in env_overrides
        restricted_keys = {"TARGET_PRODUCT", "TARGET_RELEASE", "TARGET_BUILD_VARIANT"}
        if self.env_overrides:
            found_restricted = restricted_keys.intersection(self.env_overrides.keys())
            if found_restricted:
                raise ToolError(
                    f"The following environment variables are reserved and cannot be passed in env_vars: {', '.join(sorted(found_restricted))}. "
                    "Please use the top-level arguments (product, release, variant) instead."
                )

    @property
    def env(self) -> dict[str, str]:
        """Lazily retrieves the environment."""
        base_env = dict(os.environ)
        base_env["TARGET_PRODUCT"] = self.product
        base_env["TARGET_RELEASE"] = self.release
        base_env["TARGET_BUILD_VARIANT"] = self.variant
        if self.env_overrides:
            return {**base_env, **self.env_overrides}
        return base_env
