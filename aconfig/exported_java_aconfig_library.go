// Copyright 2023 Google Inc. All rights reserved.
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

package aconfig

import (
	"android/soong/android"
)

func ExportedJavaDeclarationsLibraryFactory() android.Singleton {
	return &exportedJavaDeclarationsLibrarySingleton{}
}

type exportedJavaDeclarationsLibrarySingleton struct {
	intermediatePath android.OutputPath
}

func (this *exportedJavaDeclarationsLibrarySingleton) GenerateBuildActions(ctx android.SingletonContext) {
	// Find all of the aconfig_declarations modules and generate a srcjar for each
	var srcJars android.Paths
	ctx.VisitAllModuleProxies(func(module android.ModuleProxy) {
		decl, ok := android.OtherModuleProvider(ctx, module, android.AconfigDeclarationsProviderKey)
		if !ok {
			return
		}

		// Generate a unique output path for this module's srcjar
		srcJar := decl.IntermediateCacheOutputPath.ReplaceExtension(ctx, "srcjar")

		ctx.Build(pctx, android.BuildParams{
			Rule:        exportedJavaSourceRule,
			Input:       decl.IntermediateCacheOutputPath,
			Output:      srcJar,
			Description: "exported_java_source_" + module.Name(),
			Args: map[string]string{
				"package": decl.Package,
			},
		})
		srcJars = append(srcJars, srcJar)
	})

	// Generate build action to merge all srcjars
	this.intermediatePath = android.PathForIntermediates(ctx, "exported_java_aconfig_library.jar")
	ctx.Build(pctx, android.BuildParams{
		Rule:        android.MergeZipsRule,
		Inputs:      srcJars,
		Output:      this.intermediatePath,
		Description: "merge_exported_java_aconfig_library",
	})
	ctx.Phony("exported_java_aconfig_library", this.intermediatePath)
	ctx.DistForGoalWithFilename("sdk", this.intermediatePath, "android-flags.jar")
}
