// Copyright 2026 The Android Open Source Project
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

package cipd

import (
	"android/soong/android"
	"cmp"
	"encoding/json"
	"slices"
)

func init() {
	RegisterCipdManifestComponents(android.InitRegistrationContext)
}

func RegisterCipdManifestComponents(ctx android.RegistrationContext) {
	ctx.RegisterSingletonType("cipd_manifest", cipdManifestFactory)
}

type cipdManifestSingleton struct{}

func cipdManifestFactory() android.Singleton {
	return &cipdManifestSingleton{}
}

type CipdManifestPackage struct {
	Package              string `json:"package"`
	Version              string `json:"version"`
	ResolvedVersionsFile string `json:"resolved_versions_file"`
}

type CipdManifestPackagePrefix struct {
	BpPath        string `json:"bp_path"`
	PackagePrefix string `json:"package_prefix"`
}

func (c *cipdManifestSingleton) GenerateBuildActions(ctx android.SingletonContext) {
	var packages []CipdManifestPackage
	var prefixes []CipdManifestPackagePrefix

	ctx.VisitAllModuleProxies(func(proxy android.ModuleProxy) {
		if cipdInfo, ok := android.OtherModuleProvider(ctx, proxy, CipdPackageInfoProvider); ok {
			packages = append(packages, CipdManifestPackage{
				Package:              cipdInfo.FullPackageName,
				Version:              cipdInfo.Version,
				ResolvedVersionsFile: cipdInfo.ResolvedVersionsFile.String(),
			})
			prefix := cipdInfo.PackagePrefix
			if len(prefix) == 0 {
				prefix = cipdInfo.FullPackageName
			}
			prefixes = append(prefixes, CipdManifestPackagePrefix{
				BpPath:        ctx.BlueprintFile(proxy),
				PackagePrefix: prefix,
			})
		}
	})

	// Sort and de-dup the items.
	slices.SortFunc(packages, func(a, b CipdManifestPackage) int {
		return cmp.Or(
			cmp.Compare(a.Package, b.Package),
			cmp.Compare(a.Version, b.Version),
			cmp.Compare(a.ResolvedVersionsFile, b.ResolvedVersionsFile))
	})
	packages = slices.Compact(packages)

	slices.SortFunc(prefixes, func(a, b CipdManifestPackagePrefix) int {
		return cmp.Or(
			cmp.Compare(a.BpPath, b.BpPath),
			cmp.Compare(a.PackagePrefix, b.PackagePrefix))
	})
	prefixes = slices.Compact(prefixes)

	jsonData, err := json.MarshalIndent(packages, "", "  ")
	if err != nil {
		ctx.Errorf("Failed to marshal CIPD packages: %v", err)
		return
	}

	packageManifest := android.PathForOutput(ctx, "cipd_manifest", "cipd_packages.json")
	android.WriteFileRule(ctx, packageManifest, string(jsonData))
	ctx.Phony("cipd_manifest", packageManifest)

	jsonData, err = json.MarshalIndent(prefixes, "", "  ")
	if err != nil {
		ctx.Errorf("Failed to marshal CIPD prefixes: %w", err)
		return
	}

	prefixManifest := android.PathForOutput(ctx, "cipd_manifest", "cipd_package_prefixes.json")
	android.WriteFileRule(ctx, prefixManifest, string(jsonData))
	ctx.Phony("cipd_manifest", prefixManifest)

	ctx.DistForGoal("cipd_manifest", packageManifest, prefixManifest)
	ctx.DistForGoal("droidcore", packageManifest, prefixManifest)
}
