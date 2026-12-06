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

package cc

import (
	"android/soong/android"
	"strings"
	"testing"

	"github.com/google/blueprint"
)

func assertHasOutput(t *testing.T, ctx android.OtherModuleProviderContext, mod android.ModuleOrProxy, output string) {
	t.Helper()
	found := false
	for _, path := range android.GetInstallFiles(ctx, mod).InstallFiles {
		if strings.HasSuffix(path.String(), output) {
			found = true
		}
	}
	if !found {
		outputs := []android.InstallPath{}
		for _, ps := range android.GetInstallFiles(ctx, mod).InstallFiles {
			outputs = append(outputs, ps)
		}
		t.Errorf("output %q not found in %v", output, outputs)
	}
}

func assertHasNoOutput(t *testing.T, ctx android.OtherModuleProviderContext, mod android.ModuleOrProxy, output string) {
	t.Helper()
	for _, path := range android.GetInstallFiles(ctx, mod).InstallFiles {
		if strings.HasSuffix(path.String(), output) {
			t.Errorf("output %q found", output)
		}
	}
}

func assertHasSymlinkOutput(t *testing.T, ctx android.OtherModuleProviderContext, mod android.ModuleOrProxy, symlink, target string) {
	t.Helper()
	var symlinkOutput android.PackagingSpec
	found := false
	for _, ps := range android.GetInstallFiles(ctx, mod).PackagingSpecs {
		if ps.RelPathInPackage() == symlink {
			symlinkOutput = ps
			found = true
		}
	}
	if found {
		android.AssertStringEquals(t, "symlink expected", target, symlinkOutput.SymlinkTarget())
	} else {
		outputs := []string{}
		for _, ps := range android.GetInstallFiles(ctx, mod).PackagingSpecs {
			outputs = append(outputs, ps.RelPathInPackage())
		}
		t.Errorf("symlink %q not found in %v", symlink, outputs)
	}
}

func assertHasNoPackagingSpec(t *testing.T, ctx android.OtherModuleProviderContext, mod android.ModuleOrProxy, path string) {
	t.Helper()
	found := false
	for _, ps := range android.GetInstallFiles(ctx, mod).PackagingSpecs {
		if ps.RelPathInPackage() == path {
			found = true
		}
	}
	if found {
		t.Errorf("output %q found", path)
	}
}

func assertLinked(t *testing.T, module android.TestingModule, lib string) {
	t.Helper()
	ldRule := module.Rule("ld")
	foundLib := false
	for _, implicit := range ldRule.Implicits {
		if strings.HasSuffix(implicit.String(), "/"+lib) {
			foundLib = true
		}
	}
	if !foundLib {
		t.Errorf("expected %s to link against %s, but not found in implicits: %v", module.Module().Name(), lib, ldRule.Implicits)
	}
}

func assertNotLinked(t *testing.T, module android.TestingModule, lib string) {
	t.Helper()
	ldRule := module.Rule("ld")
	foundLib := false
	for _, implicit := range ldRule.Implicits {
		if strings.Contains(implicit.String(), "/"+lib) {
			foundLib = true
		}
	}
	if foundLib {
		t.Errorf("expected %s NOT to link against %s, but found in implicits: %v", module.Module().Name(), lib, ldRule.Implicits)
	}
}

func getDirectDepsWithTag(ctx *android.TestContext, module android.TestingModule, expectedTag blueprint.DependencyTag) (deps []string) {
	ctx.VisitDirectDepsProxiesWithTags(module.Module(), func(m blueprint.ModuleProxy, tag blueprint.DependencyTag) {
		if tag == expectedTag {
			deps = append(deps, m.Name())
		}
	})
	return
}

func TestBundleLibrary_InstallBundleAndSymlink(t *testing.T) {
	t.Parallel()
	ctx := testCc(t, `
	cc_library {
		name: "libfoo",
		srcs: ["foo.c"],
		system_shared_libs: [],
		split_all_variants: true,
	}

	cc_library_bundle {
		name: "libbundle",
		bundled_libs: ["libfoo"],
		system_shared_libs: [],
		split_all_variants: true,
	}

	cc_library {
		name: "libbar",
		srcs: ["bar.c"],
		shared_libs: ["libfoo"],
		system_shared_libs: [],
		split_all_variants: true,
	}`)

	libbundle := ctx.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
	assertHasSymlinkOutput(t, ctx, libbundle.Module(), "lib64/libfoo.so", "libbundle.so")
}

func TestBundleLibrary_CollectBundledLibs_FromBinary(t *testing.T) {
	t.Parallel()
	ctx := testCc(t, `
	cc_library_bundle {
		name: "libbundle",
		root_modules: ["app_process"],
	}

	cc_binary {
		name: "app_process",
		compile_multilib: "both",
		multilib: {
			lib32: {suffix: "32"},
			lib64: {suffix: "64"},
		},
		srcs: ["app_process.c"],
		shared_libs: ["libfoo"],
	}

	cc_library {
		name: "libfoo",
		shared_libs: ["libbar"],
	}

	cc_library {
		name: "libbar",
	}
	`)

	libbundle := ctx.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
	assertLinked(t, libbundle, "libfoo.a")
	assertLinked(t, libbundle, "libbar.a")
}

func TestBundleLibrary_CollectLibsFrom64Binary(t *testing.T) {
	t.Parallel()
	ctx := testCc(t, `
	cc_library_bundle {
		name: "libbundle",
		multilib: {
			lib64: {
				root_modules: ["mybin"],
			},
		},
	}

	cc_binary {
		name: "mybin",
		shared_libs: ["libfoo"],
	}

	cc_library {
		name: "libfoo",
		shared_libs: ["libbar"],
	}

	cc_library {
		name: "libbar",
	}
	`)

	// lib64
	{
		libbundle := ctx.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
		assertLinked(t, libbundle, "libfoo.a")
		assertLinked(t, libbundle, "libbar.a")
	}
	// lib32
	{
		libbundle := ctx.ModuleForTests(t, "libbundle", "android_arm_armv7-a-neon_shared")
		assertNotLinked(t, libbundle, "libfoo.a")
		assertNotLinked(t, libbundle, "libbar.a")
	}
}

func TestBundleLibrary_CollectBundledLibs_FromLibrary(t *testing.T) {
	t.Parallel()
	ctx := testCc(t, `
	cc_library_bundle {
		name: "libbundle",
		root_modules: ["libfoo"],
	}

	cc_library {
		name: "libfoo",
		shared_libs: ["libbar"],
	}

	cc_library {
		name: "libbar",
	}
	`)

	libbundle := ctx.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
	assertLinked(t, libbundle, "libfoo.a")
	assertLinked(t, libbundle, "libbar.a")
}

func TestBundleLibrary_SkipApexLibs(t *testing.T) {
	t.Parallel()
	ctx := testCc(t, `
	cc_library_bundle {
		name: "libbundle",
		root_modules: ["libfoo"],
	}

	cc_library {
		name: "libfoo",
		shared_libs: ["libbar"],
	}

	cc_library {
		name: "libbar",
		apex_available:[ "com.android.bar"],
		stubs: {
			symbol_file: "libbar.map.txt",
		}
	}
	`)

	libbundle := ctx.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
	assertLinked(t, libbundle, "libfoo.a")
	assertNotLinked(t, libbundle, "libbar.a")
	assertLinked(t, libbundle, "android_arm64_armv8-a_shared_current/libbar.so")
}

func TestBundleLibrary_ExcludeBundledLibs(t *testing.T) {
	t.Parallel()
	ctx := testCc(t, `
	cc_library_bundle {
		name: "libbundle",
		root_modules: ["libfoo"],
		exclude_bundled_libs: ["libbaz"],
	}

	cc_library {
		name: "libfoo",
		shared_libs: ["libbar", "libbaz"],
	}

	cc_library {
		name: "libbar",
	}

	cc_library {
		name: "libbaz",
	}
	`)

	libbundle := ctx.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
	assertLinked(t, libbundle, "libfoo.a")
	assertLinked(t, libbundle, "libbar.a")
	assertNotLinked(t, libbundle, "libbaz.a")
	assertLinked(t, libbundle, "libbaz.so")
}

func TestBundleLibrary_ExcludeRootModules(t *testing.T) {
	t.Parallel()
	ctx := testCc(t, `
	cc_library_bundle {
		name: "libbundle",
		multilib: {
			lib64: {
				root_modules: ["app"],
				exclude_root_modules: ["init"],
			},
		},
	}

	cc_binary {
		name: "app",
		shared_libs: ["libbase", "libapp"],
	}

	cc_binary {
		name: "init",
		shared_libs: ["libbase"],
	}

	cc_library {
		name: "libbase",
	}

	cc_library {
		name: "libapp",
		shared_libs: ["libbase"],
	}
	`)

	libbundle := ctx.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
	assertLinked(t, libbundle, "libapp.a")
	assertLinked(t, libbundle, "libbase.so")
	assertNotLinked(t, libbundle, "libbase.a")
}

func TestBundleLibrary_LinkBundledLibs(t *testing.T) {
	t.Parallel()
	ctx := testCc(t, `
	cc_library_bundle {
		name: "libbundle",
		bundled_libs: ["libfoo", "libbar"],
	}

	cc_library {
		name: "libfoo",
	}

	cc_library {
		name: "libbar",
	}`)

	libbundle := ctx.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
	assertLinked(t, libbundle, "libfoo.a")
	assertLinked(t, libbundle, "libbar.a")
}

func TestBundleLibrary_DependencyAmongBundledLibs(t *testing.T) {
	t.Parallel()
	testCc(t, `
	cc_library {
		name: "libfoo",
		srcs: ["foo.c"],
		shared_libs: ["libbar"],
	}

	cc_library {
		name: "libbar",
		srcs: ["bar.c"],
	}

	cc_library_bundle {
		name: "libbundle",
		bundled_libs: ["libfoo", "libbar"],
	}
	`)

	// No error expected
}

func TestBundleLibrary_KatiWithoutSoongSystemImage(t *testing.T) {
	t.Parallel()
	bp := `
		cc_library {
			name: "libfoo",
			srcs: ["foo.c"],
		}

		cc_library_bundle {
			name: "libbundle",
			root_modules: ["libroot"],
		}

		cc_library {
			name: "libroot",
			srcs: ["root.c"],
			shared_libs: ["libfoo"],
		}
	`

	// Case 1: Kati is enabled, but Soong system image is not used (e.g. brya / Make-based packaging).
	// The bundle should not collect any modules for bundling.
	resultKatiMake := android.GroupFixturePreparers(
		prepareForCcTest,
		android.FixtureModifyConfig(android.SetKatiEnabledForTests),
	).RunTestWithBp(t, bp)

	bundleKatiMake := resultKatiMake.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
	assertNotLinked(t, bundleKatiMake, "libfoo.a")
	assertHasNoOutput(t, resultKatiMake, bundleKatiMake.Module(), "libfoo.so")

	// Case 2: Kati is enabled, AND Soong system image is used (e.g. cuttlefish / aosp_cf).
	// The bundle should collect root modules and bundled dependencies, and install symlinks normally.
	resultSoongImage := android.GroupFixturePreparers(
		prepareForCcTest,
		android.FixtureModifyConfig(android.SetKatiEnabledForTests),
		android.FixtureModifyProductVariables(func(variables android.FixtureProductVariables) {
			variables.UseSoongSystemImage = BoolPtr(true)
		}),
	).RunTestWithBp(t, bp)

	bundleSoongImage := resultSoongImage.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
	assertLinked(t, bundleSoongImage, "libfoo.a")
	assertHasSymlinkOutput(t, resultSoongImage, bundleSoongImage.Module(), "lib64/libfoo.so", "libbundle.so")
}

func TestBundleLibrary_NativeBridgeNotSupported(t *testing.T) {
	t.Parallel()
	android.GroupFixturePreparers(
		prepareForCcTest,
		android.FixtureModifyConfig(func(config android.Config) {
			config.Targets[android.Android] = []android.Target{
				{Os: android.Android, Arch: android.Arch{ArchType: android.X86_64, ArchVariant: "", Abi: []string{"x86_64"}}},
				{Os: android.Android, Arch: android.Arch{ArchType: android.Arm64, ArchVariant: "armv8-a", Abi: []string{"arm64-v8a"}}, NativeBridge: android.NativeBridgeEnabled},
			}
		}),
	).RunTestWithBp(t, `
		cc_library {
			name: "libfoo",
			srcs: ["foo.c"],
			stl: "none",
			system_shared_libs: [],

			native_bridge_supported: true,
		}
		cc_library {
			name: "libuser",
			srcs: ["user.c"],
			stl: "none",
			system_shared_libs: [],
			shared_libs: ["libfoo"],

			native_bridge_supported: true,
			split_all_variants: true,
		}
		cc_library_bundle {
			name: "libbundle",
			bundled_libs: ["libfoo"],
		}`)
}

func TestBundleLibrary_Stem(t *testing.T) {
	t.Parallel()
	ctx := testCc(t, `
	cc_library {
		name: "libfoo",
		srcs: ["foo.c"],
		stem: "libfoo_alt",
	}

	cc_library_bundle {
		name: "libbundle",
		bundled_libs: ["libfoo"],
	}`)

	libbundle := ctx.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
	assertHasSymlinkOutput(t, ctx, libbundle.Module(), "lib64/libfoo_alt.so", "libbundle.so")
}

func TestBundleLibrary_RelativeInstallPathError(t *testing.T) {
	t.Parallel()
	prepareForCcTest.
		ExtendWithErrorHandler(android.FixtureExpectsAtLeastOneErrorMatchingPattern(`bundled library "libfoo" cannot have relative_install_path`)).
		RunTestWithBp(t, `
	cc_library {
		name: "libfoo",
		srcs: ["foo.c"],
		relative_install_path: "foo",
		split_all_variants: true,
	}

	cc_library_bundle {
		name: "libbundle",
		bundled_libs: ["libfoo"],
	}`)
}

func TestBundleLibrary_SharedLibAutomatic(t *testing.T) {
	t.Parallel()
	ctx := testCc(t, `
	cc_library {
		name: "libfoo",
		srcs: ["foo.c"],
		shared_libs: ["libexternal"],
	}

	cc_library {
		name: "libexternal",
		srcs: ["ext.c"],
	}

	cc_library_bundle {
		name: "libbundle",
		bundled_libs: ["libfoo"],
	}`)

	// Verify that libbundle depends on libexternal.so
	libbundle := ctx.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
	assertLinked(t, libbundle, "libexternal.so")
}

func TestBundleLibraryStaticDeduplication(t *testing.T) {
	t.Parallel()
	ctx := testCc(t, `
		cc_library_bundle {
			name: "libbundle",
			bundled_libs: ["libfoo", "libbar"],
			system_shared_libs: [],
			split_all_variants: true,
		}

		cc_library {
			name: "libfoo",
			srcs: ["foo.c"],
			whole_static_libs: ["libbar"],
			system_shared_libs: [],
			split_all_variants: true,
		}

		cc_library {
			name: "libbar",
			srcs: ["bar.c"],
			system_shared_libs: [],
			split_all_variants: true,
		}
	`)

	libbundle := ctx.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
	assertLinked(t, libbundle, "libfoo.a")
	assertNotLinked(t, libbundle, "libbar.a")
}

func TestBundleLibraryTransitiveStaticLibs(t *testing.T) {
	t.Parallel()
	ctx := testCc(t, `
		cc_library_bundle {
			name: "libbundle",
			bundled_libs: ["libfoo"],
			system_shared_libs: [],
			split_all_variants: true,
		}

		cc_library {
			name: "libfoo",
			srcs: ["foo.c"],
			static_libs: ["libbar"], // normal static lib!
			system_shared_libs: [],
			split_all_variants: true,
		}

		cc_library {
			name: "libbar",
			srcs: ["bar.c"],
			system_shared_libs: [],
			split_all_variants: true,
		}
	`)

	libbundle := ctx.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
	assertLinked(t, libbundle, "libbar.a")
}

func TestBundleLibrary_AfdoDisabled(t *testing.T) {
	t.Parallel()
	result := android.GroupFixturePreparers(
		PrepareForTestWithFdoProfile,
		prepareForCcTest,
		android.FixtureAddTextFile("fdo_profiles_package/libfoo.afdo", ""),
		android.FixtureModifyProductVariables(func(variables android.FixtureProductVariables) {
			variables.AfdoProfiles = []string{
				"libfoo://fdo_profiles_package:libfoo_afdo",
			}
		}),
		android.FixtureMergeEnv(map[string]string{
			"SOONG_GENERATE_AFDO_PROFILES": "true",
		}),
		android.MockFS{
			"fdo_profiles_package/Android.bp": []byte(`
				fdo_profile {
					name: "libfoo_afdo",
					profile: "libfoo.afdo",
				}
			`),
		}.AddToFixture(),
	).RunTestWithBp(t, `
		cc_library_bundle {
			name: "libbundle",
			bundled_libs: ["libfoo"],
		}

		cc_library {
			name: "libfoo",
			srcs: ["foo.c"],
			afdo: true,
			system_shared_libs: [],
		}
	`)

	// The dependency graph should be:
	//                        libfoo (shared)        -> libfoo (static-afdo)
	//  libbundle (shared) -> libfoo (shared-bundle) -> libfoo (static)

	libbundle := result.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
	libfooShared := result.ModuleForTests(t, "libfoo", "android_arm64_armv8-a_shared")
	libfooSharedBundle := result.ModuleForTests(t, "libfoo", "android_arm64_armv8-a_shared_bundle")
	libfooStatic := result.ModuleForTests(t, "libfoo", "android_arm64_armv8-a_static")
	libfooStaticAfdo := result.ModuleForTests(t, "libfoo", "android_arm64_armv8-a_static_afdo-libfoo")

	android.AssertHasDirectDep(t, result, libbundle.Module(), libfooSharedBundle.Module())
	android.AssertHasDirectDep(t, result, libfooSharedBundle.Module(), libfooStatic.Module())
	android.AssertHasDirectDep(t, result, libfooShared.Module(), libfooStaticAfdo.Module())

	// libfoo(static) should be AFDO-disabled
	cflagsBundled := libfooStatic.Output("obj/foo.o").Args["cFlags"]
	if strings.Contains(cflagsBundled, "-fprofile-sample-use") {
		t.Errorf("expected AFDO to be disabled for bundled library variant, but cflags contained -fprofile-sample-use: %q", cflagsBundled)
	}
}

func TestBundleLibrary_AfdoEnabled(t *testing.T) {
	t.Parallel()
	result := android.GroupFixturePreparers(
		PrepareForTestWithFdoProfile,
		prepareForCcTest,
		android.FixtureAddTextFile("fdo_profiles_package/libbundle.afdo", ""),
		android.FixtureModifyProductVariables(func(variables android.FixtureProductVariables) {
			variables.AfdoProfiles = []string{
				"libbundle://fdo_profiles_package:libbundle_afdo",
			}
		}),
		android.FixtureMergeEnv(map[string]string{
			"SOONG_GENERATE_AFDO_PROFILES": "true",
		}),
		android.MockFS{
			"fdo_profiles_package/Android.bp": []byte(`
				fdo_profile {
					name: "libbundle_afdo",
					profile: "libbundle.afdo",
				}
			`),
		}.AddToFixture(),
	).RunTestWithBp(t, `
		cc_library_bundle {
			name: "libbundle",
			bundled_libs: ["libfoo"],
			afdo: true,
		}

		cc_library {
			name: "libfoo",
			srcs: ["foo.c"],
			system_shared_libs: [],
		}
	`)

	libbundle := result.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
	libfooSharedBundleAfdo := result.ModuleForTests(t, "libfoo", "android_arm64_armv8-a_shared_bundle_afdo-libbundle")
	libfooStaticAfdo := result.ModuleForTests(t, "libfoo", "android_arm64_armv8-a_static_afdo-libbundle")

	android.AssertHasDirectDep(t, result, libbundle.Module(), libfooSharedBundleAfdo.Module())
	android.AssertHasDirectDep(t, result, libfooSharedBundleAfdo.Module(), libfooStaticAfdo.Module())

	// libfoo(static) should receive -fprofile-sample-use from libbundle.afdo
	cflagsBundled := libfooStaticAfdo.Output("obj/foo.o").Args["cFlags"]
	if !strings.Contains(cflagsBundled, "-fprofile-sample-use=fdo_profiles_package/libbundle.afdo") {
		t.Errorf("expected AFDO to be enabled for bundled library variant, but cflags did not contain -fprofile-sample-use: %q", cflagsBundled)
	}
}

func TestBundleLibrary_SharedOnly(t *testing.T) {
	t.Parallel()
	bp := `
		cc_library_bundle {
			name: "libbundle",
			bundled_libs: ["libfoo"],
		}

		cc_library_shared {
			name: "libfoo",
			srcs: ["foo.c"],
			shared: {
				cflags: ["-DSHARED_ONLY"],
			},
			system_shared_libs: [],
		}

		cc_library {
			name: "libconsumer",
			srcs: ["consumer.c"],
			shared_libs: ["libfoo"],
			system_shared_libs: [],
		}
	`

	result := android.GroupFixturePreparers(
		prepareForCcTest,
	).RunTestWithBp(t, bp)

	// Verify that the bundle variant uses the shared properties (cflags)
	libfooForBundle := result.ModuleForTests(t, "libfoo", "android_arm64_armv8-a_shared_bundle")
	cflagsBundled := libfooForBundle.Output("obj/foo.o").Args["cFlags"]
	if !strings.Contains(cflagsBundled, "-DSHARED_ONLY") {
		t.Errorf("expected bundle variant to have -DSHARED_ONLY, but cflags was: %q", cflagsBundled)
	}
}

func TestBundleLibrary_DedupSharedLib(t *testing.T) {
	t.Parallel()
	ctx := testCc(t, `
		cc_library_bundle {
			name: "libbundle",
			bundled_libs: ["libfoo", "libbar"],
		}

		cc_library {
			name: "libfoo",
			srcs: ["foo.c"],
			shared_libs: ["libbar", "libbaz"],
		}

		cc_library {
			name: "libbar",
			srcs: ["bar.c"],
			shared_libs: ["libbaz"],
		}

		cc_library {
			name: "libbaz",
			srcs: ["baz.c"],
		}
	`)

	libbundle := ctx.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
	assertLinked(t, libbundle, "libfoo.a")
	assertLinked(t, libbundle, "libbar.a")
	assertNotLinked(t, libbundle, "libbar.so") // deduped because it's bundled!
	assertLinked(t, libbundle, "libbaz.so")    // collected via libbar
}

func TestBundleLibrary_BundlingTargetSpecific(t *testing.T) {
	t.Parallel()
	ctx := testCc(t, `
		cc_library_bundle {
			name: "libbundle",
			root_modules: ["libfoo"],
			target: {
				android_arm: {
					root_modules: ["libbar"],
				},
			},
		}

		cc_library {
			name: "libfoo",
			srcs: ["foo.c"],
		}

		cc_library_shared {
			name: "libbar",
			srcs: ["bar.c"],

			target: {
				android_arm64: {
					enabled: false,
				},
			}
		}
	`)

	{
		libbundle := ctx.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
		assertHasSymlinkOutput(t, ctx, libbundle.Module(), "lib64/libfoo.so", "libbundle.so")
		assertHasNoOutput(t, ctx, libbundle.Module(), "lib64/libbar.so")
	}
	{
		libbundle := ctx.ModuleForTests(t, "libbundle", "android_arm_armv7-a-neon_shared")
		assertHasSymlinkOutput(t, ctx, libbundle.Module(), "lib/libfoo.so", "libbundle.so")
		assertHasSymlinkOutput(t, ctx, libbundle.Module(), "lib/libbar.so", "libbundle.so")
	}
}

func TestBundleLibrary_BundlingMultilibFirst(t *testing.T) {
	t.Parallel()
	ctx := testCc(t, `
		cc_library_bundle {
			name: "libbundle",
			root_modules: ["libfoo", "libbaz"],
			multilib: {
				first: {
					root_modules: ["libbar"],
					exclude_root_modules: ["libbaz"],
				},
			},
		}

		cc_library {
			name: "libfoo",
			srcs: ["foo.c"],
		}

		cc_library {
			name: "libbar",
			srcs: ["bar.c"],
			compile_multilib: "first",
		}

		cc_library {
			name: "libbaz",
			srcs: ["baz.c"],
		}
	`)

	{
		libbundle := ctx.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
		assertHasSymlinkOutput(t, ctx, libbundle.Module(), "lib64/libfoo.so", "libbundle.so")
		assertHasSymlinkOutput(t, ctx, libbundle.Module(), "lib64/libbar.so", "libbundle.so")
		assertHasNoOutput(t, ctx, libbundle.Module(), "lib64/libbaz.so")
	}
	{
		libbundle := ctx.ModuleForTests(t, "libbundle", "android_arm_armv7-a-neon_shared")
		assertHasSymlinkOutput(t, ctx, libbundle.Module(), "lib/libfoo.so", "libbundle.so")
		assertHasNoOutput(t, ctx, libbundle.Module(), "lib/libbar.so")
		assertHasSymlinkOutput(t, ctx, libbundle.Module(), "lib/libbaz.so", "libbundle.so")
	}
}

func TestBundleLibrary_BundlingMultilibPrefer32(t *testing.T) {
	t.Parallel()
	bp := `
		cc_library_bundle {
			name: "libbundle",
			root_modules: ["libfoo"],
			multilib: {
				prefer32: {
					root_modules: ["libbar"],
				},
			},
		}

		cc_library {
			name: "libfoo",
			srcs: ["foo.c"],
		}

		cc_library {
			name: "libbar",
			srcs: ["bar.c"],
			compile_multilib: "prefer32",
		}
	`

	// Dual 64-bit + 32-bit targets
	{
		ctx := testCc(t, bp)
		libbundle64 := ctx.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
		assertHasSymlinkOutput(t, ctx, libbundle64.Module(), "lib64/libfoo.so", "libbundle.so")
		assertHasNoOutput(t, ctx, libbundle64.Module(), "lib64/libbar.so")

		libbundle32 := ctx.ModuleForTests(t, "libbundle", "android_arm_armv7-a-neon_shared")
		assertHasSymlinkOutput(t, ctx, libbundle32.Module(), "lib/libfoo.so", "libbundle.so")
		assertHasSymlinkOutput(t, ctx, libbundle32.Module(), "lib/libbar.so", "libbundle.so")
	}

	// Dual 64-bit + 32-bit targets, IgnorePrefer32
	{
		ctx := android.GroupFixturePreparers(
			prepareForCcTest,
			android.FixtureModifyProductVariables(func(variables android.FixtureProductVariables) {
				variables.IgnorePrefer32OnDevice = true
			}),
		).RunTestWithBp(t, bp)
		libbundle64 := ctx.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
		assertHasSymlinkOutput(t, ctx, libbundle64.Module(), "lib64/libfoo.so", "libbundle.so")
		assertHasSymlinkOutput(t, ctx, libbundle64.Module(), "lib64/libbar.so", "libbundle.so")

		libbundle32 := ctx.ModuleForTests(t, "libbundle", "android_arm_armv7-a-neon_shared")
		assertHasSymlinkOutput(t, ctx, libbundle32.Module(), "lib/libfoo.so", "libbundle.so")
		assertHasNoOutput(t, ctx, libbundle32.Module(), "lib/libbar.so")
	}

	// 32-bit only target
	{
		result32Only := android.GroupFixturePreparers(
			prepareForCcTest,
			android.FixtureModifyConfig(func(config android.Config) {
				config.Targets[android.Android] = []android.Target{
					{Os: android.Android, Arch: android.Arch{ArchType: android.Arm, ArchVariant: "armv7-a-neon", Abi: []string{"armeabi-v7a"}}},
				}
			}),
		).RunTestWithBp(t, bp)

		libbundle := result32Only.ModuleForTests(t, "libbundle", "android_arm_armv7-a-neon_shared")
		assertHasSymlinkOutput(t, result32Only, libbundle.Module(), "lib/libfoo.so", "libbundle.so")
		assertHasSymlinkOutput(t, result32Only, libbundle.Module(), "lib/libbar.so", "libbundle.so")
	}

	// 64-bit only target
	{
		result64Only := android.GroupFixturePreparers(
			prepareForCcTest,
			android.FixtureModifyConfig(func(config android.Config) {
				config.Targets[android.Android] = []android.Target{
					{Os: android.Android, Arch: android.Arch{ArchType: android.Arm64, ArchVariant: "armv8-a", Abi: []string{"arm64-v8a"}}},
				}
			}),
		).RunTestWithBp(t, bp)

		libbundle := result64Only.ModuleForTests(t, "libbundle", "android_arm64_armv8-a_shared")
		assertHasSymlinkOutput(t, result64Only, libbundle.Module(), "lib64/libfoo.so", "libbundle.so")
		assertHasSymlinkOutput(t, result64Only, libbundle.Module(), "lib64/libbar.so", "libbundle.so")
	}
}

func TestBundleLibrary_ExcludeApexDeps(t *testing.T) {
	t.Parallel()
	//               libbundle
	//                  |
	//               libroot
	//               /      \
	//           libfoo   libbar
	//            /   |
	//  (apex)libbaz  |
	//            \   |
	//            libqux
	ctx := testCc(t, `
		cc_library_bundle {
			name: "mybundle",
			root_modules: ["libroot"],
			exclude_apex_deps: true,
		}

		cc_library {
			name: "libroot",
			stl: "none",
			shared_libs: ["libfoo", "libbar"],
		}

		cc_library {
			name: "libfoo",
			stl: "none",
			shared_libs: ["libbaz", "libqux"],
		}

		cc_library {
			name: "libbar",
			stl: "none",
		}

		cc_library {
			name: "libbaz",
			apex_available: ["myapex"],
			stl: "none",
			shared_libs: ["libqux"],
			stubs: { symbol_file: "libbaz.map.txt" },
		}

		cc_library {
			name: "libqux",
			stl: "none",
			apex_available: ["//apex_available:anyapex", "//apex_available:platform"],
		}
	`)
	bundle := ctx.ModuleForTests(t, "mybundle", "android_arm64_armv8-a_shared")
	bundledLibs := getDirectDepsWithTag(ctx, bundle, bundleDepTag)
	android.AssertArrayString(t, "", []string{"libqux", "libbar"}, bundledLibs)
}
