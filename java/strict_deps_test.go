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

// Tests for strict dependencies enforcement in Java modules.
package java

import (
	"android/soong/android"
	"testing"
)

func TestStrictDeps_Levels(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		value string
	}{
		{name: "warn", value: "warn"},
		{name: "error", value: "error"},
		{name: "off", value: "off"},
		{name: "omitted", value: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var strictDepsStr string
			if tc.value != "" {
				strictDepsStr = `strict_deps: "` + tc.value + `",`
			}
			strictDepsEnabled := tc.value == "warn" || tc.value == "error"

			result := android.GroupFixturePreparers(
				prepareForJavaTest,
			).RunTestWithBp(t, `
				java_library {
					name: "foo_java",
					srcs: ["foo.java"],
					`+strictDepsStr+`
				}

				java_library {
					name: "foo_kt",
					srcs: ["foo.kt"],
					`+strictDepsStr+`
				}

				java_plugin {
					name: "soong_java_strict_deps_plugin",
					srcs: ["soong_java_strict_deps_plugin.java"],
				}

				kotlin_plugin {
					name: "soong_kotlin_strict_deps_plugin",
					srcs: ["soong_kotlin_strict_deps_plugin.java"],
				}
			`)

			fooJavaRule := result.ModuleForTests(t, "foo_java", "android_common").Rule("javac")
			fooKtRule := result.ModuleForTests(t, "foo_kt", "android_common").Rule("kotlinc")

			if strictDepsEnabled {
				android.AssertStringDoesContain(t, "foo_java javac flags", fooJavaRule.Args["javacFlags"], "-Xplugin:\"JavaStrictDeps")
				android.AssertStringDoesContain(t, "foo_kt kotlinc flags", fooKtRule.Args["kotlincFlags"], "-Xplugin=")
				android.AssertStringDoesContain(t, "foo_kt kotlinc flags contains plugin name", fooKtRule.Args["kotlincFlags"], "soong_kotlin_strict_deps_plugin")
			} else {
				android.AssertStringDoesNotContain(t, "foo_java javac flags", fooJavaRule.Args["javacFlags"], "-Xplugin:\"JavaStrictDeps")
				android.AssertStringDoesNotContain(t, "foo_kt kotlinc flags", fooKtRule.Args["kotlincFlags"], "-Xplugin=")
			}
		})
	}
}

func TestStrictDeps_DirectVsTransitive(t *testing.T) {
	t.Parallel()

	result := android.GroupFixturePreparers(
		prepareForJavaTest,
	).RunTestWithBp(t, `
		java_library {
			name: "foo_java",
			srcs: ["foo.java"],
			libs: ["lib_direct"],
			strict_deps: "error",
		}

		java_library {
			name: "foo_kt",
			srcs: ["foo.kt"],
			libs: ["lib_direct"],
			strict_deps: "error",
		}

		java_library {
			name: "lib_direct",
			srcs: ["lib_direct.java"],
			static_libs: ["lib_transitive"],
		}

		java_library {
			name: "lib_transitive",
			srcs: ["lib_transitive.java"],
		}

		java_plugin {
			name: "soong_java_strict_deps_plugin",
			srcs: ["soong_java_strict_deps_plugin.java"],
		}

		kotlin_plugin {
			name: "soong_kotlin_strict_deps_plugin",
			srcs: ["soong_kotlin_strict_deps_plugin.java"],
		}
	`)

	// Java verification
	fooJavaRule := result.ModuleForTests(t, "foo_java", "android_common").Rule("javac")
	fooRspPath := result.ModuleForTests(t, "foo_java", "android_common").Output("javac/strict_deps.rsp").Output.String()
	exemptionsPath := result.ModuleForTests(t, "foo_java", "android_common").Output("javac/strict_deps.exemptions.rsp").Output.String()

	expectedPluginFlag := "-Xplugin:\"JavaStrictDeps rsp=" + fooRspPath + " level=error exemptions=" + exemptionsPath + "\""
	android.AssertStringDoesContain(t, "foo_java javac flags", fooJavaRule.Args["javacFlags"], expectedPluginFlag)

	fooJavaRsp := android.ContentFromFileRuleForTests(t, result.TestContext, result.ModuleForTests(t, "foo_java", "android_common").Output("javac/strict_deps.rsp"))
	android.AssertStringDoesContain(t, "foo_java rsp file contents include lib_direct", fooJavaRsp, "lib_direct.jar")
	android.AssertStringDoesNotContain(t, "foo_java rsp file contents EXCLUDE lib_transitive", fooJavaRsp, "lib_transitive.jar")

	// Kotlin verification
	fooKtRule := result.ModuleForTests(t, "foo_kt", "android_common").Rule("kotlinc")
	fooKtRspPath := result.ModuleForTests(t, "foo_kt", "android_common").Output("strict_deps.rsp").Output.String()

	android.AssertStringDoesContain(t, "foo_kt kotlinc flags (-Xplugin)", fooKtRule.Args["kotlincFlags"], "-Xplugin=")
	android.AssertStringDoesContain(t, "foo_kt kotlinc flags (-P rsp)", fooKtRule.Args["kotlincFlags"], "-P plugin:com.android.strictdeps:rsp="+fooKtRspPath)

	fooKtRsp := android.ContentFromFileRuleForTests(t, result.TestContext, result.ModuleForTests(t, "foo_kt", "android_common").Output("strict_deps.rsp"))
	android.AssertStringDoesContain(t, "foo_kt rsp file contents include lib_direct", fooKtRsp, "lib_direct.jar")
	android.AssertStringDoesNotContain(t, "foo_kt rsp file contents EXCLUDE lib_transitive", fooKtRsp, "lib_transitive.jar")
}

func TestStrictDeps_Sharded(t *testing.T) {
	t.Parallel()

	result := android.GroupFixturePreparers(
		prepareForJavaTest,
	).RunTestWithBp(t, `
		java_library {
			name: "foo_sharded",
			srcs: ["foo_sharded_a.java", "foo_sharded_b.java"],
			libs: ["bar"],
			javac_shard_size: 1,
			strict_deps: "error",
		}

		java_library {
			name: "bar",
			srcs: ["bar.java"],
		}

		java_plugin {
			name: "soong_java_strict_deps_plugin",
			srcs: ["soong_java_strict_deps_plugin.java"],
		}

		kotlin_plugin {
			name: "soong_kotlin_strict_deps_plugin",
			srcs: ["soong_kotlin_strict_deps_plugin.java"],
		}
	`)

	fooRule := result.ModuleForTests(t, "foo_sharded", "android_common").Rule("javac")
	fooRspPath := result.ModuleForTests(t, "foo_sharded", "android_common").Output("javac/shard0/strict_deps.rsp").Output.String()
	exemptionsPath := result.ModuleForTests(t, "foo_sharded", "android_common").Output("javac/shard0/strict_deps.exemptions.rsp").Output.String()

	expectedPluginFlag := "-Xplugin:\"JavaStrictDeps rsp=" + fooRspPath + " level=error exemptions=" + exemptionsPath + "\""
	android.AssertStringDoesContain(t, "foo_sharded javac flags", fooRule.Args["javacFlags"], expectedPluginFlag)
}

func TestStrictDeps_AutomaticPluginInjection(t *testing.T) {
	t.Parallel()

	result := android.GroupFixturePreparers(
		prepareForJavaTest,
	).RunTestWithBp(t, `
		java_library {
			name: "foo_java",
			srcs: ["foo.java"],
			strict_deps: "error",
		}

		java_library {
			name: "foo_kt",
			srcs: ["foo.kt"],
			strict_deps: "error",
		}

		java_plugin {
			name: "soong_java_strict_deps_plugin",
			srcs: ["soong_java_strict_deps_plugin.java"],
		}

		kotlin_plugin {
			name: "soong_kotlin_strict_deps_plugin",
			srcs: ["soong_kotlin_strict_deps_plugin.java"],
		}
	`)

	for _, moduleName := range []string{"foo_java", "foo_kt"} {
		module := result.ModuleForTests(t, moduleName, "android_common").Module()

		hasPlugin := false
		hasKotlinPlugin := false
		result.VisitDirectDeps(module, func(dep android.Module) {
			name := result.ModuleName(dep)
			if name == "soong_java_strict_deps_plugin" {
				hasPlugin = true
			}
			if name == "soong_kotlin_strict_deps_plugin" {
				hasKotlinPlugin = true
			}
		})
		android.AssertBoolEquals(t, moduleName+" soong_java_strict_deps_plugin dependency", true, hasPlugin)
		android.AssertBoolEquals(t, moduleName+" soong_kotlin_strict_deps_plugin dependency", true, hasKotlinPlugin)
	}
}

func TestStrictDeps_AutoProcessorsExemption(t *testing.T) {
	t.Parallel()

	result := android.GroupFixturePreparers(
		prepareForJavaTest,
	).RunTestWithBp(t, `
		java_library {
			name: "foo_java",
			srcs: ["foo.java"],
			plugins: ["foo_processor"],
			strict_deps: "error",
		}

		java_library {
			name: "foo_kt",
			srcs: ["foo.kt"],
			plugins: ["foo_processor"],
			strict_deps: "error",
		}

		java_plugin {
			name: "foo_processor",
			srcs: ["foo_processor.java"],
			processor_class: "com.example.FooProcessor",
		}

		java_plugin {
			name: "soong_java_strict_deps_plugin",
			srcs: ["soong_java_strict_deps_plugin.java"],
		}

		kotlin_plugin {
			name: "soong_kotlin_strict_deps_plugin",
			srcs: ["soong_kotlin_strict_deps_plugin.java"],
		}
	`)

	fooIncRule := result.ModuleForTests(t, "foo_java", "android_common").Rule("javac")
	android.AssertStringDoesContain(t, "foo_java javac flags", fooIncRule.Args["javacFlags"], "-Xplugin:\"JavaStrictDeps")

	fooIncExemptionsRsp := android.ContentFromFileRuleForTests(t, result.TestContext, result.ModuleForTests(t, "foo_java", "android_common").Output("javac/strict_deps.exemptions.rsp"))
	android.AssertStringDoesContain(t, "foo_java exemptions include FooProcessor", fooIncExemptionsRsp, "com.example.FooProcessor")

	fooKtRule := result.ModuleForTests(t, "foo_kt", "android_common").Rule("kotlinc")
	android.AssertStringDoesContain(t, "foo_kt kotlinc flags for exemptions", fooKtRule.Args["kotlincFlags"], "-P plugin:com.android.strictdeps:exempt=")

	fooKtExemptionsRsp := android.ContentFromFileRuleForTests(t, result.TestContext, result.ModuleForTests(t, "foo_kt", "android_common").Output("strict_deps.exemptions.rsp"))
	android.AssertStringDoesContain(t, "foo_kt exemptions include FooProcessor", fooKtExemptionsRsp, "com.example.FooProcessor")
}

func TestStrictDeps_FrameworkJar(t *testing.T) {
	t.Parallel()

	result := android.GroupFixturePreparers(
		prepareForJavaTest,
	).RunTestWithBp(t, `
		java_library {
			name: "foo_java",
			srcs: ["foo.java"],
			strict_deps: "error",
		}

		java_plugin {
			name: "soong_java_strict_deps_plugin",
			srcs: ["soong_java_strict_deps_plugin.java"],
		}

		kotlin_plugin {
			name: "soong_kotlin_strict_deps_plugin",
			srcs: ["soong_kotlin_strict_deps_plugin.java"],
		}
	`)

	fooRule := result.ModuleForTests(t, "foo_java", "android_common").Output("javac/strict_deps.rsp")
	fooRsp := android.ContentFromFileRuleForTests(t, result.TestContext, fooRule)

	// Verify that framework.jar is added to the strict_deps.rsp file
	android.AssertStringDoesContain(t, "foo_java rsp file contains framework.jar", fooRsp, "framework.jar")
}

func TestStrictDepsLocalRJar(t *testing.T) {
	t.Parallel()

	result := android.GroupFixturePreparers(
		prepareForJavaTest,
	).RunTestWithBp(t, `
		android_library {
			name: "lib_transitive",
			srcs: ["lib_transitive.java"],
			manifest: "AndroidManifest.xml",
		}

		android_library {
			name: "lib_direct",
			srcs: ["lib_direct.java"],
			libs: ["lib_transitive"],
			manifest: "AndroidManifest.xml",
		}

		android_library {
			name: "foo",
			srcs: ["foo.java"],
			libs: ["lib_direct"],
			manifest: "AndroidManifest.xml",
			strict_deps: "error",
		}

		java_plugin {
			name: "soong_java_strict_deps_plugin",
			srcs: ["soong_java_strict_deps_plugin.java"],
		}

		kotlin_plugin {
			name: "soong_kotlin_strict_deps_plugin",
			srcs: ["soong_kotlin_strict_deps_plugin.java"],
		}
	`)

	fooRsp := android.ContentFromFileRuleForTests(t, result.TestContext, result.ModuleForTests(t, "foo", "android_common").Output("javac/strict_deps.rsp"))

	fooRJarPath := "foo/android_common/busybox/R.jar"
	libDirectRJarPath := "lib_direct/android_common/busybox/R.jar"
	libTransitiveRJarPath := "lib_transitive/android_common/busybox/R.jar"

	// Verify that foo's own R.jar is in foo's strict_deps.rsp
	android.AssertStringDoesContain(t, "foo strict_deps.rsp contains its own R.jar", fooRsp, fooRJarPath)

	// Verify that lib_direct's R.jar is in foo's strict_deps.rsp
	android.AssertStringDoesContain(t, "foo strict_deps.rsp contains lib_direct R.jar", fooRsp, libDirectRJarPath)

	// Verify that lib_transitive's R.jar is NOT in foo's strict_deps.rsp
	android.AssertStringDoesNotContain(t, "foo strict_deps.rsp EXCLUDES lib_transitive R.jar", fooRsp, libTransitiveRJarPath)
}

func TestStrictDepsWrapper(t *testing.T) {
	t.Parallel()

	result := android.GroupFixturePreparers(
		prepareForJavaTest,
	).RunTestWithBp(t, `
		java_library {
			name: "foo",
			srcs: ["foo.java"],
			libs: ["bar_wrapper"],
			strict_deps: "error",
		}

		java_library {
			name: "foo_kotlin",
			srcs: ["foo.kt"],
			libs: ["bar_wrapper"],
			strict_deps: "error",
		}

		java_library {
			name: "bar_wrapper",
			libs: ["bar"],
		}

		java_library {
			name: "bar",
			srcs: ["bar.java"],
			static_libs: ["baz"],
		}

		java_library {
			name: "baz",
			srcs: ["baz.java"],
		}

		java_plugin {
			name: "soong_java_strict_deps_plugin",
			srcs: ["soong_java_strict_deps_plugin.java"],
		}

		kotlin_plugin {
			name: "soong_kotlin_strict_deps_plugin",
			srcs: ["soong_kotlin_strict_deps_plugin.java"],
		}
	`)

	fooIncRule := result.ModuleForTests(t, "foo", "android_common").Rule("javac")
	fooIncRspPath := result.ModuleForTests(t, "foo", "android_common").Output("javac/strict_deps.rsp").Output.String()
	exemptionsPathInc := result.ModuleForTests(t, "foo", "android_common").Output("javac/strict_deps.exemptions.rsp").Output.String()
	expectedPluginFlagInc := "-Xplugin:\"JavaStrictDeps rsp=" + fooIncRspPath + " level=error exemptions=" + exemptionsPathInc + "\""
	android.AssertStringDoesContain(t, "foo javac flags for wrapper test", fooIncRule.Args["javacFlags"], expectedPluginFlagInc)

	fooKotlinRule := result.ModuleForTests(t, "foo_kotlin", "android_common").Rule("kotlinc")
	android.AssertStringDoesContain(t, "foo_kotlin kotlinc flags (-Xplugin) for wrapper test", fooKotlinRule.Args["kotlincFlags"], "-Xplugin=")
	android.AssertStringDoesContain(t, "foo_kotlin kotlinc flags contains plugin name for wrapper test", fooKotlinRule.Args["kotlincFlags"], "soong_kotlin_strict_deps_plugin")
}

func TestStrictDeps_FileSdk(t *testing.T) {
	t.Parallel()

	result := android.GroupFixturePreparers(
		prepareForJavaTest,
		android.FixtureAddTextFile("prebuilts/sdk/14/public/android.jar", ""),
		android.FixtureAddTextFile("prebuilts/sdk/14/public/framework.aidl", ""),
	).RunTestWithBp(t, `
		java_library {
			name: "foo",
			srcs: ["foo.java"],
			sdk_version: "14",
			strict_deps: "error",
		}

		java_plugin {
			name: "soong_java_strict_deps_plugin",
			srcs: ["soong_java_strict_deps_plugin.java"],
		}

		kotlin_plugin {
			name: "soong_kotlin_strict_deps_plugin",
			srcs: ["soong_kotlin_strict_deps_plugin.java"],
		}
	`)

	fooRsp := android.ContentFromFileRuleForTests(t, result.TestContext, result.ModuleForTests(t, "foo", "android_common").Output("javac/strict_deps.rsp"))
	android.AssertStringDoesContain(t, "foo rsp file contents include android.jar", fooRsp, "prebuilts/sdk/14/public/android.jar")
}

func TestStrictDeps_BootClasspath(t *testing.T) {
	t.Parallel()

	result := android.GroupFixturePreparers(
		prepareForJavaTest,
	).RunTestWithBp(t, `
		java_library {
			name: "foo",
			srcs: ["foo.java"],
			strict_deps: "error",
		}

		java_plugin {
			name: "soong_java_strict_deps_plugin",
			srcs: ["soong_java_strict_deps_plugin.java"],
		}

		kotlin_plugin {
			name: "soong_kotlin_strict_deps_plugin",
			srcs: ["soong_kotlin_strict_deps_plugin.java"],
		}
	`)

	fooRule := result.ModuleForTests(t, "foo", "android_common").Output("javac/strict_deps.rsp")
	fooRsp := android.ContentFromFileRuleForTests(t, result.TestContext, fooRule)

	// Verify that bootClasspath is added to the strict_deps.rsp file
	// The test fixture usually adds some default boot jars, e.g., "core-lambda-stubs.jar" or "framework.jar"
	android.AssertStringDoesContain(t, "foo rsp file contains boot classpath", fooRsp, "core-lambda-stubs.jar")
}

func TestStrictDeps_SystemModules(t *testing.T) {
	t.Parallel()

	result := android.GroupFixturePreparers(
		prepareForJavaTest,
	).RunTestWithBp(t, `
		java_library {
			name: "foo",
			srcs: ["foo.java"],
			sdk_version: "none",
			system_modules: "my_system_modules",
			strict_deps: "error",
		}

		java_system_modules {
			name: "my_system_modules",
			libs: ["my_stub"],
		}

		java_library {
			name: "my_stub",
			srcs: ["my_stub.java"],
		}

		java_plugin {
			name: "soong_java_strict_deps_plugin",
			srcs: ["soong_java_strict_deps_plugin.java"],
		}

		kotlin_plugin {
			name: "soong_kotlin_strict_deps_plugin",
			srcs: ["soong_kotlin_strict_deps_plugin.java"],
		}
	`)

	fooRule := result.ModuleForTests(t, "foo", "android_common").Output("javac/strict_deps.rsp")
	fooRsp := android.ContentFromFileRuleForTests(t, result.TestContext, fooRule)

	// Verify that system modules deps are added to the strict_deps.rsp file
	android.AssertStringDoesContain(t, "foo rsp file contains system modules dep", fooRsp, "my_stub.jar")
}

func TestStrictDeps_HostJDK(t *testing.T) {
	t.Parallel()

	result := android.GroupFixturePreparers(
		prepareForJavaTest,
		android.FixtureMergeEnv(map[string]string{
			"ANDROID_JAVA_HOME": "jdk",
		}),
	).RunTestWithBp(t, `
		java_library {
			name: "foo",
			srcs: ["foo.java"],
			strict_deps: "error",
		}

		java_plugin {
			name: "soong_java_strict_deps_plugin",
			srcs: ["soong_java_strict_deps_plugin.java"],
		}

		kotlin_plugin {
			name: "soong_kotlin_strict_deps_plugin",
			srcs: ["soong_kotlin_strict_deps_plugin.java"],
		}
	`)

	fooRule := result.ModuleForTests(t, "foo", "android_common").Output("javac/strict_deps.rsp")
	fooRsp := android.ContentFromFileRuleForTests(t, result.TestContext, fooRule)

	// Verify that host JDK lib/modules is added to the strict_deps.rsp file
	android.AssertStringDoesContain(t, "foo rsp file contains host JDK", fooRsp, "jdk/lib/modules")
}

func TestStrictDeps_CrossVariantLeaking(t *testing.T) {
	t.Parallel()

	result := android.GroupFixturePreparers(
		prepareForJavaTest,
	).RunTestWithBp(t, `
		// Forward case: host leaking into device
		java_library {
			name: "foo_device",
			srcs: ["foo.java"],
			libs: ["host_bridge"],
			strict_deps: "error",
		}

		java_host_for_device {
			name: "host_bridge",
			libs: ["host_lib"],
		}

		java_library_host {
			name: "host_lib",
			srcs: ["host.java"],
			libs: ["kotlin-stdlib"],
		}

		// Reverse case: device leaking into host
		java_library_host {
			name: "foo_host",
			srcs: ["foo.java"],
			libs: ["device_bridge"],
			strict_deps: "error",
		}

		java_device_for_host {
			name: "device_bridge",
			libs: ["device_lib"],
		}

		java_library {
			name: "device_lib",
			srcs: ["device.java"],
			libs: ["kotlin-stdlib"],
		}

		java_plugin {
			name: "soong_java_strict_deps_plugin",
			srcs: ["soong_java_strict_deps_plugin.java"],
		}

		kotlin_plugin {
			name: "soong_kotlin_strict_deps_plugin",
			srcs: ["soong_kotlin_strict_deps_plugin.java"],
		}
	`)

	// Verify forward case: foo_device rsp contains host variant of kotlin-stdlib
	fooDeviceRsp := android.ContentFromFileRuleForTests(t, result.TestContext, result.ModuleForTests(t, "foo_device", "android_common").Output("javac/strict_deps.rsp"))
	android.AssertStringDoesContain(t, "foo_device rsp contains host kotlin-stdlib", fooDeviceRsp, result.Config.BuildOSCommonTarget.String())

	// Verify reverse case: foo_host rsp contains device variant of kotlin-stdlib
	fooHostRsp := android.ContentFromFileRuleForTests(t, result.TestContext, result.ModuleForTests(t, "foo_host", result.Config.BuildOSCommonTarget.String()).Output("javac/strict_deps.rsp"))
	android.AssertStringDoesContain(t, "foo_host rsp contains device kotlin-stdlib", fooHostRsp, "android_common")
}

func TestStrictDeps_MixedKotlinJava(t *testing.T) {
	t.Parallel()

	result := android.GroupFixturePreparers(
		prepareForJavaTest,
	).RunTestWithBp(t, `
		java_library {
			name: "foo",
			srcs: ["foo.kt", "foo.java"],
			strict_deps: "error",
		}

		java_plugin {
			name: "soong_java_strict_deps_plugin",
			srcs: ["soong_java_strict_deps_plugin.java"],
		}

		kotlin_plugin {
			name: "soong_kotlin_strict_deps_plugin",
			srcs: ["soong_kotlin_strict_deps_plugin.java"],
		}
	`)

	fooRsp := android.ContentFromFileRuleForTests(t, result.TestContext, result.ModuleForTests(t, "foo", "android_common").Output("javac/strict_deps.rsp"))

	// Verify that foo's own kotlin header jar is in foo's strict_deps.rsp
	android.AssertStringDoesContain(t, "foo strict_deps.rsp contains its own kotlin header jar", fooRsp, "foo/android_common/kotlin_headers/foo.jar")
}
