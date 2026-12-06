// Copyright 2026 Google Inc. All rights reserved.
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
	"strings"
	"testing"

	"android/soong/android"
	"android/soong/cc"

	"github.com/google/blueprint/proptools"
)

func TestPrebuiltFileSystem(t *testing.T) {
	t.Parallel()
	prebuiltFixture := android.GroupFixturePreparers(
		fixture,
		android.PrepareForTestWithHostTools("fsck.erofs", "debugfs"),
	)
	result := prebuiltFixture.RunTestWithBp(t, `
		android_filesystem_prebuilt {
			name: "myprebuilt",
			src: "system.img",
			type: "erofs",
			partition_name: "system",
		}
	`)

	prebuilt := result.ModuleForTests(t, "myprebuilt", "android_common")
	prebuilt.Output("myprebuilt.img") // Check if output file is created

	// Verify FilesystemInfo provider
	fsInfo, ok := android.OtherModuleProvider(result.TestContext, prebuilt.Module(), FilesystemProvider)
	android.AssertBoolEquals(t, "FilesystemProvider should be set", true, ok)
	android.AssertStringEquals(t, "PartitionName should be system", "system", fsInfo.PartitionName)
	android.AssertBoolEquals(t, "Prebuilt should be true", true, fsInfo.Prebuilt)

	// Verify Output, RootDir, and RebasedDir
	android.AssertStringDoesContain(t, "Output should match", fsInfo.Output.String(), "myprebuilt.img")
	android.AssertStringDoesContain(t, "RootDir should be system", fsInfo.RootDir.String(), "myprebuilt/android_common/system")
	android.AssertStringDoesContain(t, "RebasedDir should be system/system", fsInfo.RebasedDir.String(), "myprebuilt/android_common/system/system")
}

func TestPrebuiltDex2oat(t *testing.T) {
	t.Parallel()
	prebuiltFixture := android.GroupFixturePreparers(
		android.PrepareForIntegrationTestWithAndroid,
		cc.PrepareForTestWithCcBuildComponents,
		PrepareForTestWithAndroidDeviceComponents,
		fixture,
		android.FixtureModifyProductVariables(func(variables android.FixtureProductVariables) {
			variables.UseBuildTimeDexopt = proptools.BoolPtr(true)
			variables.ProductDex2oatPrebuiltModule = proptools.StringPtr("my_prebuilt_dex2oat")
			variables.PartitionVarsForSoongMigrationOnlyDoNotUse.PartitionQualifiedVariables =
				map[string]android.PartitionQualifiedVariablesType{
					"system": {
						BuildingImage:       true,
						BoardFileSystemType: "erofs",
					},
				}
		}),
		android.PrepareForTestWithHostTools(
			"aapt2",
			"aprotoc",
			"build_image",
			"debugfs",
			"dexopt_compile_bucket",
			"derive_classpath",
			"dump.erofs",
			"fsck.erofs",
			"dexopt_generate_bucket_context",
			"dexopt_generate_common_context",
			"mkfs.erofs",
			"profman",
			"sbox",
			"soong_zip",
			"zipsync",
		),
		android.FixtureMergeMockFs(android.MockFS{
			"art_apex_manifest.pb": nil,
		}),
	)
	result := prebuiltFixture.RunTestWithBp(t, `
		cc_prebuilt_binary {
			name: "my_prebuilt_dex2oat",
			srcs: ["dex2oat"],
			host_supported: true,
			device_supported: false,
		}

		android_system_image {
			name: "mysystem",
			partition_name: "system",
		}

		system_other_dex2oat {
			name: "system_other_dex2oat",
			system_image: "mysystem",
			apex_manifest_proto: "art_apex_manifest.pb",
		}
	`)

	systemOther := result.ModuleForTests(t, "system_other_dex2oat", "android_common")

	// Check if it depends on my_prebuilt_dex2oat instead of the default dex2oat
	hasDep := false
	result.TestContext.VisitDirectDeps(systemOther.Module(), func(dep android.Module) {
		if strings.Contains(dep.Name(), "my_prebuilt_dex2oat") {
			hasDep = true
		}
	})
	android.AssertBoolEquals(t, "Should depend on my_prebuilt_dex2oat", true, hasDep)

	// Check the command line
	// The full command is in the sbox manifest
	manifest := android.ContentFromFileRuleForTests(t, result.TestContext, systemOther.Output("common.sbox.textproto"))
	android.AssertStringDoesContain(t, "Command should use my_prebuilt_dex2oat", manifest, "--dex2oat-path")
	android.AssertStringDoesContain(t, "Command should use my_prebuilt_dex2oat", manifest, "my_prebuilt_dex2oat")
}

func TestSystemOtherDex2oatSymbols(t *testing.T) {
	t.Parallel()
	prebuiltFixture := android.GroupFixturePreparers(
		android.PrepareForIntegrationTestWithAndroid,
		cc.PrepareForTestWithCcBuildComponents,
		PrepareForTestWithAndroidDeviceComponents,
		fixture,
		android.FixtureModifyProductVariables(func(variables android.FixtureProductVariables) {
			variables.UseBuildTimeDexopt = proptools.BoolPtr(true)
			variables.ProductDex2oatPrebuiltModule = proptools.StringPtr("my_prebuilt_dex2oat")
			variables.PartitionVarsForSoongMigrationOnlyDoNotUse.PartitionQualifiedVariables =
				map[string]android.PartitionQualifiedVariablesType{
					"system": {
						BuildingImage:       true,
						BoardFileSystemType: "erofs",
					},
				}
		}),
		android.PrepareForTestWithHostTools(
			"aapt2",
			"aprotoc",
			"build_image",
			"debugfs",
			"dexopt_compile_bucket",
			"derive_classpath",
			"dump.erofs",
			"fsck.erofs",
			"dexopt_generate_bucket_context",
			"dexopt_generate_common_context",
			"mkfs.erofs",
			"profman",
			"sbox",
			"soong_zip",
			"zipsync",
			"merge_zips",
		),
		android.FixtureMergeMockFs(android.MockFS{
			"art_apex_manifest.pb": nil,
		}),
	)
	result := prebuiltFixture.RunTestWithBp(t, `
		cc_prebuilt_binary {
			name: "my_prebuilt_dex2oat",
			srcs: ["dex2oat"],
			host_supported: true,
			device_supported: false,
		}

		android_system_image {
			name: "mysystem",
			partition_name: "system",
		}

		system_other_dex2oat {
			name: "system_other_dex2oat",
			system_image: "mysystem",
			apex_manifest_proto: "art_apex_manifest.pb",
		}

		android_device {
			name: "mydevice",
			main_device: true,
			system_partition_name: "mysystem",
			dexopt_symbols_zip: ":system_other_dex2oat{.dexopt_symbols_zip}",
		}
	`)

	device := result.ModuleForTests(t, "mydevice", "android_arm64_armv8-a")

	// Verify that the merge_dexopt_symbols rule is generated by checking symbols.zip outputs
	symbolsOutput := device.Output("symbols.zip")

	// Verify that the merge rule takes the intermediate symbols.zip and dexopt_symbols.zip as implicit inputs
	implicits := symbolsOutput.Implicits.Strings()
	android.AssertStringListContains(t, "symbols.zip merge rule should take intermediate_symbols.zip as input", implicits, "out/soong/.intermediates/mydevice/android_arm64_armv8-a/intermediate_symbols.zip")
	android.AssertStringListContains(t, "symbols.zip merge rule should take dexopt_symbols.zip as input", implicits, "out/soong/.intermediates/system_other_dex2oat/android_common/dexopt_symbols.zip")
}
