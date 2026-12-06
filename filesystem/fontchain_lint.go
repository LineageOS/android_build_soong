// Copyright (C) 2025 The Android Open Source Project
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package filesystem

import (
	"github.com/google/blueprint/proptools"

	"android/soong/android"
)

// fontchainLint is part of checkbuild under build/make/core/tasks/fontchain_lint.mk
func (a *androidDevice) fontchainLint(ctx android.ModuleContext) {
	checkEmoji := "true"
	if proptools.Bool(a.deviceProps.Minimal_font_footprint) {
		checkEmoji = "false"
	}

	fsInfoMap := a.getFsInfos(ctx)
	info, ok := partitionStagingInfo(ctx, fsInfoMap, "system")
	if !ok {
		return
	}

	outputFile := android.PathForModuleOut(ctx, "fontchain_lint.timestamp")

	rule := android.NewRuleBuilder(pctx, ctx)
	rule.Command().BuiltTool("rm").Flag("-f").Output(outputFile)
	cmd := rule.Command().BuiltTool("fontchain_linter").
		Text(info.RebasedDir.String()).
		Text(checkEmoji).
		Input(android.PathForSource(ctx, "external/unicode"))
	// We must depend on rootDir (the parent staging directory) instead of
	// stagingDir (the rebased subdirectory). In Siso, a directory output
	// owns its entire tree, so we cannot declare both the parent and the
	// subdirectory as separate outputs in filesystem.go. Since other rules
	// (like dexopt merger) require rootDir, filesystem.go only outputs
	// rootDir, and we must match that dependency here. Mounting rootDir
	// will automatically mount stagingDir inside the sandbox.
	cmd.ImplicitDirectory(info.RootDir)
	rule.Command().BuiltTool("touch").Output(outputFile)

	rule.Build("running_fontchain_lint", "running fontchain lint")

	if !ctx.Config().KatiEnabled() && proptools.Bool(a.deviceProps.Main_device) {
		// Only create the phony and dist target for Soong-only builds.
		ctx.Phony("fontchain_lint", outputFile)
		ctx.CheckbuildFile(outputFile)
	}
}
