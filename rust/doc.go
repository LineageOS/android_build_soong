// Copyright 2021 The Android Open Source Project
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

package rust

import (
	"path/filepath"
	"strings"

	"android/soong/android"
	"android/soong/rust/config"
)

func init() {
	android.RegisterParallelSingletonType("rustdoc", RustdocSingleton).AddToolDeps("soong_zip")
}

func RustdocSingleton() android.Singleton {
	return &rustdocSingleton{}
}

type rustdocSingleton struct{}

func (n *rustdocSingleton) GenerateBuildActions(ctx android.SingletonContext) {
	docDir := android.PathForOutput(ctx, "rustdoc")
	docZip := android.PathForOutput(ctx, "rustdoc.zip")

	var rspContent []string
	var implicits android.Paths

	ctx.VisitAllModuleProxies(func(module android.ModuleProxy) {
		if !android.OtherModulePointerProviderOrDefault(ctx, module, android.CommonModuleInfoProvider).Enabled {
			return
		}

		if m, ok := android.OtherModuleProvider(ctx, module, RustInfoProvider); ok {
			if m.CollectDoc && m.DocTimestampFile.Valid() && m.DocPartsDir.Valid() {
				rspContent = append(rspContent, "--include-parts-dir="+m.DocPartsDir.Path().String())
				implicits = append(implicits, m.DocTimestampFile.Path())
			}
		}
	})

	rspFile := android.PathForOutput(ctx, "rustdoc.rsp")
	android.WriteFileRule(ctx, rspFile, strings.Join(rspContent, "\n"))

	rule := android.NewRuleBuilder(pctx, ctx).SandboxDisabled()

	// Finalize phase
	rule.Command().
		Text(filepath.Join(config.RustPath(ctx), "bin", "rustdoc")).
		Flag("-Zunstable-options").
		Flag("--merge=finalize").
		Flag("--enable-index-page").
		FlagWithArg("--out-dir=", docDir.String()).
		Flag("@" + rspFile.String()).
		Implicits(implicits).
		Implicit(rspFile)

	// Zip phase
	rule.Command().BuiltTool("soong_zip").
		FlagWithOutput("-o ", docZip).
		FlagWithArg("-C ", docDir.String()).
		FlagWithArg("-D ", docDir.String())

	rule.Build("rustdoc-zip", "Zipping all built Rust documentation...")
	ctx.Phony("rustdoc", docZip)
}
