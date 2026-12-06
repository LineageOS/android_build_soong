// Copyright 2026 Google Inc. All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package cipd

import (
	"android/soong/android"
	"encoding/json"
	"log"
	"testing"
)

func TestCipdManifest(t *testing.T) {
	t.Parallel()
	ctx := android.GroupFixturePreparers(
		android.PrepareForTestWithAndroidBuildComponents,
		android.FixtureRegisterWithContext(RegisterCipdPackageComponents),
		android.FixtureRegisterWithContext(RegisterCipdManifestComponents),
		android.FixtureAddTextFile("dir/Android.bp", `
			cipd_package {
				name: "package1",
				package: "test/package",
				version: "version:1.2.3",
				resolved_versions_file: "cipd.versions",
			}
			cipd_package {
				name: "package2",
				package: "test/package2",
				version: "version:1.2.3",
				enabled: false,
			}
			cipd_package {
				name: "package3",
				package_prefix: "test/package3",
				package_suffix: "variant",
				version: "version:1.2.3",
				resolved_versions_file: "cipd.versions2",
			}
	`)).RunTest(t)

	packages, prefixes := getCipdManifestOutputs(t, ctx)
	android.AssertSameArray(t, "cipd package manifest differs",
		[]CipdManifestPackage{
			CipdManifestPackage{
				Package:              "test/package",
				Version:              "version:1.2.3",
				ResolvedVersionsFile: "dir/cipd.versions",
			},
			CipdManifestPackage{
				Package:              "test/package3/variant",
				Version:              "version:1.2.3",
				ResolvedVersionsFile: "dir/cipd.versions2",
			},
		}, packages)
	android.AssertSameArray(t, "cipd prefix manifest differs",
		[]CipdManifestPackagePrefix{
			CipdManifestPackagePrefix{
				BpPath:        "dir/Android.bp",
				PackagePrefix: "test/package",
			},
			CipdManifestPackagePrefix{
				BpPath:        "dir/Android.bp",
				PackagePrefix: "test/package3",
			},
		}, prefixes)
}

func getCipdManifestOutputs(t *testing.T, ctx *android.TestResult) ([]CipdManifestPackage, []CipdManifestPackagePrefix) {
	var packages []CipdManifestPackage
	var prefixes []CipdManifestPackagePrefix
	config := ctx.SingletonForTests(t, "cipd_manifest")
	allOutputs := config.AllOutputs()

	manifestPath := allOutputs[0]
	out := config.MaybeOutput(manifestPath)
	outJson := []byte(android.ContentFromFileRuleForTests(t, ctx.TestContext, out))
	if err := json.Unmarshal(outJson, &packages); err != nil {
		log.Fatalln("Failed to parse cipd package manfest:", err)
	}

	manifestPath = allOutputs[1]
	out = config.MaybeOutput(manifestPath)
	outJson = []byte(android.ContentFromFileRuleForTests(t, ctx.TestContext, out))
	if err := json.Unmarshal(outJson, &prefixes); err != nil {
		log.Fatalln("Failed to parse cipd prefix manfest:", err)
	}
	return packages, prefixes
}
