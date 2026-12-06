// Copyright 2021 Google Inc. All rights reserved.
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
	"os"
	"testing"

	"android/soong/android"
	"android/soong/bpf"
	"android/soong/cc"
	"android/soong/etc"
	"android/soong/java"
	"android/soong/phony"

	"github.com/google/blueprint/proptools"
)

func TestMain(m *testing.M) {
	os.Exit(m.Run())
}

var fixture = android.GroupFixturePreparers(
	android.PrepareForIntegrationTestWithAndroid,
	android.PrepareForTestWithAndroidBuildComponents,
	bpf.PrepareForTestWithBpf,
	cc.PrepareForIntegrationTestWithCc,
	etc.PrepareForTestWithPrebuiltEtc,
	java.PrepareForTestWithJavaBuildComponents,
	java.PrepareForTestWithJavaDefaultModules,
	phony.PrepareForTestWithPhony,
	PrepareForTestWithFilesystemBuildComponents,
	PrepareForTestWithAndroidDeviceComponents,
)

func TestFileSystemDeps(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		android_filesystem {
			name: "myfilesystem",
			multilib: {
				common: {
					deps: [
						"bpf.o",
						"phony",
					],
				},
				lib32: {
					deps: [
						"foo",
						"libbar",
					],
				},
				lib64: {
					deps: [
						"libbar",
					],
				},
			},
			compile_multilib: "both",
		}

		bpf {
			name: "bpf.o",
			srcs: ["bpf.c"],
		}

		cc_binary {
			name: "foo",
			compile_multilib: "prefer32",
		}

		cc_library {
			name: "libbar",
			required: ["libbaz"],
			target: {
				platform: {
					required: ["lib_platform_only"],
				},
			},
		}

		cc_library {
			name: "libbaz",
		}

		cc_library {
			name: "lib_platform_only",
		}

		phony {
			name: "phony",
			required: [
				"libquz",
				"myapp",
			],
		}

		cc_library {
			name: "libquz",
		}

		android_app {
			name: "myapp",
			platform_apis: true,
			installable: true,
		}
	`)

	// produces "myfilesystem.img"
	result.ModuleForTests(t, "myfilesystem", "android_common").Output("myfilesystem.img")

	fs := result.ModuleForTests(t, "myfilesystem", "android_common").Module().(*filesystem)
	expected := []string{
		"app/myapp/myapp.apk",
		"bin/foo",
		"lib/libbar.so",
		"lib64/libbar.so",
		"lib64/libbaz.so",
		"lib64/libquz.so",
		"lib64/lib_platform_only.so",
		"etc/bpf/bpf.o",
	}
	for _, e := range expected {
		android.AssertStringListContains(t, "missing entry", fs.entries, e)
	}
}

func TestMicrodroidVendorRootDigest(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		android_filesystem {
			name: "vendor",
			partition_name: "vendor",
			use_avb: true,
			microdroid_vendor_root_digest: "my-microdroid-vendor-image",
		}

		android_filesystem {
			name: "my-microdroid-vendor-image",
			partition_name: "microdroid-vendor",
			use_avb: true,
		}
	`)

	vendor := result.ModuleForTests(t, "vendor", "android_common")
	prop := vendor.Output("prop_pre_processing")
	content := android.ContentFromFileRuleForTests(t, result.TestContext, prop)
	android.AssertStringDoesContain(t, "avb_add_hashtree_footer_args", content, "--prop_from_file com.android.build.microdroid-vendor.root_digest:")
	android.AssertStringDoesContain(t, "avb_add_hashtree_footer_args", content, "my-microdroid-vendor-image")
}

func TestMicrodroidVendorRootDigestMissing(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		android_filesystem {
			name: "vendor",
			partition_name: "vendor",
			use_avb: true,
		}
	`)

	vendor := result.ModuleForTests(t, "vendor", "android_common")
	prop := vendor.Output("prop_pre_processing")
	content := android.ContentFromFileRuleForTests(t, result.TestContext, prop)
	android.AssertStringDoesNotContain(t, "avb_add_hashtree_footer_args", content, "--prop_from_file com.android.build.microdroid-vendor.root_digest:")
}

func TestMicrodroidVendorRootDigestNoAvb(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		android_filesystem {
			name: "vendor",
			partition_name: "vendor",
			use_avb: false,
			microdroid_vendor_root_digest: "my-microdroid-vendor-image",
		}

		android_filesystem {
			name: "my-microdroid-vendor-image",
			partition_name: "microdroid-vendor",
			use_avb: true,
		}
	`)

	vendor := result.ModuleForTests(t, "vendor", "android_common")
	prop := vendor.Output("prop_pre_processing")
	content := android.ContentFromFileRuleForTests(t, result.TestContext, prop)
	android.AssertStringDoesNotContain(t, "avb_add_hashtree_footer_args", content, "--prop_from_file com.android.build.microdroid-vendor.root_digest:")
}

func TestFileSystemFillsLinkerConfigWithStubLibs(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		android_system_image {
			name: "myfilesystem",
			base_dir: "system",
			deps: [
				"libfoo",
				"libbar",
			],
			linker_config: {
				gen_linker_config: true,
				linker_config_srcs: ["linker.config.json"],
			},
		}

		cc_library {
			name: "libfoo",
			stubs: {
				symbol_file: "libfoo.map.txt",
			},
		}

		cc_library {
			name: "libbar",
		}
	`)

	module := result.ModuleForTests(t, "myfilesystem", "android_common")
	output := module.Output("out/soong/.intermediates/myfilesystem/android_common/linker.config.pb")

	linkerConfigCommand := output.RuleParams.Command

	android.AssertStringDoesContain(t, "linker.config.pb should have libfoo",
		linkerConfigCommand, "libfoo.so")
	android.AssertStringDoesNotContain(t, "linker.config.pb should not have libbar",
		linkerConfigCommand, "libbar.so")
}

func registerComponent(ctx android.RegistrationContext) {
	ctx.RegisterModuleType("component", componentFactory)
}

func componentFactory() android.Module {
	m := &component{}
	m.AddProperties(&m.properties)
	android.InitAndroidArchModule(m, android.DeviceSupported, android.MultilibCommon)
	return m
}

type component struct {
	android.ModuleBase
	properties struct {
		Install_copy_in_data []string
	}
}

func (c *component) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	output := android.PathForModuleOut(ctx, c.Name())
	dir := android.PathForModuleInstall(ctx, "components")
	ctx.InstallFile(dir, c.Name(), output)

	dataDir := android.PathForModuleInPartitionInstall(ctx, "data", "components")
	for _, d := range c.properties.Install_copy_in_data {
		ctx.InstallFile(dataDir, d, output)
	}
}

func TestFileSystemGathersItemsOnlyInSystemPartition(t *testing.T) {
	t.Parallel()
	f := android.GroupFixturePreparers(fixture, android.FixtureRegisterWithContext(registerComponent))
	result := f.RunTestWithBp(t, `
		android_system_image {
			name: "myfilesystem",
			multilib: {
				common: {
					deps: ["foo"],
				},
			},
			linker_config: {
				gen_linker_config: true,
				linker_config_srcs: ["linker.config.json"],
			},
		}
		component {
			name: "foo",
			install_copy_in_data: ["bar"],
		}
	`)

	module := result.ModuleForTests(t, "myfilesystem", "android_common").Module().(*systemImage)
	android.AssertDeepEquals(t, "entries should have foo and not bar", []string{"components/foo", "etc/linker.config.pb"}, module.entries)
}

func TestAvbGenVbmetaImage(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		avb_gen_vbmeta_image {
			name: "input_hashdesc",
			src: "input.img",
			partition_name: "input_partition_name",
			salt: "2222",
		}`)
	cmd := result.ModuleForTests(t, "input_hashdesc", "android_arm64_armv8-a").Rule("avbGenVbmetaImage").RuleParams.Command
	android.AssertStringDoesContain(t, "Can't find correct --partition_name argument",
		cmd, "--partition_name input_partition_name")
	android.AssertStringDoesContain(t, "Can't find --do_not_append_vbmeta_image",
		cmd, "--do_not_append_vbmeta_image")
	android.AssertStringDoesContain(t, "Can't find --output_vbmeta_image",
		cmd, "--output_vbmeta_image ")
	android.AssertStringDoesContain(t, "Can't find --salt argument",
		cmd, "--salt 2222")
}

func TestAvbAddHashFooter(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		avb_gen_vbmeta_image {
			name: "input_hashdesc",
			src: "input.img",
			partition_name: "input",
			salt: "2222",
		}

		avb_add_hash_footer {
			name: "myfooter",
			src: "input.img",
			filename: "output.img",
			partition_name: "mypartition",
			private_key: "mykey",
			salt: "1111",
			props: [
				{
					name: "prop1",
					value: "value1",
				},
				{
					name: "prop2",
					file: "value_file",
				},
			],
			include_descriptors_from_images: ["input_hashdesc"],
		}
	`)
	cmd := result.ModuleForTests(t, "myfooter", "android_arm64_armv8-a").Rule("avbAddHashFooter").RuleParams.Command
	android.AssertStringDoesContain(t, "Can't find correct --partition_name argument",
		cmd, "--partition_name mypartition")
	android.AssertStringDoesContain(t, "Can't find correct --key argument",
		cmd, "--key mykey")
	android.AssertStringDoesContain(t, "Can't find --salt argument",
		cmd, "--salt 1111")
	android.AssertStringDoesContain(t, "Can't find --prop argument",
		cmd, "--prop 'prop1:value1'")
	android.AssertStringDoesContain(t, "Can't find --prop_from_file argument",
		cmd, "--prop_from_file 'prop2:value_file'")
	android.AssertStringDoesContain(t, "Can't find --include_descriptors_from_image",
		cmd, "--include_descriptors_from_image ")
}

func TestFileSystemWithCoverageVariants(t *testing.T) {
	t.Parallel()
	context := android.GroupFixturePreparers(
		fixture,
		android.FixtureModifyProductVariables(func(variables android.FixtureProductVariables) {
			variables.GcovCoverage = proptools.BoolPtr(true)
			variables.Native_coverage = proptools.BoolPtr(true)
		}),
	)

	result := context.RunTestWithBp(t, `
		prebuilt_etc {
			name: "prebuilt",
			src: ":myfilesystem",
		}

		android_system_image {
			name: "myfilesystem",
			deps: [
				"libfoo",
			],
			linker_config: {
				gen_linker_config: true,
				linker_config_srcs: ["linker.config.json"],
			},
		}

		cc_library {
			name: "libfoo",
			shared_libs: [
				"libbar",
			],
			stl: "none",
		}

		cc_library {
			name: "libbar",
			stl: "none",
		}
	`)

	filesystem := result.ModuleForTests(t, "myfilesystem", "android_common_cov")
	inputs := filesystem.Output("staging_dir.timestamp").Implicits
	android.AssertStringListContains(t, "filesystem should have libfoo(cov)",
		inputs.Strings(),
		"out/soong/.intermediates/libfoo/android_arm64_armv8-a_shared_cov/libfoo.so")
	android.AssertStringListContains(t, "filesystem should have libbar(cov)",
		inputs.Strings(),
		"out/soong/.intermediates/libbar/android_arm64_armv8-a_shared_cov/libbar.so")

	filesystemOutput := filesystem.OutputFiles(result.TestContext, t, "")[0]
	prebuiltInput := result.ModuleForTests(t, "prebuilt", "android_arm64_armv8-a").Rule("Cp").Input
	if filesystemOutput != prebuiltInput {
		t.Error("prebuilt should use cov variant of filesystem")
	}
}

func TestSystemImageDefaults(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		android_filesystem_defaults {
			name: "defaults",
			multilib: {
				common: {
					deps: [
						"phony",
					],
				},
				lib64: {
					deps: [
						"libbar",
					],
				},
			},
			compile_multilib: "both",
		}

		android_system_image {
			name: "system",
			defaults: ["defaults"],
			multilib: {
				lib32: {
					deps: [
						"foo",
						"libbar",
					],
				},
			},
		}

		cc_binary {
			name: "foo",
			compile_multilib: "prefer32",
		}

		cc_library {
			name: "libbar",
			required: ["libbaz"],
		}

		cc_library {
			name: "libbaz",
		}

		phony {
			name: "phony",
			required: ["libquz"],
		}

		cc_library {
			name: "libquz",
		}
	`)

	fs := result.ModuleForTests(t, "system", "android_common").Module().(*systemImage)
	expected := []string{
		"bin/foo",
		"lib/libbar.so",
		"lib64/libbar.so",
		"lib64/libbaz.so",
		"lib64/libquz.so",
	}
	for _, e := range expected {
		android.AssertStringListContains(t, "missing entry", fs.entries, e)
	}
}

func TestInconsistentPartitionTypesInDefaults(t *testing.T) {
	t.Parallel()
	fixture.ExtendWithErrorHandler(android.FixtureExpectsOneErrorPattern(
		"doesn't match with the partition type")).
		RunTestWithBp(t, `
		android_filesystem_defaults {
			name: "system_ext_def",
			partition_type: "system_ext",
		}

		android_filesystem_defaults {
			name: "system_def",
			partition_type: "system",
			defaults: ["system_ext_def"],
		}

		android_system_image {
			name: "system",
			defaults: ["system_def"],
		}
	`)
}

func TestPreventDuplicatedEntries(t *testing.T) {
	t.Parallel()
	fixture.ExtendWithErrorHandler(android.FixtureExpectsOneErrorPattern(
		"packaging conflict at")).
		RunTestWithBp(t, `
		android_filesystem {
			name: "fs",
			deps: [
				"foo",
				"foo_dup",
			],
		}

		cc_binary {
			name: "foo",
		}

		cc_binary {
			name: "foo_dup",
			stem: "foo",
		}
	`)
}

func TestTrackPhonyAsRequiredDep(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		android_filesystem {
			name: "fs",
			deps: ["foo"],
		}

		cc_binary {
			name: "foo",
			required: ["phony"],
		}

		phony {
			name: "phony",
			required: ["libbar"],
		}

		cc_library {
			name: "libbar",
		}
	`)

	fs := result.ModuleForTests(t, "fs", "android_common").Module().(*filesystem)
	expected := []string{
		"bin/foo",
		"lib64/libbar.so",
	}
	for _, e := range expected {
		android.AssertStringListContains(t, "missing entry", fs.entries, e)
	}
}

func TestFilterOutUnsupportedArches(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		android_filesystem {
			name: "fs_64_only",
			deps: ["foo"],
		}

		android_filesystem {
			name: "fs_64_32",
			compile_multilib: "both",
			deps: ["foo"],
		}

		cc_binary {
			name: "foo",
			required: ["phony"],
		}

		phony {
			name: "phony",
			required: [
				"libbar",
				"app",
			],
		}

		cc_library {
			name: "libbar",
		}

		android_app {
			name: "app",
			srcs: ["a.java"],
			platform_apis: true,
		}
	`)
	testcases := []struct {
		fsName     string
		expected   []string
		unexpected []string
	}{
		{
			fsName:     "fs_64_only",
			expected:   []string{"app/app/app.apk", "bin/foo", "lib64/libbar.so"},
			unexpected: []string{"lib/libbar.so"},
		},
		{
			fsName:     "fs_64_32",
			expected:   []string{"app/app/app.apk", "bin/foo", "lib64/libbar.so", "lib/libbar.so"},
			unexpected: []string{},
		},
	}
	for _, c := range testcases {
		fs := result.ModuleForTests(t, c.fsName, "android_common").Module().(*filesystem)
		for _, e := range c.expected {
			android.AssertStringListContains(t, "missing entry", fs.entries, e)
		}
		for _, e := range c.unexpected {
			android.AssertStringListDoesNotContain(t, "unexpected entry", fs.entries, e)
		}
	}
}

func TestErofsPartition(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		android_filesystem {
			name: "erofs_partition",
			type: "erofs",
			erofs: {
				compressor: "lz4hc,9",
				compress_hints: "compress_hints.txt",
			},
			deps: ["binfoo"],
		}

		cc_binary {
			name: "binfoo",
		}
	`)

	partition := result.ModuleForTests(t, "erofs_partition", "android_common")
	buildImageConfig := android.ContentFromFileRuleForTests(t, result.TestContext, partition.Output("prop_pre_processing"))
	android.AssertStringDoesContain(t, "erofs fs type", buildImageConfig, "fs_type=erofs")
	android.AssertStringDoesContain(t, "erofs fs type compress algorithm", buildImageConfig, "erofs_default_compressor=lz4hc,9")
	android.AssertStringDoesContain(t, "erofs fs type compress hint", buildImageConfig, "erofs_default_compress_hints=compress_hints.txt")
	android.AssertStringDoesContain(t, "erofs fs type sparse", buildImageConfig, "erofs_sparse_flag=-s")
}

func TestF2fsPartition(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		android_filesystem {
			name: "f2fs_partition",
			type: "f2fs",
		}
	`)

	partition := result.ModuleForTests(t, "f2fs_partition", "android_common")
	buildImageConfig := android.ContentFromFileRuleForTests(t, result.TestContext, partition.Output("prop_pre_processing"))
	android.AssertStringDoesContain(t, "f2fs fs type", buildImageConfig, "fs_type=f2fs")
	android.AssertStringDoesContain(t, "f2fs fs type sparse", buildImageConfig, "f2fs_sparse_flag=-S")
}

func TestVfatPartition(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		android_filesystem {
			name: "vfat_partition",
			type: "vfat:32",
		}
	`)

	partition := result.ModuleForTests(t, "vfat_partition", "android_common")
	buildImageConfig := android.ContentFromFileRuleForTests(t, result.TestContext, partition.Output("prop_pre_processing"))
	android.AssertStringDoesContain(t, "vfat fs type", buildImageConfig, "fs_type=vfat:32")
	android.AssertStringDoesContain(t, "vfat mtools", buildImageConfig, "mtools=")
}

func TestFsTypesPropertyError(t *testing.T) {
	t.Parallel()
	fixture.ExtendWithErrorHandler(android.FixtureExpectsOneErrorPattern(
		"erofs: erofs is non-empty, but FS type is f2fs\n. Please delete erofs properties if this partition should use f2fs\n")).
		RunTestWithBp(t, `
		android_filesystem {
			name: "f2fs_partition",
			type: "f2fs",
			erofs: {
				compressor: "lz4hc,9",
				compress_hints: "compress_hints.txt",
			},
		}
	`)
}

// If a system_ext/ module depends on system/ module, the dependency should *not*
// be installed in system_ext/
func TestDoNotPackageCrossPartitionDependencies(t *testing.T) {
	t.Parallel()
	t.Skip() // TODO (spandandas): Re-enable this
	result := fixture.RunTestWithBp(t, `
		android_filesystem {
			name: "myfilesystem",
			deps: ["binfoo"],
			partition_type: "system_ext",
		}

		cc_binary {
			name: "binfoo",
			shared_libs: ["libfoo"],
			system_ext_specific: true,
		}
		cc_library_shared {
			name: "libfoo", // installed in system/
		}
	`)

	partition := result.ModuleForTests(t, "myfilesystem", "android_common")
	fileList := android.ContentFromFileRuleForTests(t, result.TestContext, partition.Output("fileList"))
	android.AssertDeepEquals(t, "filesystem with dependencies on different partition", "bin/binfoo\n", fileList)
}

// If a cc_library is listed in `deps`, and it has a shared and static variant, then the shared variant
// should be installed.
func TestUseSharedVariationOfNativeLib(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		android_filesystem {
			name: "myfilesystem",
			deps: ["libfoo"],
		}
		// cc_library will create a static and shared variant.
		cc_library {
			name: "libfoo",
		}
	`)

	partition := result.ModuleForTests(t, "myfilesystem", "android_common")
	fileList := android.ContentFromFileRuleForTests(t, result.TestContext, partition.Output("fileList"))
	android.AssertDeepEquals(t, "cc_library listed in deps",
		"lib64/bootstrap/libc.so\nlib64/bootstrap/libdl.so\nlib64/bootstrap/libm.so\nlib64/libc++.so\nlib64/libc.so\nlib64/libdl.so\nlib64/libfoo.so\nlib64/libm.so\n",
		fileList)
}

// binfoo1 overrides binbar. transitive deps of binbar should not be installed.
func TestDoNotInstallTransitiveDepOfOverriddenModule(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
android_filesystem {
    name: "myfilesystem",
    deps: ["binfoo1", "libfoo2", "binbar"],
}
cc_binary {
    name: "binfoo1",
    shared_libs: ["libfoo"],
    overrides: ["binbar"],
}
cc_library {
    name: "libfoo",
}
cc_library {
    name: "libfoo2",
    overrides: ["libfoo"],
}
// binbar gets overridden by binfoo1
// therefore, libbar should not be installed
cc_binary {
    name: "binbar",
    shared_libs: ["libbar"]
}
cc_library {
    name: "libbar",
}
	`)

	partition := result.ModuleForTests(t, "myfilesystem", "android_common")
	fileList := android.ContentFromFileRuleForTests(t, result.TestContext, partition.Output("fileList"))
	android.AssertDeepEquals(t, "Shared library dep of overridden binary should not be installed",
		"bin/binfoo1\nlib64/bootstrap/libc.so\nlib64/bootstrap/libdl.so\nlib64/bootstrap/libm.so\nlib64/libc++.so\nlib64/libc.so\nlib64/libdl.so\nlib64/libfoo2.so\nlib64/libm.so\n",
		fileList)
}

// binfoo1 overrides binbar. libbar is a transitive dep of binbar.
// However, libbar is also a transitive dep of binactive (which is not overridden).
// Therefore, libbar SHOULD be installed.
func TestInstallTransitiveDepOfOverriddenModuleIfShared(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
android_filesystem {
    name: "myfilesystem",
    deps: ["binfoo1", "binactive", "binbar"],
}
cc_binary {
    name: "binfoo1",
    shared_libs: ["libfoo"],
    overrides: ["binbar"],
}
cc_library {
    name: "libfoo",
}
// binbar gets overridden by binfoo1
cc_binary {
    name: "binbar",
    shared_libs: ["libbar"]
}
// binactive is not overridden and also depends on libbar
cc_binary {
    name: "binactive",
    shared_libs: ["libbar"]
}
cc_library {
    name: "libbar",
}
	`)

	partition := result.ModuleForTests(t, "myfilesystem", "android_common")
	fileList := android.ContentFromFileRuleForTests(t, result.TestContext, partition.Output("fileList"))

	// libbar.so MUST be installed because it is shared with binactive
	android.AssertStringDoesContain(t, "Shared library dep of overridden binary should be installed if shared",
		fileList, "lib64/libbar.so")
}

func TestOverriddenDepsMissingDependencyError(t *testing.T) {
	t.Parallel()
	fixture.
		ExtendWithErrorHandler(android.FixtureExpectsAtLeastOneErrorMatchingPattern(`"myfilesystem" depends on undefined module "libmissing"`)).
		RunTestWithBp(t, `
			android_filesystem {
				name: "myfilesystem",
				overridden_deps: ["libmissing"],
			}
		`)
}

func TestOverriddenDepsStripsTransitiveDependency(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		android_filesystem {
			name: "myfilesystem",
			deps: ["foo"],
			overridden_deps: ["bar"],
		}
		cc_binary {
			name: "foo",
			shared_libs: ["bar"],
		}
		cc_library {
			name: "bar",
		}
	`)

	partition := result.ModuleForTests(t, "myfilesystem", "android_common")
	fileList := android.ContentFromFileRuleForTests(t, result.TestContext, partition.Output("fileList"))

	// foo MUST be installed
	android.AssertStringDoesContain(t, "Direct dependency 'foo' should be installed",
		fileList, "bin/foo")

	// bar MUST NOT be installed because it is in overridden_deps, even though foo depends on it
	android.AssertStringDoesNotContain(t, "Transitive dependency 'bar' should be stripped because it is in overridden_deps",
		fileList, "lib64/bar.so")
}

func TestOverriddenDepsKeepsSharedTransitiveDependency(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		android_filesystem {
			name: "myfilesystem",
			deps: ["foo", "baz"],
			overridden_deps: ["bar_overridden"],
		}
		cc_binary {
			name: "foo",
			shared_libs: ["bar_overridden"], // foo depends on bar_overridden, pulling it in transitively
		}
		cc_library {
			name: "bar_overridden",
			shared_libs: ["private_dep", "shared_dep"], // depends on private (exclusive) and shared (non-exclusive)
		}
		cc_binary {
			name: "baz",
			shared_libs: ["shared_dep"], // baz also depends on shared_dep, making it shared
		}
		cc_library {
			name: "private_dep", // Only used by bar_overridden
		}
		cc_library {
			name: "shared_dep", // Used by bar_overridden and baz
		}
	`)

	partition := result.ModuleForTests(t, "myfilesystem", "android_common")
	fileList := android.ContentFromFileRuleForTests(t, result.TestContext, partition.Output("fileList"))

	// foo and baz MUST be installed
	android.AssertStringDoesContain(t, "Direct dependency 'foo' should be installed", fileList, "bin/foo")
	android.AssertStringDoesContain(t, "Direct dependency 'baz' should be installed", fileList, "bin/baz")

	// bar_overridden MUST NOT be installed because it is in overridden_deps
	android.AssertStringDoesNotContain(t, "Overridden dependency 'bar_overridden' should be stripped", fileList, "lib64/bar_overridden.so")

	// private_dep MUST NOT be installed because its only parent 'bar_overridden' is overridden (True Transitive Stripping)
	android.AssertStringDoesNotContain(t, "Private transitive dependency 'private_dep' should be stripped",
		fileList, "lib64/private_dep.so")

	// shared_dep MUST be installed because it is shared with baz (active) (True Transitive Preservation)
	android.AssertStringDoesContain(t, "Shared transitive dependency 'shared_dep' should be installed because it is shared with baz",
		fileList, "lib64/shared_dep.so")
}

func TestInPartitionOverrideKeepsSharedTransitiveDependency(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		android_filesystem {
			name: "myfilesystem",
			deps: ["foo", "baz"],
		}
		cc_binary {
			name: "foo",
			shared_libs: ["bar_overridden"], // foo depends on bar_overridden, pulling it in transitively
		}
		cc_library {
			name: "bar_overridden",
			shared_libs: ["private_dep", "shared_dep"], // depends on private (exclusive) and shared (non-exclusive)
		}
		cc_binary {
			name: "baz",
			shared_libs: ["bar_active"], // baz depends on bar_active, pulling it in transitively
		}
		cc_library {
			name: "bar_active",
			shared_libs: ["shared_dep"], // bar_active also depends on shared_dep, making it shared
			overrides: ["bar_overridden"], // bar_active overrides bar_overridden in-partition!
		}
		cc_library {
			name: "private_dep", // Only used by bar_overridden
		}
		cc_library {
			name: "shared_dep", // Used by bar_overridden and bar_active
		}
	`)

	partition := result.ModuleForTests(t, "myfilesystem", "android_common")
	fileList := android.ContentFromFileRuleForTests(t, result.TestContext, partition.Output("fileList"))

	// foo and baz MUST be installed
	android.AssertStringDoesContain(t, "Direct dependency 'foo' should be installed", fileList, "bin/foo")
	android.AssertStringDoesContain(t, "Direct dependency 'baz' should be installed", fileList, "bin/baz")

	// bar_active MUST be installed
	android.AssertStringDoesContain(t, "Active library 'bar_active' should be installed", fileList, "lib64/bar_active.so")

	// bar_overridden MUST NOT be installed because it is overridden by bar_active
	android.AssertStringDoesNotContain(t, "Overridden dependency 'bar_overridden' should be stripped", fileList, "lib64/bar_overridden.so")

	// private_dep MUST NOT be installed because its only parent 'bar_overridden' is overridden (True Transitive Stripping)
	android.AssertStringDoesNotContain(t, "Private transitive dependency 'private_dep' should be stripped",
		fileList, "lib64/private_dep.so")

	// shared_dep MUST be installed because it is shared with bar_active (active) (True Transitive Preservation)
	android.AssertStringDoesContain(t, "Shared transitive dependency 'shared_dep' should be installed because it is shared with bar_active",
		fileList, "lib64/shared_dep.so")
}

func TestOverriddenDepsInDirectDeps(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		android_filesystem {
			name: "myfilesystem",
			deps: ["foo", "bar"],
			overridden_deps: ["bar"],
		}
		cc_binary {
			name: "foo",
			shared_libs: ["shared_dep"],
		}
		cc_binary {
			name: "bar",
			shared_libs: ["shared_dep", "private_dep"],
		}
		cc_library {
			name: "shared_dep",
		}
		cc_library {
			name: "private_dep",
		}
	`)

	partition := result.ModuleForTests(t, "myfilesystem", "android_common")
	fileList := android.ContentFromFileRuleForTests(t, result.TestContext, partition.Output("fileList"))

	// foo MUST be installed
	android.AssertStringDoesContain(t, "Direct dependency 'foo' should be installed", fileList, "bin/foo")

	// bar MUST NOT be installed because it is in overridden_deps
	android.AssertStringDoesNotContain(t, "Overridden dependency 'bar' should be stripped", fileList, "bin/bar")

	// private_dep MUST NOT be installed because its only parent 'bar' is overridden
	android.AssertStringDoesNotContain(t, "Private transitive dependency 'private_dep' should be stripped",
		fileList, "lib64/private_dep.so")

	// shared_dep MUST be installed because it is shared with foo (active)
	android.AssertStringDoesContain(t, "Shared transitive dependency 'shared_dep' should be installed because it is shared with foo",
		fileList, "lib64/shared_dep.so")
}

func TestInstallLinkerConfigFile(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
android_filesystem {
    name: "myfilesystem",
    deps: ["libfoo_has_no_stubs", "libfoo_has_stubs"],
    linker_config: {
        gen_linker_config: true,
        linker_config_srcs: ["linker.config.json"],
    },
    partition_type: "vendor",
}
cc_library {
    name: "libfoo_has_no_stubs",
    vendor: true,
}
cc_library {
    name: "libfoo_has_stubs",
    stubs: {symbol_file: "libfoo.map.txt"},
    vendor: true,
}
	`)

	linkerConfigCmd := result.ModuleForTests(t, "myfilesystem", "android_common").Output("out/soong/.intermediates/myfilesystem/android_common/linker.config.pb").RuleParams.Command
	android.AssertStringDoesContain(t, "Could not find linker.config.json file in cmd", linkerConfigCmd, "conv_linker_config proto --force -s linker.config.json")
	android.AssertStringDoesContain(t, "Could not find stub in `provideLibs`", linkerConfigCmd, "--key provideLibs --value libfoo_has_stubs.so")
}

// override_android_* modules implicitly override their base module.
// If both of these are listed in `deps`, the base module should not be installed.
// Also, required deps should be updated too.
func TestOverrideModulesInDeps(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		cc_library_shared {
			name: "libfoo",
			stl: "none",
			system_shared_libs: [],
		}
		cc_library_shared {
			name: "libbar",
			stl: "none",
			system_shared_libs: [],
		}
		phony {
			name: "myapp_phony",
			required: ["myapp"],
		}
		phony {
			name: "myoverrideapp_phony",
			required: ["myoverrideapp"],
		}
		android_app {
			name: "myapp",
			platform_apis: true,
			required: ["libfoo"],
		}
		override_android_app {
			name: "myoverrideapp",
			base: "myapp",
			required: ["libbar"],
		}
		android_filesystem {
			name: "myfilesystem",
			deps: ["myapp"],
		}
		android_filesystem {
			name: "myfilesystem_overridden",
			deps: ["myapp", "myoverrideapp"],
		}
		android_filesystem {
			name: "myfilesystem_overridden_indirect",
			deps: ["myapp_phony", "myoverrideapp_phony"],
		}
	`)

	partition := result.ModuleForTests(t, "myfilesystem", "android_common")
	fileList := android.ContentFromFileRuleForTests(t, result.TestContext, partition.Output("fileList"))
	android.AssertStringEquals(t, "filesystem without override app", "app/myapp/myapp.apk\nlib64/libfoo.so\n", fileList)

	for _, overridden := range []string{"myfilesystem_overridden", "myfilesystem_overridden_indirect"} {
		overriddenPartition := result.ModuleForTests(t, overridden, "android_common")
		overriddenFileList := android.ContentFromFileRuleForTests(t, result.TestContext, overriddenPartition.Output("fileList"))
		android.AssertStringEquals(t, "filesystem with "+overridden, "app/myoverrideapp/myoverrideapp.apk\nlib64/libbar.so\n", overriddenFileList)
	}
}

func TestRamdiskPartitionSetsDevNodes(t *testing.T) {
	t.Parallel()
	result := android.GroupFixturePreparers(
		fixture,
		android.FixtureMergeMockFs(android.MockFS{
			"ramdisk_node_list": nil,
		}),
	).RunTestWithBp(t, `
		android_filesystem {
			name: "ramdisk_filesystem",
			partition_name: "ramdisk",
		}
		filegroup {
			name: "ramdisk_node_list",
			srcs: ["ramdisk_node_list"],
		}
	`)

	android.AssertBoolEquals(
		t,
		"Generated ramdisk image expected to depend on \"ramdisk_node_list\" module",
		true,
		java.CheckModuleHasDependency(t, result.TestContext, "ramdisk_filesystem", "android_common", "ramdisk_node_list"),
	)
}

func TestFileSystemWithNativeBridgeDeps(t *testing.T) {
	t.Parallel()
	result := android.GroupFixturePreparers(
		fixture,
		android.PrepareForNativeBridgeEnabled,
	).RunTestWithBp(t, `
		android_filesystem {
			name: "myfilesystem",
			compile_multilib: "both",
			native_bridge_supported: true,
			deps: ["lib_no_native_bridge", "lib_both"],
			multilib: {
				native_bridge: {
					deps: ["lib_both", "lib_only_native_bridge"],
				},
			},
		}

		cc_library {
			name: "lib_no_native_bridge",
			stl: "none",
			system_shared_libs: [],
		}
		// Device arch and NativeBridge arch
		cc_library {
			name: "lib_both",
			native_bridge_supported: true,
			stl: "none",
			system_shared_libs: [],
		}
		cc_library {
			name: "lib_only_native_bridge",
			native_bridge_supported: true,
			enabled: false,
			target: {
				native_bridge: {
					enabled: true,
				},
			},
			stl: "none",
			system_shared_libs: [],
		}
	`)

	// produces "myfilesystem.img"
	result.ModuleForTests(t, "myfilesystem", "android_common").Output("myfilesystem.img")

	fs := result.ModuleForTests(t, "myfilesystem", "android_common").Module().(*filesystem)
	expected := []string{
		// Non NativeBridge
		"lib64/lib_no_native_bridge.so",
		"lib64/lib_both.so",
		// NativeBridge
		"lib/arm/lib_both.so",
		"lib/arm/lib_only_native_bridge.so",
		"lib64/arm64/lib_both.so",
		"lib64/arm64/lib_only_native_bridge.so",
	}
	for _, e := range expected {
		android.AssertStringListContains(t, "missing entry", fs.entries, e)
	}
}

func TestCrossPartitionVintfInstalls(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		android_filesystem {
			name: "myfilesystem",
			deps: [
				"binfoo",
			],
		}

		cc_binary {
			name: "binfoo",
			stl: "none",
			vintf_fragments: [
				"binfoo_manifest.xml",
			],
		}

		android_filesystem {
			name: "myfilesystem_skip_vintf",
			partition_type: "vendor",
			android_filesystem_deps: {
				system: "myfilesystem",
			},
		}

		android_filesystem {
			name: "myfilesystem_include_vintf",
			include_files_of: ["myfilesystem"],
			type: "compressed_cpio",
		}
	`)

	skipVintfFilesystem := result.ModuleForTests(t, "myfilesystem_skip_vintf", "android_common")
	inputs := skipVintfFilesystem.Output("staging_dir.timestamp").Implicits
	for _, input := range inputs {
		android.AssertStringDoesNotContain(t,
			"myfilesystem_skip_vintf should not include vintf manifest of a system binary",
			input.String(),
			"binfoo_manifest.xml",
		)
	}
}

func TestCrossPartitionVintfInstalls_PhonySystemToSystemExt(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		android_filesystem {
			name: "my_system_image",
			is_auto_generated: true,
			deps: [
				"myphony",
			],
		}

		android_filesystem {
			name: "my_system_ext_image",
			partition_type: "system_ext",
			deps: [
				"system_ext_bin",
			],
		}

		phony {
			name: "myphony",
			required: [
				"system_ext_bin",
			],
		}

		cc_binary {
			name: "system_ext_bin",
			stl: "none",
			system_ext_specific: true,
			vintf_fragments: [
				"system_ext_manifest.xml",
			],
		}
	`)

	systemImage := result.ModuleForTests(t, "my_system_image", "android_common")
	inputs := systemImage.Output("staging_dir.timestamp").Implicits
	for _, input := range inputs {
		android.AssertStringDoesNotContain(t,
			"my_system_image should not include vintf manifest of a system_ext binary",
			input.String(),
			"system_ext_manifest.xml",
		)
	}

	systemExtImage := result.ModuleForTests(t, "my_system_ext_image", "android_common")
	inputs = systemExtImage.Output("staging_dir.timestamp").Implicits
	found := false
	for _, input := range inputs {
		if input.Base() == "system_ext_manifest.xml" {
			found = true
			break
		}
	}
	android.AssertBoolEquals(t, "my_system_ext_image must include system_ext_manifest.xml", true, found)
}

func TestRamdiskFragmentInBootImg(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
android_filesystem {
	name: "vendor_ramdisk",
	type: "compressed_cpio",
}
android_filesystem {
	name: "vendor_ramdisk_fragment",
	type: "compressed_cpio",
	ramdisk_fragment_name: "dlkm",
	ramdisk_fragment_type: "DLKM",
}
bootimg {
	name: "vendor_boot",
	boot_image_type: "vendor_boot",
	header_version: "4",
	ramdisk_module: "vendor_ramdisk",
	ramdisk_fragment_modules: ["vendor_ramdisk_fragment"],
}`)

	vendorBootImg := result.ModuleForTests(t, "vendor_boot", "android_arm64_armv8-a")
	mkBootimgCmd := vendorBootImg.Rule("build_bootimg").RuleParams.Command
	android.AssertStringDoesContain(t, "Did not find vendor_ramdisk_fragment when building bootimg", mkBootimgCmd, "--ramdisk_name dlkm --vendor_ramdisk_fragment out/soong/.intermediates/vendor_ramdisk_fragment/android_common/vendor_ramdisk_fragment.img")
	android.AssertStringDoesContain(t, "Did not find --ramdisk_type DLKM when building bootimg", mkBootimgCmd, "--ramdisk_type DLKM")
}

func TestRamdiskFragmentInTargetFiles(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
android_filesystem {
	name: "vendor_ramdisk",
	type: "compressed_cpio",
}
android_filesystem {
	name: "vendor_ramdisk_fragment",
	type: "compressed_cpio",
	ramdisk_fragment_name: "dlkm",
	ramdisk_fragment_type: "DLKM",
}
bootimg {
	name: "vendor_boot",
	boot_image_type: "vendor_boot",
	header_version: "4",
	ramdisk_module: "vendor_ramdisk",
	ramdisk_fragment_modules: ["vendor_ramdisk_fragment"],
}
android_device {
	name: "test_device",
	vendor_boot_partition_name: "vendor_boot",
}
`)

	vendorBootImg := result.ModuleForTests(t, "test_device", "android_arm64_armv8-a")
	mkBootimgCmd := vendorBootImg.Rule("target_files_dir").RuleParams.Command
	android.AssertStringDoesContain(t, "Did not find dlkm in vendor_ramdisk_fragments file used for target_files.zip creation", mkBootimgCmd, "echo dlkm > out/soong/.intermediates/test_device/android_arm64_armv8-a/target_files_dir/VENDOR_BOOT/vendor_ramdisk_fragments")
}

func TestDexpreoptExcludeText(t *testing.T) {
	t.Parallel()

	context := android.GroupFixturePreparers(
		fixture,
		android.FixtureModifyProductVariables(func(variables android.FixtureProductVariables) {
			variables.UseBuildTimeDexopt = proptools.BoolPtr(true)
		}),
	)

	result := context.RunTestWithBp(t, `
		cc_library_shared {
			name: "libfoo",
			stl: "none",
			system_shared_libs: [],
		}
		android_app {
			name: "myapp",
			platform_apis: true,
			required: ["libfoo"],
		}
		android_filesystem {
			name: "myfilesystem",
			partition_name: "system",
			deps: ["myapp"],
		}
		android_filesystem {
			name: "myfilesystem_vendor",
			partition_name: "vendor",
			deps: ["myapp"],
		}
		android_filesystem {
			name: "myfilesystem_without_partition_name",
			deps: ["myapp"],
		}
		android_filesystem {
			name: "myfilesystem_recovery",
			partition_name: "recovery",
			deps: ["myapp"],
		}
	`)

	for _, moduleName := range []string{"myfilesystem", "myfilesystem_vendor"} {
		partition := result.ModuleForTests(t, moduleName, "android_common")
		fileList := android.ContentFromFileRuleForTests(t, result.TestContext, partition.Output("fileList"))
		android.AssertStringEquals(t, "filesystem with dexpreopt", "app/myapp/myapp.apk\netc/dexpreopt_config.json\nlib64/libfoo.so\n", fileList)
	}

	for _, moduleName := range []string{"myfilesystem_without_partition_name", "myfilesystem_recovery"} {
		partition := result.ModuleForTests(t, moduleName, "android_common")
		fileList := android.ContentFromFileRuleForTests(t, result.TestContext, partition.Output("fileList"))
		android.AssertStringEquals(t, "filesystem without dexpreopt", "app/myapp/myapp.apk\nlib64/libfoo.so\n", fileList)
	}
}

func TestTargetFilesExtras(t *testing.T) {
	t.Parallel()
	result := android.GroupFixturePreparers(
		fixture,
		android.FixtureMergeMockFs(android.MockFS{
			"bootloader.img": nil,
		}),
	).RunTestWithBp(t, `
		android_device {
			name: "test_device",
			target_files_extras: [
				{
					src: "bootloader.img",
					dst: "SIGNED_PREBUILTS/bootloader.img",
				},
			],
		}
	`)

	device := result.ModuleForTests(t, "test_device", "android_arm64_armv8-a")
	cmd := device.Rule("target_files_dir").RuleParams.Command
	android.AssertStringDoesContain(t, "Did not find copy command for target_files_extras", cmd, "cp bootloader.img out/soong/.intermediates/test_device/android_arm64_armv8-a/target_files_dir/SIGNED_PREBUILTS/bootloader.img")
}

func TestTargetFilesExtras_InvalidDest(t *testing.T) {
	t.Parallel()
	android.GroupFixturePreparers(
		fixture,
		android.FixtureMergeMockFs(android.MockFS{
			"some_file": nil,
		}),
	).ExtendWithErrorHandler(android.FixtureExpectsOneErrorPattern(
		"Cannot specify a destination in SYSTEM partition")).
		RunTestWithBp(t, `
		android_device {
			name: "test_device",
			target_files_extras: [
				{
					src: "some_file",
					dst: "SYSTEM/foo",
				},
			],
			system_partition_name: "system",
		}
		android_filesystem {
			name: "system",
		}
	`)
}

func TestFileSystemSysconfigMerge(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		android_system_image {
			name: "myfilesystem",
			base_dir: "system",
			deps: [
				"preinstalled-packages-foo",
				"preinstalled-packages-bar",
				"unrelated-sysconfig",
			],
		}

		prebuilt_etc {
			name: "preinstalled-packages-foo",
			src: "preinstalled-packages-foo.xml",
			filename: "preinstalled-packages-foo.xml",
			sub_dir: "sysconfig",
		}

		prebuilt_etc {
			name: "preinstalled-packages-bar",
			src: "preinstalled-packages-bar.xml",
			filename: "preinstalled-packages-bar.xml",
			sub_dir: "sysconfig",
		}

		prebuilt_etc {
			name: "unrelated-sysconfig",
			src: "unrelated.xml",
			filename: "unrelated.xml",
			sub_dir: "sysconfig",
		}
	`)

	fs := result.ModuleForTests(t, "myfilesystem", "android_common").Module().(*systemImage)

	// Shards must be excluded from the filesystem entries
	android.AssertStringListDoesNotContain(t, "shard foo should not be present", fs.entries, "etc/sysconfig/preinstalled-packages-foo.xml")
	android.AssertStringListDoesNotContain(t, "shard bar should not be present", fs.entries, "etc/sysconfig/preinstalled-packages-bar.xml")

	// Merged output file must be present
	android.AssertStringListContains(t, "merged file should be present", fs.entries, "etc/sysconfig/preinstalled-packages-merged-system.xml")

	// Other unrelated sysconfig files must still be present as-is
	android.AssertStringListContains(t, "unrelated sysconfig should be present", fs.entries, "etc/sysconfig/unrelated.xml")
}

func TestFileSystemSysconfigCollision(t *testing.T) {
	t.Parallel()
	fixture.ExtendWithErrorHandler(android.FixtureExpectsOneErrorPattern(
		"Naming collision detected! The module 'preinstalled-packages-merged-system' is attempting to install a file with the exact name of our merged output: etc/sysconfig/preinstalled-packages-merged-system.xml")).
		RunTestWithBp(t, `
			android_system_image {
				name: "myfilesystem",
				base_dir: "system",
				deps: [
					"preinstalled-packages-merged-system",
				],
			}

			prebuilt_etc {
				name: "preinstalled-packages-merged-system",
				src: "preinstalled-packages-merged-system.xml",
				filename: "preinstalled-packages-merged-system.xml",
				sub_dir: "sysconfig",
			}
		`)
}

func TestFilesystemConfigRuleParams(t *testing.T) {
	t.Parallel()
	testFixture := android.GroupFixturePreparers(
		fixture,
		android.FixtureModifyProductVariables(func(variables android.FixtureProductVariables) {
			variables.UseBuildTimeDexopt = proptools.BoolPtr(true)
			variables.PartitionVarsForSoongMigrationOnlyDoNotUse.PartitionQualifiedVariables =
				map[string]android.PartitionQualifiedVariablesType{
					"system": {
						BuildingImage:       true,
						BoardFileSystemType: "erofs",
					},
				}
		}),
		android.FixtureMergeMockFs(android.MockFS{
			"art_apex_manifest.pb": nil,
		}),
		android.PrepareForTestWithHostTools(
			"debugfs",
			"dexopt_compile_bucket",
			"derive_classpath",
			"fileslist",
			"fsck.erofs",
			"dexopt_generate_bucket_context",
			"dexopt_generate_common_context",
		),
	)
	result := testFixture.RunTestWithBp(t, `
		android_system_image {
			name: "my_system_image",
			partition_name: "system",
			base_dir: "system",
			deps: ["foo"],
		}
		android_filesystem {
			name: "my_vendor_image",
			partition_name: "vendor",
			deps: ["foo"],
		}
		android_filesystem {
			name: "my_ramdisk",
			type: "compressed_cpio",
			deps: ["foo"],
		}
		android_system_other_image {
			name: "my_system_other",
			system_image: "my_system_image",
		}
		system_other_dex2oat {
			name: "my_system_other_dex2oat",
			system_image: "my_system_image",
			apex_manifest_proto: "art_apex_manifest.pb",
		}
		android_filesystem_dexopt_merger {
			name: "my_vendor_dexopt_merger",
			base_image: "my_vendor_image",
			dexopt_artifacts_zip: ":dexopt_symbols",
		}
		filegroup {
			name: "dexopt_symbols",
			srcs: ["dexopt.zip"],
		}
		cc_binary {
			name: "foo",
		}
	`)

	assertFsConfig := func(moduleName string, expectedRootDir, expectedPrefix, expectedProductOut string, expectedStagingDir ...string) {
		t.Helper()
		output := result.ModuleForTests(t, moduleName, "android_common").Output("filesystem_config.txt")
		if output.Rule.String() != "android/soong/filesystem.fs_config_rule" {
			t.Fatalf("module %q: expected fs_config_rule, got %v", moduleName, output.Rule)
		}
		expectedStaging := expectedRootDir
		if len(expectedStagingDir) > 0 {
			expectedStaging = expectedStagingDir[0]
		}
		if len(output.DirectoryImplicits) != 1 || output.DirectoryImplicits[0].String() != expectedStaging {
			t.Errorf("module %q: expected DirectoryImplicits [%q], got %v", moduleName, expectedStaging, output.DirectoryImplicits)
		}
		if output.Args["rootDir"] != expectedRootDir {
			t.Errorf("module %q: expected rootDir %q, got %q", moduleName, expectedRootDir, output.Args["rootDir"])
		}
		if output.Args["prefix"] != expectedPrefix {
			t.Errorf("module %q: expected prefix %q, got %q", moduleName, expectedPrefix, output.Args["prefix"])
		}
		if output.Args["productOut"] != expectedProductOut {
			t.Errorf("module %q: expected productOut %q, got %q", moduleName, expectedProductOut, output.Args["productOut"])
		}
	}

	// For system partition, rootDir and productOut both directly reference the rebased directory (e.g. .../my_system_image/android_common/system/system),
	// because host fs_config automatically strips the trailing "/system" from productOut (-D).
	assertFsConfig("my_system_image", "out/soong/.intermediates/my_system_image/android_common/system/system", "system/", "out/soong/.intermediates/my_system_image/android_common/system/system", "out/soong/.intermediates/my_system_image/android_common/system")

	// For non-system partitions ("vendor"), productOut points to the parent of rebasedDir (.../my_vendor_image/android_common)
	// so fs_config can find <productOut>/vendor/etc/fs_config_files.
	assertFsConfig("my_vendor_image", "out/soong/.intermediates/my_vendor_image/android_common/vendor", "vendor/", "out/soong/.intermediates/my_vendor_image/android_common")

	// For cpio ramdisks, prefix must be empty ("") so mkbootfs config rules correctly match root files.
	assertFsConfig("my_ramdisk", "out/soong/.intermediates/my_ramdisk/android_common/my_ramdisk", "", "out/soong/.intermediates/my_ramdisk/android_common")

	// For system_other (both android_system_other_image and system_other_dex2oat), prefix must be "system/" and
	// productOut must reference the linked system image's rebased directory where `/system/etc/fs_config_files` resides.
	assertFsConfig("my_system_other", "out/soong/.intermediates/my_system_other/android_common/system_other", "system/", "out/soong/.intermediates/my_system_image/android_common/system/system")
	assertFsConfig("my_system_other_dex2oat", "out/soong/.intermediates/my_system_other_dex2oat/android_common/merge/system_other", "system/", "out/soong/.intermediates/my_system_image/android_common/system/system")

	// For dexopt merger processing non-system partition ("vendor"), productOut must correctly point to the parent directory.
	assertFsConfig("my_vendor_dexopt_merger", "out/soong/.intermediates/my_vendor_dexopt_merger/android_common/vendor", "vendor/", "out/soong/.intermediates/my_vendor_dexopt_merger/android_common")
}

func TestSystemOtherDex2oatDeps(t *testing.T) {
	result := android.GroupFixturePreparers(
		fixture,
		android.FixtureModifyProductVariables(func(variables android.FixtureProductVariables) {
			variables.UseBuildTimeDexopt = proptools.BoolPtr(true)
			variables.PartitionVarsForSoongMigrationOnlyDoNotUse.PartitionQualifiedVariables =
				map[string]android.PartitionQualifiedVariablesType{
					"system": {
						BuildingImage:       true,
						BoardFileSystemType: "erofs",
					},
				}
		}),
		android.FixtureMergeMockFs(android.MockFS{
			"art_apex_manifest.pb": nil,
		}),
	).RunTestWithBp(t, `
		android_system_image {
			name: "my_system_image",
			partition_name: "system",
			base_dir: "system",
		}
		system_other_dex2oat {
			name: "my_system_other_dex2oat",
			system_image: "my_system_image",
			apex_manifest_proto: "art_apex_manifest.pb",
			deps: ["foo"],
		}
		cc_binary {
			name: "foo",
		}
	`)

	mod := result.ModuleForTests(t, "my_system_other_dex2oat", "android_common")
	stagingRule := mod.Rule("create_system_other_staging")
	android.AssertStringDoesContain(t, "staging rule should copy deps to staging dir", stagingRule.RuleParams.Command, "-t out/soong/.intermediates/my_system_other_dex2oat/android_common/merge/system_other/bin")
	android.AssertStringDoesContain(t, "staging rule should include foo binary", stagingRule.RuleParams.Command, "out/soong/.intermediates/foo/android_arm64_armv8-a/foo")
}

func TestOtaRecoveryRamdiskVintfInstalls(t *testing.T) {
	t.Parallel()
	result := fixture.RunTestWithBp(t, `
		android_filesystem {
			name: "my_ota_recovery_ramdisk",
			partition_type: "ota_recovery_ramdisk",
			deps: [
				"ota_boot_service",
			],
		}

		cc_binary {
			name: "ota_boot_service",
			stl: "none",
			ota_recovery_ramdisk_available: true,
			vintf_fragments: [
				"ota_boot_manifest.xml",
			],
		}
	`)

	otaRecoveryFs := result.ModuleForTests(t, "my_ota_recovery_ramdisk", "android_common")
	info, ok := android.OtherModuleProvider(result.TestContext, otaRecoveryFs.Module(), FilesystemProvider)
	android.AssertBoolEquals(t, "my_ota_recovery_ramdisk must provide FilesystemProvider", true, ok)

	var fullInstallPathStrings []string
	for _, fip := range info.FullInstallPaths {
		fullInstallPathStrings = append(fullInstallPathStrings, android.PathRelativeToTop(fip.FullInstallPath))
	}
	android.AssertStringListContains(t,
		"ota_recovery_ramdisk vintf should be installed under system/etc/vintf/manifest",
		fullInstallPathStrings,
		"out/target/product/test_device/ota_recovery_ramdisk/system/etc/vintf/manifest/ota_boot_manifest.xml",
	)
}
