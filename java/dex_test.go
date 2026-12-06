// Copyright 2022 Google Inc. All rights reserved.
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

package java

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"android/soong/android"

	"github.com/google/blueprint/proptools"
)

func TestR8(t *testing.T) {
	t.Parallel()
	result := PrepareForTestWithJavaDefaultModules.RunTestWithBp(t, `
		android_app {
			name: "app",
			srcs: ["foo.java"],
			libs: ["lib"],
			static_libs: ["static_lib"],
			platform_apis: true,
		}

		android_app {
			name: "stable_app",
			srcs: ["foo.java"],
			sdk_version: "current",
			min_sdk_version: "31",
		}

		android_app {
			name: "core_platform_app",
			srcs: ["foo.java"],
			sdk_version: "core_platform",
			min_sdk_version: "31",
		}

		java_library {
			name: "lib",
			srcs: ["foo.java"],
		}

		java_library {
			name: "static_lib",
			srcs: ["foo.java"],
		}
	`)

	app := result.ModuleForTests(t, "app", "android_common")
	stableApp := result.ModuleForTests(t, "stable_app", "android_common")
	corePlatformApp := result.ModuleForTests(t, "core_platform_app", "android_common")
	lib := result.ModuleForTests(t, "lib", "android_common")
	staticLib := result.ModuleForTests(t, "static_lib", "android_common")

	appJavac := app.Rule("javac")
	appR8 := app.Rule("r8")
	stableAppR8 := stableApp.Rule("r8")
	corePlatformAppR8 := corePlatformApp.Rule("r8")
	libHeader := lib.Output("turbine/lib.jar").Output
	libCombinedHeader := lib.Output("turbine-combined/lib.jar").Output
	staticLibHeader := staticLib.Output("turbine/static_lib.jar").Output

	android.AssertStringDoesContain(t, "expected lib header jar in app javac classpath",
		appJavac.Args["classpath"], libHeader.String())
	android.AssertStringDoesContain(t, "expected static_lib header jar in app javac classpath",
		appJavac.Args["classpath"], staticLibHeader.String())

	android.AssertStringDoesContain(t, "expected lib combined header jar in app r8 classpath",
		appR8.Args["r8Flags"], libCombinedHeader.String())
	android.AssertStringDoesNotContain(t, "expected no static_lib header jar in app r8 classpath",
		appR8.Args["r8Flags"], staticLibHeader.String())
	android.AssertStringDoesContain(t, "expected -ignorewarnings in app r8 flags",
		appR8.Args["r8Flags"], "-ignorewarnings")
	android.AssertStringDoesContain(t, "expected --android-platform-build in app r8 flags",
		appR8.Args["r8Flags"], "--android-platform-build")
	android.AssertStringDoesNotContain(t, "expected no --android-platform-build in stable_app r8 flags",
		stableAppR8.Args["r8Flags"], "--android-platform-build")
	android.AssertStringDoesContain(t, "expected --android-platform-build in core_platform_app r8 flags",
		corePlatformAppR8.Args["r8Flags"], "--android-platform-build")
}

func TestR8TransitiveDeps(t *testing.T) {
	t.Parallel()
	bp := `
		override_android_app {
			name: "override_app",
			base: "app",
		}

		android_app {
			name: "app",
			srcs: ["foo.java"],
			libs: [
				"lib",
				"uses_libs_dep_import",
			],
			static_libs: [
				"static_lib",
				"repeated_dep",
			],
			platform_apis: true,
		}

		java_library {
			name: "static_lib",
			srcs: ["foo.java"],
		}

		java_library {
			name: "lib",
			libs: [
				"transitive_lib",
				"repeated_dep",
				"prebuilt_lib",
			],
			static_libs: ["transitive_static_lib"],
			srcs: ["foo.java"],
		}

		java_library {
			name: "repeated_dep",
			srcs: ["foo.java"],
		}

		java_library {
			name: "transitive_static_lib",
			srcs: ["foo.java"],
		}

		java_library {
			name: "transitive_lib",
			srcs: ["foo.java"],
			libs: ["transitive_lib_2"],
		}

		java_library {
			name: "transitive_lib_2",
			srcs: ["foo.java"],
		}

		java_import {
			name: "lib",
			jars: ["lib.jar"],
		}

		java_library {
			name: "uses_lib",
			srcs: ["foo.java"],
		}

		java_library {
			name: "optional_uses_lib",
			srcs: ["foo.java"],
		}

		android_library {
			name: "uses_libs_dep",
			uses_libs: ["uses_lib"],
			optional_uses_libs: ["optional_uses_lib"],
		}

		android_library_import {
			name: "uses_libs_dep_import",
			aars: ["aar.aar"],
			static_libs: ["uses_libs_dep"],
		}
	`

	testcases := []struct {
		name      string
		unbundled bool
	}{
		{
			name:      "non-unbundled build",
			unbundled: false,
		},
		{
			name:      "unbundled build",
			unbundled: true,
		},
	}

	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fixturePreparer := PrepareForTestWithJavaDefaultModules
			if tc.unbundled {
				fixturePreparer = android.GroupFixturePreparers(
					fixturePreparer,
					android.FixtureModifyProductVariables(
						func(variables android.FixtureProductVariables) {
							variables.Unbundled_build = proptools.BoolPtr(true)
						},
					),
				)
			}
			result := fixturePreparer.RunTestWithBp(t, bp)

			getHeaderJar := func(name string) android.Path {
				mod := result.ModuleForTests(t, name, "android_common")
				return mod.Output("turbine-combined/" + name + ".jar").Output
			}

			appR8 := result.ModuleForTests(t, "app", "android_common").Rule("r8")
			overrideAppR8 := result.ModuleForTests(t, "app", "android_common_override_app").Rule("r8")
			appHeader := getHeaderJar("app")
			overrideAppHeader := result.ModuleForTests(t, "app", "android_common_override_app").Output("turbine-combined/app.jar").Output
			libHeader := getHeaderJar("lib")
			transitiveLibHeader := getHeaderJar("transitive_lib")
			transitiveLib2Header := getHeaderJar("transitive_lib_2")
			staticLibHeader := getHeaderJar("static_lib")
			transitiveStaticLibHeader := getHeaderJar("transitive_static_lib")
			repeatedDepHeader := getHeaderJar("repeated_dep")
			usesLibHeader := getHeaderJar("uses_lib")
			optionalUsesLibHeader := getHeaderJar("optional_uses_lib")
			prebuiltLibHeader := result.ModuleForTests(t, "prebuilt_lib", "android_common").Output("combined/lib.jar").Output

			for _, rule := range []android.TestingBuildParams{appR8, overrideAppR8} {
				android.AssertStringDoesNotContain(t, "expected no app header jar in app r8 classpath",
					rule.Args["r8Flags"], appHeader.String())
				android.AssertStringDoesNotContain(t, "expected no override_app header jar in app r8 classpath",
					rule.Args["r8Flags"], overrideAppHeader.String())
				android.AssertStringDoesContain(t, "expected transitive lib header jar in app r8 classpath",
					rule.Args["r8Flags"], transitiveLibHeader.String())
				android.AssertStringDoesContain(t, "expected transitive lib ^2 header jar in app r8 classpath",
					rule.Args["r8Flags"], transitiveLib2Header.String())
				android.AssertStringDoesContain(t, "expected lib header jar in app r8 classpath",
					rule.Args["r8Flags"], libHeader.String())
				android.AssertStringDoesContain(t, "expected uses_lib header jar in app r8 classpath",
					rule.Args["r8Flags"], usesLibHeader.String())
				android.AssertStringDoesContain(t, "expected optional_uses_lib header jar in app r8 classpath",
					rule.Args["r8Flags"], optionalUsesLibHeader.String())
				android.AssertStringDoesNotContain(t, "expected no static_lib header jar in app r8 classpath",
					rule.Args["r8Flags"], staticLibHeader.String())
				android.AssertStringDoesNotContain(t, "expected no transitive static_lib header jar in app r8 classpath",
					rule.Args["r8Flags"], transitiveStaticLibHeader.String())
				// we shouldn't list this dep because it is already included as static_libs in the app
				android.AssertStringDoesNotContain(t, "expected no repeated_dep header jar in app r8 classpath",
					rule.Args["r8Flags"], repeatedDepHeader.String())
				// skip a prebuilt transitive dep if the source is also a transitive dep
				android.AssertStringDoesNotContain(t, "expected no prebuilt header jar in app r8 classpath",
					rule.Args["r8Flags"], prebuiltLibHeader.String())
				android.AssertStringDoesContain(t, "expected -ignorewarnings in app r8 flags",
					rule.Args["r8Flags"], "-ignorewarnings")
				android.AssertStringDoesContain(t, "expected --android-platform-build in app r8 flags",
					rule.Args["r8Flags"], "--android-platform-build")
			}
		})
	}
}

func TestR8Flags(t *testing.T) {
	t.Parallel()
	result := PrepareForTestWithJavaDefaultModules.RunTestWithBp(t, `
		android_app {
			name: "app",
			srcs: ["foo.java"],
			platform_apis: true,
			optimize: {
				shrink: false,
				optimize: false,
				obfuscate: false,
				ignore_warnings: false,
			},
		}
	`)

	app := result.ModuleForTests(t, "app", "android_common")
	appR8 := app.Rule("r8")
	android.AssertStringDoesContain(t, "expected -dontshrink in app r8 flags",
		appR8.Args["r8Flags"], "-dontshrink")
	android.AssertStringDoesContain(t, "expected -dontoptimize in app r8 flags",
		appR8.Args["r8Flags"], "-dontoptimize")
	android.AssertStringDoesContain(t, "expected -dontobfuscate in app r8 flags",
		appR8.Args["r8Flags"], "-dontobfuscate")
	android.AssertStringDoesNotContain(t, "expected no -ignorewarnings in app r8 flags",
		appR8.Args["r8Flags"], "-ignorewarnings")
	android.AssertStringDoesContain(t, "expected --android-platform-build in app r8 flags",
		appR8.Args["r8Flags"], "--android-platform-build")
}

func TestR8DefaultAppFlags(t *testing.T) {
	for _, optimizeDefault := range []bool{true, false} {
		t.Run(fmt.Sprintf("optimize_by_default=%t", optimizeDefault), func(t *testing.T) {
			t.Parallel()
			result := android.GroupFixturePreparers(
				PrepareForTestWithJavaDefaultModules,
				android.PrepareForTestWithBuildFlag("RELEASE_R8_OPTIMIZE_BY_DEFAULT", strconv.FormatBool(optimizeDefault)),
			).RunTestWithBp(t, `
				android_app {
					name: "app",
					srcs: ["foo.java"],
					platform_apis: true,
				}
			`)

			app := result.ModuleForTests(t, "app", "android_common")
			appR8 := app.Rule("r8")

			// R8's shrink and obfuscate flags are on by default for apps unless explicitly disabled.
			android.AssertStringDoesNotContain(t, "expected no -dontshrink in app r8 flags",
				appR8.Args["r8Flags"], "-dontshrink")
			android.AssertStringDoesContain(t, "expected -dontobfuscate in app r8 flags",
				appR8.Args["r8Flags"], "-dontobfuscate")

			if optimizeDefault {
				android.AssertStringDoesNotContain(t, "expected no -dontoptimize in app r8 flags",
					appR8.Args["r8Flags"], "-dontoptimize")
				android.AssertStringDoesNotContain(t, "expected no -ignorewarnings in app r8 flags",
					appR8.Args["r8Flags"], "-ignorewarnings")
			} else {
				android.AssertStringDoesContain(t, "expected -dontoptimize in app r8 flags",
					appR8.Args["r8Flags"], "-dontoptimize")
				android.AssertStringDoesContain(t, "expected -ignorewarnings in app r8 flags",
					appR8.Args["r8Flags"], "-ignorewarnings")
			}
		})
	}
}

func TestR8ShrinkResourcesDefault(t *testing.T) {
	for _, shrinkDefault := range []bool{true, false} {
		t.Run(fmt.Sprintf("shrink_resources_by_default=%t", shrinkDefault), func(t *testing.T) {
			t.Parallel()
			result := android.GroupFixturePreparers(
				PrepareForTestWithJavaDefaultModules,
				android.PrepareForTestWithBuildFlag("RELEASE_R8_SHRINK_RESOURCES_BY_DEFAULT", strconv.FormatBool(shrinkDefault)),
			).RunTestWithBp(t, `
				android_app {
					name: "app",
					srcs: ["foo.java"],
					platform_apis: true,
				}

				android_app {
					name: "explicit_enabled_app",
					srcs: ["foo.java"],
					platform_apis: true,
					optimize: {
						shrink_resources: true,
					},
				}

				android_app {
					name: "explicit_disabled_app",
					srcs: ["foo.java"],
					platform_apis: true,
					optimize: {
						shrink_resources: false,
					},
				}

				java_library {
					name: "lib",
					srcs: ["foo.java"],
					platform_apis: true,
					installable: true,
					optimize: {
						enabled: true,
					},
				}
			`)

			app := result.ModuleForTests(t, "app", "android_common")
			appR8 := app.Rule("r8")

			if shrinkDefault {
				android.AssertStringDoesContain(t, "expected --resource-input in app r8 flags",
					appR8.Args["r8Flags"], "--resource-input")
			} else {
				android.AssertStringDoesNotContain(t, "expected no --resource-input in app r8 flags",
					appR8.Args["r8Flags"], "--resource-input")
			}

			// explicit_enabled_app should ALWAYS get --resource-input
			explicitEnabledApp := result.ModuleForTests(t, "explicit_enabled_app", "android_common")
			explicitEnabledAppR8 := explicitEnabledApp.Rule("r8")
			android.AssertStringDoesContain(t, "expected --resource-input in explicit_enabled_app r8 flags",
				explicitEnabledAppR8.Args["r8Flags"], "--resource-input")

			// explicit_disabled_app should NEVER get --resource-input
			explicitDisabledApp := result.ModuleForTests(t, "explicit_disabled_app", "android_common")
			explicitDisabledAppR8 := explicitDisabledApp.Rule("r8")
			android.AssertStringDoesNotContain(t, "expected no --resource-input in explicit_disabled_app r8 flags",
				explicitDisabledAppR8.Args["r8Flags"], "--resource-input")

			// java_library should NEVER get --resource-input even if optimize is enabled
			lib := result.ModuleForTests(t, "lib", "android_common")
			libR8 := lib.Rule("r8")
			android.AssertStringDoesNotContain(t, "expected no --resource-input in lib r8 flags",
				libR8.Args["r8Flags"], "--resource-input")
		})
	}
}

func TestD8(t *testing.T) {
	t.Parallel()
	result := PrepareForTestWithJavaDefaultModules.RunTestWithBp(t, `
		java_library {
			name: "foo",
			srcs: ["foo.java"],
			libs: ["lib"],
			static_libs: ["static_lib"],
			installable: true,
		}

		java_library {
			name: "lib",
			srcs: ["foo.java"],
		}

		java_library {
			name: "static_lib",
			srcs: ["foo.java"],
		}

		android_app {
			name: "app",
			srcs: ["foo.java"],
			platform_apis: true,
			optimize: {
				enabled: false,
			},
		}
	`)

	foo := result.ModuleForTests(t, "foo", "android_common")
	lib := result.ModuleForTests(t, "lib", "android_common")
	app := result.ModuleForTests(t, "app", "android_common")
	staticLib := result.ModuleForTests(t, "static_lib", "android_common")

	fooJavac := foo.Rule("javac")
	fooD8 := foo.Rule("d8")
	appD8 := app.Rule("d8")
	libHeader := lib.Output("turbine/lib.jar").Output
	libCombinedHeader := lib.Output("turbine-combined/lib.jar").Output
	staticLibHeader := staticLib.Output("turbine/static_lib.jar").Output

	android.AssertStringDoesContain(t, "expected lib header jar in foo javac classpath",
		fooJavac.Args["classpath"], libHeader.String())
	android.AssertStringDoesContain(t, "expected static_lib header jar in foo javac classpath",
		fooJavac.Args["classpath"], staticLibHeader.String())

	android.AssertStringDoesContain(t, "expected lib combined header jar in foo d8 classpath",
		fooD8.Args["d8Flags"], libCombinedHeader.String())
	android.AssertStringDoesNotContain(t, "expected no  static_lib header jar in foo javac classpath",
		fooD8.Args["d8Flags"], staticLibHeader.String())

	// A --release flag is added only for targets that opt out of default R8 behavior (e.g., apps).
	// For library targets that don't use R8 by default, no --debug or --release flag should be
	// added, instead relying on default D8 behavior (--debug).
	android.AssertStringDoesContain(t, "expected --release in app d8 flags",
		appD8.Args["d8Flags"], "--release")
	android.AssertStringDoesNotContain(t, "expected no --release flag in lib d8 flags",
		fooD8.Args["d8Flags"], "--release")
	android.AssertStringDoesNotContain(t, "expected no --debug flag in lib d8 flags",
		fooD8.Args["d8Flags"], "--debug")
}

func TestD8ReleaseMode(t *testing.T) {
	t.Parallel()
	bp := `
		java_library {
			name: "lib",
			srcs: ["foo.java"],
			installable: true,
		}

		android_app {
			name: "app",
			srcs: ["foo.java"],
			platform_apis: true,
			optimize: {
				enabled: false,
			},
		}

		java_library {
			name: "lib_explicit_debug",
			srcs: ["foo.java"],
			installable: true,
			dxflags: ["--debug"],
		}

		java_library {
			name: "lib_explicit_release",
			srcs: ["foo.java"],
			installable: true,
			dxflags: ["--release"],
		}

		android_test {
			name: "test",
			srcs: ["foo.java"],
			platform_apis: true,
		}
	`

	testCases := []struct {
		name           string
		releaseDefault bool
		eng            bool
		env            map[string]string
		expected       map[string]string // module -> expected flag ("--release", "--debug", or "" for neither)
	}{
		{
			name:           "default_behavior",
			releaseDefault: false,
			eng:            false,
			expected: map[string]string{
				"lib":                  "",
				"app":                  "--release",
				"lib_explicit_debug":   "--debug",
				"lib_explicit_release": "--release",
				"test":                 "",
			},
		},
		{
			name:           "release_mode_by_default",
			releaseDefault: true,
			eng:            false,
			expected: map[string]string{
				"lib":                  "--release",
				"app":                  "--release",
				"lib_explicit_debug":   "--debug",
				"lib_explicit_release": "--release",
				"test":                 "",
			},
		},
		{
			name:           "eng_build",
			releaseDefault: false,
			eng:            true,
			expected: map[string]string{
				"lib":                  "--debug",
				"app":                  "--debug",
				"lib_explicit_debug":   "--debug",
				"lib_explicit_release": "--release",
				"test":                 "--debug",
			},
		},
		{
			name:           "release_mode_by_default_on_eng_build",
			releaseDefault: true,
			eng:            true,
			expected: map[string]string{
				"lib":                  "--debug",
				"app":                  "--debug",
				"lib_explicit_debug":   "--debug",
				"lib_explicit_release": "--release",
				"test":                 "--debug",
			},
		},
		{
			name:           "release_mode_by_default_with_NO_OPTIMIZE_DX",
			releaseDefault: true,
			eng:            false,
			env:            map[string]string{"NO_OPTIMIZE_DX": "true"},
			expected: map[string]string{
				"lib":                  "--debug",
				"app":                  "--debug",
				"lib_explicit_debug":   "--debug",
				"lib_explicit_release": "--debug", // Overridden by NO_OPTIMIZE_DX
				"test":                 "--debug",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			preparers := android.GroupFixturePreparers(
				PrepareForTestWithJavaDefaultModules,
				android.PrepareForTestWithBuildFlag("RELEASE_D8_RELEASE_MODE_BY_DEFAULT", strconv.FormatBool(tc.releaseDefault)),
				android.FixtureModifyProductVariables(func(variables android.FixtureProductVariables) {
					if tc.eng {
						variables.Eng = proptools.BoolPtr(true)
					}
				}),
			)
			if tc.env != nil {
				preparers = android.GroupFixturePreparers(preparers, android.FixtureMergeEnv(tc.env))
			}
			result := preparers.RunTestWithBp(t, bp)

			for moduleName, expectedFlag := range tc.expected {
				module := result.ModuleForTests(t, moduleName, "android_common")
				d8 := module.Rule("d8")
				flags := d8.Args["d8Flags"]

				switch expectedFlag {
				case "--release":
					android.AssertStringDoesContain(t, fmt.Sprintf("expected --release in %s d8 flags", moduleName), flags, "--release")
					android.AssertStringDoesNotContain(t, fmt.Sprintf("expected no --debug in %s d8 flags", moduleName), flags, "--debug")
				case "--debug":
					android.AssertStringDoesContain(t, fmt.Sprintf("expected --debug in %s d8 flags", moduleName), flags, "--debug")
					android.AssertStringDoesNotContain(t, fmt.Sprintf("expected no --release in %s d8 flags", moduleName), flags, "--release")
				case "":
					android.AssertStringDoesNotContain(t, fmt.Sprintf("expected no --release in %s d8 flags", moduleName), flags, "--release")
					android.AssertStringDoesNotContain(t, fmt.Sprintf("expected no --debug in %s d8 flags", moduleName), flags, "--debug")
				default:
					t.Fatalf("unexpected expectedFlag: %s", expectedFlag)
				}
			}
		})
	}
}

func TestProguardFlagsInheritanceStatic(t *testing.T) {
	t.Parallel()
	result := PrepareForTestWithJavaDefaultModules.RunTestWithBp(t, `
		android_app {
			name: "app",
			static_libs: [
				"primary_android_lib",
				"primary_lib",
			],
			platform_apis: true,
		}

		java_library {
			name: "primary_lib",
			optimize: {
				proguard_flags_files: ["primary.flags"],
			},
		}

		android_library {
			name: "primary_android_lib",
			static_libs: ["secondary_lib"],
			optimize: {
				proguard_flags_files: ["primary_android.flags"],
			},
		}

		java_library {
			name: "secondary_lib",
			static_libs: ["tertiary_lib"],
			optimize: {
				proguard_flags_files: ["secondary.flags"],
			},
		}

		java_library {
			name: "tertiary_lib",
			optimize: {
				proguard_flags_files: ["tertiary.flags"],
			},
		}
	`)

	app := result.ModuleForTests(t, "app", "android_common")
	appR8 := app.Rule("r8")
	android.AssertStringDoesContain(t, "expected primary_lib's proguard flags from direct dep",
		appR8.Args["r8Flags"], "primary.flags")
	android.AssertStringDoesContain(t, "expected primary_android_lib's proguard flags from direct dep",
		appR8.Args["r8Flags"], "primary_android.flags")
	android.AssertStringDoesContain(t, "expected secondary_lib's proguard flags from inherited dep",
		appR8.Args["r8Flags"], "secondary.flags")
	android.AssertStringDoesContain(t, "expected tertiary_lib's proguard flags from inherited dep",
		appR8.Args["r8Flags"], "tertiary.flags")
}

func TestProguardFlagsInheritance(t *testing.T) {
	t.Parallel()
	directDepFlagsFileName := "direct_dep.flags"
	transitiveDepFlagsFileName := "transitive_dep.flags"

	topLevelModules := []struct {
		name       string
		definition string
	}{
		{
			name: "android_app",
			definition: `
				android_app {
					name: "app",
					static_libs: ["androidlib"], // this must be static_libs to initate dexing
					platform_apis: true,
				}
			`,
		},
		{
			name: "android_library",
			definition: `
				android_library {
					name: "app",
					static_libs: ["androidlib"], // this must be static_libs to initate dexing
					installable: true,
					optimize: {
						enabled: true,
						shrink: true,
					},
				}
			`,
		},
		{
			name: "java_library",
			definition: `
				java_library {
					name: "app",
					static_libs: ["androidlib"], // this must be static_libs to initate dexing
					srcs: ["Foo.java"],
					installable: true,
					optimize: {
						enabled: true,
						shrink: true,
					},
				}
			`,
		},
	}

	bp := `
		android_library {
			name: "androidlib",
			static_libs: ["app_dep"],
		}

		java_library {
			name: "app_dep",
			%s: ["dep"],
		}

		java_library {
			name: "dep",
			%s: ["transitive_dep"],
			optimize: {
				proguard_flags_files: ["direct_dep.flags"],
				export_proguard_flags_files: %v,
			},
		}

		java_library {
			name: "transitive_dep",
			optimize: {
				proguard_flags_files: ["transitive_dep.flags"],
				export_proguard_flags_files: %v,
			},
		}
	`

	testcases := []struct {
		name                           string
		depType                        string
		depExportsFlagsFiles           bool
		transitiveDepType              string
		transitiveDepExportsFlagsFiles bool
		expectedFlagsFiles             []string
	}{
		{
			name:                           "libs_export_libs_export",
			depType:                        "libs",
			depExportsFlagsFiles:           true,
			transitiveDepType:              "libs",
			transitiveDepExportsFlagsFiles: true,
			expectedFlagsFiles:             []string{directDepFlagsFileName, transitiveDepFlagsFileName},
		},
		{
			name:                           "static_export_libs_export",
			depType:                        "static_libs",
			depExportsFlagsFiles:           true,
			transitiveDepType:              "libs",
			transitiveDepExportsFlagsFiles: true,
			expectedFlagsFiles:             []string{directDepFlagsFileName, transitiveDepFlagsFileName},
		},
		{
			name:                           "libs_no-export_static_export",
			depType:                        "libs",
			depExportsFlagsFiles:           false,
			transitiveDepType:              "static_libs",
			transitiveDepExportsFlagsFiles: true,
			expectedFlagsFiles:             []string{transitiveDepFlagsFileName},
		},
		{
			name:                           "static_no-export_static_export",
			depType:                        "static_libs",
			depExportsFlagsFiles:           false,
			transitiveDepType:              "static_libs",
			transitiveDepExportsFlagsFiles: true,
			expectedFlagsFiles:             []string{directDepFlagsFileName, transitiveDepFlagsFileName},
		},
		{
			name:                           "libs_export_libs_no-export",
			depType:                        "libs",
			depExportsFlagsFiles:           true,
			transitiveDepType:              "libs",
			transitiveDepExportsFlagsFiles: false,
			expectedFlagsFiles:             []string{directDepFlagsFileName},
		},
		{
			name:                           "static_export_libs_no-export",
			depType:                        "static_libs",
			depExportsFlagsFiles:           true,
			transitiveDepType:              "libs",
			transitiveDepExportsFlagsFiles: false,
			expectedFlagsFiles:             []string{directDepFlagsFileName},
		},
		{
			name:                           "libs_no-export_static_no-export",
			depType:                        "libs",
			depExportsFlagsFiles:           false,
			transitiveDepType:              "static_libs",
			transitiveDepExportsFlagsFiles: false,
			expectedFlagsFiles:             []string{},
		},
		{
			name:                           "static_no-export_static_no-export",
			depType:                        "static_libs",
			depExportsFlagsFiles:           false,
			transitiveDepType:              "static_libs",
			transitiveDepExportsFlagsFiles: false,
			expectedFlagsFiles:             []string{directDepFlagsFileName, transitiveDepFlagsFileName},
		},
		{
			name:                           "libs_no-export_libs_export",
			depType:                        "libs",
			depExportsFlagsFiles:           false,
			transitiveDepType:              "libs",
			transitiveDepExportsFlagsFiles: true,
			expectedFlagsFiles:             []string{transitiveDepFlagsFileName},
		},
		{
			name:                           "static_no-export_libs_export",
			depType:                        "static_libs",
			depExportsFlagsFiles:           false,
			transitiveDepType:              "libs",
			transitiveDepExportsFlagsFiles: true,
			expectedFlagsFiles:             []string{directDepFlagsFileName, transitiveDepFlagsFileName},
		},
		{
			name:                           "libs_export_static_export",
			depType:                        "libs",
			depExportsFlagsFiles:           true,
			transitiveDepType:              "static_libs",
			transitiveDepExportsFlagsFiles: true,
			expectedFlagsFiles:             []string{directDepFlagsFileName, transitiveDepFlagsFileName},
		},
		{
			name:                           "static_export_static_export",
			depType:                        "static_libs",
			depExportsFlagsFiles:           true,
			transitiveDepType:              "static_libs",
			transitiveDepExportsFlagsFiles: true,
			expectedFlagsFiles:             []string{directDepFlagsFileName, transitiveDepFlagsFileName},
		},
		{
			name:                           "libs_no-export_libs_no-export",
			depType:                        "libs",
			depExportsFlagsFiles:           false,
			transitiveDepType:              "libs",
			transitiveDepExportsFlagsFiles: false,
			expectedFlagsFiles:             []string{},
		},
		{
			name:                           "static_no-export_libs_no-export",
			depType:                        "static_libs",
			depExportsFlagsFiles:           false,
			transitiveDepType:              "libs",
			transitiveDepExportsFlagsFiles: false,
			expectedFlagsFiles:             []string{directDepFlagsFileName},
		},
		{
			name:                           "libs_export_static_no-export",
			depType:                        "libs",
			depExportsFlagsFiles:           true,
			transitiveDepType:              "static_libs",
			transitiveDepExportsFlagsFiles: false,
			expectedFlagsFiles:             []string{directDepFlagsFileName, transitiveDepFlagsFileName},
		},
		{
			name:                           "static_export_static_no-export",
			depType:                        "static_libs",
			depExportsFlagsFiles:           true,
			transitiveDepType:              "static_libs",
			transitiveDepExportsFlagsFiles: false,
			expectedFlagsFiles:             []string{directDepFlagsFileName, transitiveDepFlagsFileName},
		},
	}

	for _, topLevelModuleDef := range topLevelModules {
		for _, tc := range testcases {
			t.Run(topLevelModuleDef.name+"-"+tc.name, func(t *testing.T) {
				t.Parallel()
				result := android.GroupFixturePreparers(
					PrepareForTestWithJavaDefaultModules,
					android.FixtureMergeMockFs(android.MockFS{
						directDepFlagsFileName:     nil,
						transitiveDepFlagsFileName: nil,
					}),
				).RunTestWithBp(t,
					topLevelModuleDef.definition+
						fmt.Sprintf(
							bp,
							tc.depType,
							tc.transitiveDepType,
							tc.depExportsFlagsFiles,
							tc.transitiveDepExportsFlagsFiles,
						),
				)
				appR8 := result.ModuleForTests(t, "app", "android_common").Rule("r8")

				shouldHaveDepFlags := android.InList(directDepFlagsFileName, tc.expectedFlagsFiles)
				if shouldHaveDepFlags {
					android.AssertStringDoesContain(t, "expected deps's proguard flags",
						appR8.Args["r8Flags"], directDepFlagsFileName)
				} else {
					android.AssertStringDoesNotContain(t, "app did not expect deps's proguard flags",
						appR8.Args["r8Flags"], directDepFlagsFileName)
				}

				shouldHaveTransitiveDepFlags := android.InList(transitiveDepFlagsFileName, tc.expectedFlagsFiles)
				if shouldHaveTransitiveDepFlags {
					android.AssertStringDoesContain(t, "expected transitive deps's proguard flags",
						appR8.Args["r8Flags"], transitiveDepFlagsFileName)
				} else {
					android.AssertStringDoesNotContain(t, "app did not expect transitive deps's proguard flags",
						appR8.Args["r8Flags"], transitiveDepFlagsFileName)
				}
			})
		}
	}
}

func TestProguardFlagsInheritanceAppImport(t *testing.T) {
	t.Parallel()
	bp := `
		android_app {
			name: "app",
			static_libs: ["aarimport"], // this must be static_libs to initate dexing
			platform_apis: true,
		}

		android_library_import {
			name: "aarimport",
			aars: ["import.aar"],
		}
	`
	result := android.GroupFixturePreparers(
		PrepareForTestWithJavaDefaultModules,
	).RunTestWithBp(t, bp)

	appR8 := result.ModuleForTests(t, "app", "android_common").Rule("r8")
	android.AssertStringDoesContain(t, "expected aarimports's proguard flags",
		appR8.Args["r8Flags"], "proguard.txt")
}

func TestR8FlagsArtProfile(t *testing.T) {
	t.Parallel()
	result := PrepareForTestWithJavaDefaultModules.RunTestWithBp(t, `
		android_app {
			name: "app",
			srcs: ["foo.java"],
			platform_apis: true,
			dex_preopt: {
				profile_guided: true,
				profile: "profile.txt.prof",
				enable_profile_rewriting: true,
			},
		}
	`)

	app := result.ModuleForTests(t, "app", "android_common")
	appR8 := app.Rule("r8")
	android.AssertStringDoesContain(t, "expected --art-profile in app r8 flags",
		appR8.Args["r8Flags"], "--art-profile")

	appDexpreopt := app.Rule("dexpreopt")
	android.AssertStringDoesContain(t,
		"expected --art-profile output to be used to create .prof binary",
		appDexpreopt.RuleParams.Command,
		"--create-profile-from=out/soong/.intermediates/app/android_common/profile.prof.txt --output-profile-type=app",
	)
}

// This test checks that users explicitly set `enable_profile_rewriting` to true when the following are true
// 1. optimize or obfuscate is enabled AND
// 2. dex_preopt.profile_guided is enabled
//
// The rewritten profile should be used since the dex signatures in the checked-in profile will not match the optimized binary.
func TestEnableProfileRewritingIsRequiredForOptimizedApps(t *testing.T) {
	t.Parallel()
	testJavaError(t,
		"Enable_profile_rewriting must be true when profile_guided dexpreopt and R8 optimization/obfuscation is turned on",
		`
android_app {
	name: "app",
	srcs: ["foo.java"],
	platform_apis: true,
	dex_preopt: {
		profile_guided: true,
		profile: "profile.txt.prof",
		// enable_profile_rewriting is not set, this is an error
	},
	optimize: {
		optimize: true,
	}
}`)
}

func TestDebugReleaseFlags(t *testing.T) {
	t.Parallel()
	bp := `
		android_app {
			name: "app",
			srcs: ["foo.java"],
			platform_apis: true,
			optimize: {
				enabled: %s,
			},
			dxflags: ["%s"]
		}
	`

	testcases := []struct {
		name          string
		envVar        string
		isEng         bool
		useD8         bool
		dxFlags       string
		expectedFlags string
	}{
		{
			name:          "app_no_optimize_dx",
			envVar:        "NO_OPTIMIZE_DX",
			expectedFlags: "--debug",
		},
		{
			name:    "app_release_no_optimize_dx",
			envVar:  "NO_OPTIMIZE_DX",
			dxFlags: "--release",
			// Global env vars override explicit dxflags.
			expectedFlags: "--debug",
		},
		{
			name:          "app_generate_dex_debug",
			envVar:        "GENERATE_DEX_DEBUG",
			expectedFlags: "--debug",
		},
		{
			name:    "app_release_generate_dex_debug",
			envVar:  "GENERATE_DEX_DEBUG",
			dxFlags: "--release",
			// Global env vars override explicit dxflags.
			expectedFlags: "--debug",
		},
		{
			name:          "app_eng",
			useD8:         true,
			isEng:         true,
			expectedFlags: "--debug",
		},
		{
			name:    "app_release_eng",
			isEng:   true,
			useD8:   true,
			dxFlags: "--release",
			// Eng mode does *not* override explicit dxflags.
			expectedFlags: "--release",
		},
		{
			name:  "app_d8",
			useD8: true,
			// D8 usage w/ apps should explicitly enable --release mode.
			expectedFlags: "--release",
		},
		{
			name:    "app_d8_debug",
			useD8:   true,
			dxFlags: "--debug",
			// D8 usage w/ apps respects overriding dxFlags.
			expectedFlags: "--debug",
		},
	}

	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fixturePreparer := PrepareForTestWithJavaDefaultModules
			fixturePreparer = android.GroupFixturePreparers(
				fixturePreparer,
				android.FixtureModifyProductVariables(
					func(variables android.FixtureProductVariables) {
						variables.Eng = proptools.BoolPtr(tc.isEng)
					},
				),
			)
			if tc.envVar != "" {
				fixturePreparer = android.GroupFixturePreparers(
					fixturePreparer,
					android.FixtureMergeEnv(map[string]string{
						tc.envVar: "true",
					}),
				)
			}
			result := fixturePreparer.RunTestWithBp(t, fmt.Sprintf(bp, strconv.FormatBool(!tc.useD8), tc.dxFlags))

			dexRuleKey := "r8"
			if tc.useD8 {
				dexRuleKey = "d8"
			}
			dexFlagsKey := dexRuleKey + "Flags"
			appDex := result.ModuleForTests(t, "app", "android_common").Rule(dexRuleKey)
			android.AssertStringDoesContain(t, "expected flag in dex flags",
				appDex.Args[dexFlagsKey], tc.expectedFlags)

			var unexpectedFlags string
			if tc.expectedFlags == "--debug" {
				unexpectedFlags = "--release"
			} else if tc.expectedFlags == "--release" {
				unexpectedFlags = "--debug"
			}
			if unexpectedFlags != "" {
				android.AssertStringDoesNotContain(t, "unexpected flag in dex flags",
					appDex.Args[dexFlagsKey], unexpectedFlags)
			}
		})
	}
}

func TestTraceReferences(t *testing.T) {
	t.Parallel()
	bp := `
		android_app {
			name: "app",
			libs: ["lib.impl"],
			srcs: ["foo.java"],
			platform_apis: true,
		}

		java_library {
			name: "lib",
			optimize: {
				enabled: true,
				trace_references_from: ["app"],
			},
			srcs: ["bar.java"],
			static_libs: ["lib.impl"],
			installable: true,
		}

		java_library {
			name: "lib.impl",
			srcs: ["baz.java"],
		}
	`
	result := android.GroupFixturePreparers(
		PrepareForTestWithJavaDefaultModules,
	).RunTestWithBp(t, bp)

	appJar := result.ModuleForTests(t, "app", "android_common").Output("combined/app.jar").Output
	libJar := result.ModuleForTests(t, "lib", "android_common").Output("combined/lib.jar").Output
	libTraceRefs := result.ModuleForTests(t, "lib", "android_common").Rule("traceReferences")
	libR8 := result.ModuleForTests(t, "lib", "android_common").Rule("r8")

	android.AssertStringDoesContain(t, "expected trace reference source from app jar",
		libTraceRefs.Args["sources"], "--source "+appJar.String())
	android.AssertStringEquals(t, "expected trace reference target into lib jar",
		libJar.String(), libTraceRefs.Input.String())
	android.AssertStringDoesContain(t, "expected trace reference proguard flags in lib r8 flags",
		libR8.Args["r8Flags"], "trace_references.flags")
}

type testBuildProguardZipsModule struct {
	android.ModuleBase
}

func (t *testBuildProguardZipsModule) DepsMutator(ctx android.BottomUpMutatorContext) {
	ctx.AddDependency(ctx.Module(), nil, "app")
	ctx.AddHostToolDependencies("merge_zips", "soong_zip", "symbols_map")
}

func (t *testBuildProguardZipsModule) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	var modules []android.ModuleProxy
	ctx.VisitDirectDepsProxy(func(m android.ModuleProxy) {
		modules = append(modules, m)
	})
	// Manually add duplicates for testing.
	modules = append(modules, modules...)
	BuildProguardZips(ctx, modules)
}

func TestBuildProguardZipsDeduplication(t *testing.T) {
	t.Parallel()
	result := android.GroupFixturePreparers(
		PrepareForTestWithJavaDefaultModules,
		android.FixtureRegisterWithContext(func(ctx android.RegistrationContext) {
			ctx.RegisterModuleType("build_proguard_zips_test", func() android.Module {
				m := &testBuildProguardZipsModule{}
				android.InitAndroidArchModule(m, android.DeviceSupported, android.MultilibCommon)
				return m
			})
		}),
	).RunTestWithBp(t, `
		android_app {
			name: "app",
			srcs: ["foo.java"],
			platform_apis: true,
			optimize: {
				enabled: true,
			},
		}

		build_proguard_zips_test {
			name: "test",
		}
	`)

	command := result.ModuleForTests(t, "test", "android_common").Rule("proguard_dict_zip").RuleParams.Command
	dictionaryFakePath := "out/target/common/obj/APPS/app_intermediates/proguard_dictionary"

	if count := strings.Count(command, dictionaryFakePath); count != 1 {
		t.Errorf("Expected dictionary path %q to appear exactly once in command, but found %d times. Command: %q", dictionaryFakePath, count, command)
	}
}

func TestSdkDepProguardFlags(t *testing.T) {
	t.Parallel()
	result := PrepareForTestWithJavaDefaultModules.RunTestWithBp(t, `
		android_app {
			name: "platform_app",
			srcs: ["foo.java"],
			platform_apis: true,
			optimize: {
				enabled: true,
				shrink: true,
			},
		}

		android_app {
			name: "stable_app",
			srcs: ["foo.java"],
			sdk_version: "current",
			optimize: {
				enabled: true,
				shrink: true,
			},
		}

		android_library {
			name: "platform_lib",
			srcs: ["foo.java"],
			installable: true,
			platform_apis: true,
			optimize: {
				enabled: true,
				shrink: true,
				protect_api_surface: false,
			},
		}

		android_library {
			name: "platform_bcp_lib",
			srcs: ["foo.java"],
			installable: true,
			platform_apis: true,
			optimize: {
				enabled: true,
				shrink: true,
				protect_api_surface: true,
			},
		}
	`)

	platformApp := result.ModuleForTests(t, "platform_app", "android_common")
	stableApp := result.ModuleForTests(t, "stable_app", "android_common")
	platformLib := result.ModuleForTests(t, "platform_lib", "android_common")
	platformBcpLib := result.ModuleForTests(t, "platform_bcp_lib", "android_common")

	platformR8 := platformApp.Rule("r8")
	android.AssertStringDoesContain(t, "expected framework-private-proguard flags in platform_app r8 flags",
		platformR8.Args["r8Flags"], "framework-private.flags")

	stableAppR8 := stableApp.Rule("r8")
	android.AssertStringDoesNotContain(t, "expected no framework-private-proguard flags in stable_app r8 flags",
		stableAppR8.Args["r8Flags"], "framework-private.flags")

	platformLibR8 := platformLib.Rule("r8")
	android.AssertStringDoesContain(t, "expected framework-private-proguard flags in platform_lib r8 flags",
		platformLibR8.Args["r8Flags"], "framework-private.flags")

	platformBcpLibR8 := platformBcpLib.Rule("r8")
	android.AssertStringDoesNotContain(t, "expected no framework-private-proguard flags in platform_bcp_lib r8 flags",
		platformBcpLibR8.Args["r8Flags"], "framework-private.flags")
}

type testCheckOptimizationRequirementsModule struct {
	android.ModuleBase
}

func (t *testCheckOptimizationRequirementsModule) DepsMutator(ctx android.BottomUpMutatorContext) {
	if ctx.OtherModuleExists("app_no_optimize") {
		ctx.AddDependency(ctx.Module(), nil, "app_no_optimize")
	}
	if ctx.OtherModuleExists("app_optimize") {
		ctx.AddDependency(ctx.Module(), nil, "app_optimize")
	}
	if ctx.OtherModuleExists("app") {
		ctx.AddDependency(ctx.Module(), nil, "app")
	}
	if ctx.OtherModuleExists("app_no_optimize_in_product") {
		ctx.AddDependency(ctx.Module(), nil, "app_no_optimize_in_product")
	}
	if ctx.OtherModuleExists("app_no_optimize_not_in_product") {
		ctx.AddDependency(ctx.Module(), nil, "app_no_optimize_not_in_product")
	}
	if ctx.OtherModuleExists("CredentialManager") {
		ctx.AddDependency(ctx.Module(), nil, "CredentialManager")
	}
}

func (t *testCheckOptimizationRequirementsModule) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	var modules []android.ModuleProxy
	ctx.VisitDirectDepsProxy(func(m android.ModuleProxy) {
		modules = append(modules, m)
	})
	CheckOptimizationRequirements(ctx, modules)
}

func TestRequiredDownstreamOptimization(t *testing.T) {
	t.Parallel()

	preparer := android.GroupFixturePreparers(
		PrepareForTestWithJavaDefaultModules,
		android.FixtureRegisterWithContext(func(ctx android.RegistrationContext) {
			ctx.RegisterModuleType("check_optimization_requirements_test", func() android.Module {
				m := &testCheckOptimizationRequirementsModule{}
				android.InitAndroidArchModule(m, android.DeviceSupported, android.MultilibCommon)
				return m
			})
		}),
	)

	baseBp := `
		java_library {
			name: "lib_with_requirement",
			srcs: ["foo.java"],
			required_downstream_optimization: {
				enabled: true,
			},
		}
		check_optimization_requirements_test {
			name: "test",
		}
	`

	t.Run("Requirements failed", func(t *testing.T) {
		errorHandler := android.FixtureExpectsAtLeastOneErrorMatchingPattern(
			"Module 'app_no_optimize' should set `optimize: { enabled: true }`.")

		preparer.ExtendWithErrorHandler(errorHandler).RunTestWithBp(t, baseBp+`
			android_app {
				name: "app_no_optimize",
				srcs: ["foo.java"],
				static_libs: ["lib_with_requirement"],
				optimize: {
					enabled: false,
				},
				platform_apis: true,
			}
		`)
	})

	t.Run("Requirements satisfied", func(t *testing.T) {
		preparer.RunTestWithBp(t, baseBp+`
			android_app {
				name: "app_optimize",
				srcs: ["foo.java"],
				static_libs: ["lib_with_requirement"],
				optimize: {
					enabled: true,
				},
				platform_apis: true,
			}
		`)
	})

	t.Run("Requirements inherited", func(t *testing.T) {
		errorHandler := android.FixtureExpectsAtLeastOneErrorMatchingPattern(
			"Module 'app_no_optimize' should set `optimize: { enabled: true }`.")

		preparer.ExtendWithErrorHandler(errorHandler).RunTestWithBp(t, baseBp+`
			java_library {
				name: "intermediate_lib",
				srcs: ["foo.java"],
				static_libs: ["lib_with_requirement"],
			}

			android_app {
				name: "app_no_optimize",
				srcs: ["foo.java"],
				static_libs: ["intermediate_lib"],
				optimize: {
					enabled: false,
				},
				platform_apis: true,
			}
		`)
	})

	t.Run("Requirements not applied to tests", func(t *testing.T) {
		preparer.RunTestWithBp(t, baseBp+`
			android_test_helper_app {
				name: "app_test",
				srcs: ["foo.java"],
				static_libs: ["lib_with_requirement"],
				optimize: {
					enabled: false,
				},
				platform_apis: true,
			}
		`)
	})

	t.Run("Multiple requirements grouped", func(t *testing.T) {
		errorHandler := android.FixtureExpectsAtLeastOneErrorMatchingPattern(
			"Module 'app_no_optimize' should set `optimize: { enabled: true, optimize: true }`.")

		preparer.ExtendWithErrorHandler(errorHandler).RunTestWithBp(t, `
			java_library {
				name: "lib_with_req1",
				srcs: ["foo.java"],
				required_downstream_optimization: {
					enabled: true,
				},
			}
			java_library {
				name: "lib_with_req2",
				srcs: ["foo.java"],
				required_downstream_optimization: {
					optimize: true,
				},
			}
			android_app {
				name: "app_no_optimize",
				srcs: ["foo.java"],
				static_libs: ["lib_with_req1", "lib_with_req2"],
				optimize: {
					enabled: false,
					optimize: false,
				},
				platform_apis: true,
			}
			check_optimization_requirements_test {
				name: "test",
			}
		`)
	})

	t.Run("Requirements propagate from android_library_import to downstream static libs", func(t *testing.T) {
		errorHandler := android.FixtureExpectsAtLeastOneErrorMatchingPattern(
			"Module 'app_no_optimize' should set `optimize: { enabled: true }`")

		preparer.ExtendWithErrorHandler(errorHandler).RunTestWithBp(t, `
			android_library_import {
				name: "aar_with_requirement",
				aars: ["aar.aar"],
				required_downstream_optimization: {
					enabled: true,
				},
			}
			java_library {
				name: "intermediate_lib",
				srcs: ["foo.java"],
				static_libs: ["aar_with_requirement"],
			}
			android_app {
				name: "app_no_optimize",
				srcs: ["foo.java"],
				static_libs: ["intermediate_lib"],
				optimize: {
					enabled: false,
				},
				platform_apis: true,
			}
			check_optimization_requirements_test {
				name: "test",
			}
		`)
	})

	t.Run("Requirements do not propagate across libs", func(t *testing.T) {
		preparer.RunTestWithBp(t, baseBp+`
			android_app {
				name: "app_no_optimize",
				srcs: ["foo.java"],
				libs: ["lib_with_requirement"],
				optimize: {
					enabled: false,
				},
				platform_apis: true,
			}
		`)
	})

	t.Run("Exempt modules do not trigger enforcement", func(t *testing.T) {
		preparer.RunTestWithBp(t, baseBp+`
			android_app {
				name: "CredentialManager",
				srcs: ["foo.java"],
				static_libs: ["lib_with_requirement"],
				optimize: {
					enabled: false,
				},
				platform_apis: true,
			}
		`)
	})

	t.Run("All modules exempted when DISABLE_JAVA_OPTIMIZE_REQUIREMENTS is true", func(t *testing.T) {
		android.GroupFixturePreparers(
			preparer,
			android.FixtureMergeEnv(map[string]string{
				"DISABLE_JAVA_OPTIMIZE_REQUIREMENTS": "true",
			}),
		).RunTestWithBp(t, baseBp+`
			android_app {
				name: "app_no_optimize",
				srcs: ["foo.java"],
				static_libs: ["lib_with_requirement"],
				optimize: {
					enabled: false,
				},
				platform_apis: true,
			}
		`)
	})
}

func TestProfileValidationOptimized(t *testing.T) {
	t.Parallel()
	result := android.GroupFixturePreparers(
		PrepareForTestWithJavaDefaultModules,
		android.FixtureMergeMockFs(android.MockFS{
			"profile.txt.prof": nil,
		}),
	).RunTestWithBp(t, `
		android_app {
			name: "foo",
			srcs: ["a.java"],
			platform_apis: true,
			optimize: {
				enabled: true,
				optimize: true,
			},
			dex_preopt: {
				profile_guided: true,
				profile: "profile.txt.prof",
				enable_profile_rewriting: true,
			},
		}
	`)

	foo := result.ModuleForTests(t, "foo", "android_common")

	// Check that foo has the check_profile_symbols rule
	rule := foo.Rule("check_profile_symbols")

	// The input to the check_profile_symbols rule should be the unoptimized DEX jar:
	// out/soong/.intermediates/foo/android_common/dex_unoptimized_aligned/foo_unoptimized.jar
	unoptimizedJar := foo.Output("dex_unoptimized_aligned/foo_unoptimized.jar").Output
	foundInput := false
	for _, input := range rule.Implicits {
		if strings.HasSuffix(input.String(), unoptimizedJar.String()) {
			foundInput = true
			break
		}
	}
	if !foundInput {
		t.Errorf("Expected check_profile_symbols rule to have foo_unoptimized.jar as input, but it didn't. Implicits: %v", rule.Implicits)
	}

	// Check that the validation is attached to the DEX jar
	outputBuildParams := foo.Output("dex/foo.jar").BuildParams
	if len(outputBuildParams.Validations) == 0 {
		t.Errorf("Expected validation rules on dex/foo.jar, but none were found")
	}
	foundValidation := false
	for _, val := range outputBuildParams.Validations {
		if strings.HasSuffix(val.String(), "profile_check.stamp") {
			foundValidation = true
			break
		}
	}
	if !foundValidation {
		t.Errorf("Expected validation to include profile_check.stamp, but got %v", outputBuildParams.Validations)
	}
}

func TestProfileValidationUnoptimized(t *testing.T) {
	t.Parallel()
	result := android.GroupFixturePreparers(
		PrepareForTestWithJavaDefaultModules,
		android.FixtureMergeMockFs(android.MockFS{
			"profile.txt.prof": nil,
		}),
	).RunTestWithBp(t, `
		android_app {
			name: "foo",
			srcs: ["a.java"],
			platform_apis: true,
			optimize: {
				enabled: false,
			},
			dex_preopt: {
				profile_guided: true,
				profile: "profile.txt.prof",
				enable_profile_rewriting: true,
			},
		}
	`)

	foo := result.ModuleForTests(t, "foo", "android_common")

	// Check that foo has the check_profile_symbols rule
	rule := foo.Rule("check_profile_symbols")

	// The input to the check_profile_symbols rule should be the main DEX jar
	// It should NOT contain "foo_unoptimized.jar".
	foundUnoptimized := false
	for _, input := range rule.Implicits {
		if strings.HasSuffix(input.String(), "foo_unoptimized.jar") {
			foundUnoptimized = true
			break
		}
	}
	if foundUnoptimized {
		t.Errorf("Expected check_profile_symbols rule to NOT have foo_unoptimized.jar as input, but it did. Implicits: %v", rule.Implicits)
	}

	if len(rule.Implicits) == 0 {
		t.Errorf("Expected check_profile_symbols rule to have implicits, but it had none")
	}

	// Check that the validation is attached to the DEX jar
	outputBuildParams := foo.Output("dex/foo.jar").BuildParams
	if len(outputBuildParams.Validations) == 0 {
		t.Errorf("Expected validation rules on dex/foo.jar, but none were found")
	}
	foundValidation := false
	for _, val := range outputBuildParams.Validations {
		if strings.HasSuffix(val.String(), "profile_check.stamp") {
			foundValidation = true
			break
		}
	}
	if !foundValidation {
		t.Errorf("Expected validation to include profile_check.stamp, but got %v", outputBuildParams.Validations)
	}
}
