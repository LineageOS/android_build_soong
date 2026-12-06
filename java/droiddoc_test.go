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

package java

import (
	"path"
	"reflect"
	"strings"
	"testing"

	"android/soong/android"
)

func TestDroiddoc(t *testing.T) {
	t.Parallel()

	var outDir string
	result := android.GroupFixturePreparers(
		prepareForJavaTest,
		android.PrepareForTestWithHostTools("aidl", "dokka"),
		android.FixtureModifyConfig(func(config android.Config) {
			outDir = config.OutDir()
		}),
		android.FixtureModifyEnv(func(env map[string]string) {
			env["BUILD_DATETIME_FILE"] = path.Join(outDir, "build_date.txt")
		}),
		android.FixtureMergeMockFs(map[string][]byte{
			"bar-doc/a.java": nil,
			"bar-doc/b.java": nil,
		}),
	).RunTestWithBp(t, `
		droiddoc_exported_dir {
		    name: "droiddoc-templates-sdk",
		    path: ".",
		}
		filegroup {
		    name: "bar-doc-aidl-srcs",
		    srcs: ["bar-doc/IBar.aidl"],
		    path: "bar-doc",
		}
		droidstubs {
		    name: "bar-stubs",
		    srcs: [
		        "bar-doc/a.java",
		    ],
		    exclude_srcs: [
		        "bar-doc/b.java"
		    ],
		    api_levels_annotations_dirs: [
		      "droiddoc-templates-sdk",
		    ],
		    api_levels_annotations_enabled: true,
		}
		droiddoc {
		    name: "bar-doc",
		    srcs: [
		        ":bar-stubs",
		        "bar-doc/IFoo.aidl",
		        ":bar-doc-aidl-srcs",
		    ],
		    custom_template: "droiddoc-templates-sdk",
		    hdf: [
		        "android.whichdoc offline",
		    ],
		    knowntags: [
		        "bar-doc/known_oj_tags.txt",
		    ],
		    proofread_file: "libcore-proofread.txt",
		    todo_file: "libcore-docs-todo.html",
		    flags: ["-offlinemode -title \"libcore\""],
		}
		`)

	ctx := result.TestContext
	barStubsOutputs := ctx.ModuleForTests(t, "bar-stubs", "android_common").OutputFiles(ctx, t, "")
	if len(barStubsOutputs) != 1 {
		t.Errorf("Expected one output from \"bar-stubs\" got %s", barStubsOutputs)
	}

	barStubsOutput := barStubsOutputs[0]
	barDoc := ctx.ModuleForTests(t, "bar-doc", "android_common")
	javaDoc := barDoc.Rule("javadoc")
	if g, w := android.PathsRelativeToTop(javaDoc.Implicits), android.PathRelativeToTop(barStubsOutput); !inList(w, g) {
		t.Errorf("implicits of bar-doc must contain %q, but was %q.", w, g)
	}

	expected := "-sourcepath out/soong/.intermediates/bar-doc/android_common/srcjars "
	if !strings.Contains(javaDoc.RuleParams.Command, expected) {
		t.Errorf("bar-doc command does not contain flag %q, but should\n%q", expected, javaDoc.RuleParams.Command)
	}

	aidl := barDoc.Rule("aidl")
	if g, w := android.PathsRelativeToTop(javaDoc.Implicits), android.PathRelativeToTop(aidl.Output); !inList(w, g) {
		t.Errorf("implicits of bar-doc must contain %q, but was %q.", w, g)
	}

	if g, w := aidl.Implicits.Strings(), []string{"bar-doc/IBar.aidl", "bar-doc/IFoo.aidl", "genAidl_.", "genAidl_bar-doc", "genAidl_default-java-framework-aidl"}; !reflect.DeepEqual(w, g) {
		t.Errorf("aidl inputs must be %q, but was %q", w, g)
	}
}

func TestDroiddocArgsAndFlagsCausesError(t *testing.T) {
	t.Parallel()
	testJavaError(t, "flags is set. Cannot set args", `
		droiddoc_exported_dir {
		    name: "droiddoc-templates-sdk",
		    path: ".",
		}
		filegroup {
		    name: "bar-doc-aidl-srcs",
		    srcs: ["bar-doc/IBar.aidl"],
		    path: "bar-doc",
		}
		droidstubs {
		    name: "bar-stubs",
		    srcs: [
		        "bar-doc/a.java",
		    ],
		    exclude_srcs: [
		        "bar-doc/b.java"
		    ],
		    api_levels_annotations_dirs: [
		      "droiddoc-templates-sdk",
		    ],
		    api_levels_annotations_enabled: true,
		}
		droiddoc {
		    name: "bar-doc",
		    srcs: [
		        ":bar-stubs",
		        "bar-doc/IFoo.aidl",
		        ":bar-doc-aidl-srcs",
		    ],
		    custom_template: "droiddoc-templates-sdk",
		    hdf: [
		        "android.whichdoc offline",
		    ],
		    knowntags: [
		        "bar-doc/known_oj_tags.txt",
		    ],
		    proofread_file: "libcore-proofread.txt",
		    todo_file: "libcore-docs-todo.html",
		    flags: ["-offlinemode -title \"libcore\""],
		    args: "-offlinemode -title \"libcore\"",
		}
		`)
}

func TestDroiddocSystemModules(t *testing.T) {
	t.Parallel()
	var outDir string
	ctx := android.GroupFixturePreparers(
		prepareForJavaTest,
		android.FixtureModifyConfig(func(config android.Config) {
			outDir = config.OutDir()
		}),
		android.FixtureModifyEnv(func(env map[string]string) {
			env["BUILD_DATETIME_FILE"] = path.Join(outDir, "build_date.txt")
		}),
		android.FixtureMergeMockFs(map[string][]byte{
			"a.java": nil,
		}),
		android.FixtureModifyProductVariables(func(variables android.FixtureProductVariables) {
			variables.BuildFlags = map[string]string{
				"RELEASE_SDK_JAVA_VERSION": "9",
			}
		}),
	).RunTestWithBp(t, `
		java_library {
			name: "bar",
			srcs: ["a.java"],
		}
		java_system_modules {
			name: "baz",
			libs: ["bar"],
		}
		droiddoc_exported_dir {
		    name: "droiddoc-templates-sdk",
		    path: ".",
		}
		droiddoc {
			name: "foo_doc",
			srcs: ["a.java"],
			custom_template: "droiddoc-templates-sdk",
			sdk_version: "none",
			system_modules: "baz",
		}
	`)

	barDoc := ctx.ModuleForTests(t, "foo_doc", "android_common")
	javaDoc := barDoc.Rule("javadoc")
	if !strings.Contains(javaDoc.RuleParams.Command, "--system=") {
		t.Errorf("foo_doc command does not contain flag --system=, but should\n%q", javaDoc.RuleParams.Command)
	}
	if !strings.Contains(javaDoc.RuleParams.Command, "baz") {
		t.Errorf("foo_doc command does not contain system module baz, but should\n%q", javaDoc.RuleParams.Command)
	}
}

func TestDroiddocSystemModulesOverrideEnv(t *testing.T) {
	t.Parallel()
	var outDir string
	ctx := android.GroupFixturePreparers(
		prepareForJavaTest,
		android.FixtureModifyConfig(func(config android.Config) {
			outDir = config.OutDir()
		}),
		android.FixtureModifyEnv(func(env map[string]string) {
			env["BUILD_DATETIME_FILE"] = path.Join(outDir, "build_date.txt")
			env["SOONG_SDK_SNAPSHOT_JAVA_VERSION"] = "1.8"
		}),
		android.FixtureMergeMockFs(map[string][]byte{
			"a.java": nil,
		}),
		android.FixtureModifyProductVariables(func(variables android.FixtureProductVariables) {
			variables.BuildFlags = map[string]string{
				"RELEASE_SDK_JAVA_VERSION": "9",
			}
		}),
	).RunTestWithBp(t, `
		java_library {
			name: "bar",
			srcs: ["a.java"],
		}
		java_system_modules {
			name: "baz",
			libs: ["bar"],
		}
		droiddoc_exported_dir {
		    name: "droiddoc-templates-sdk",
		    path: ".",
		}
		droiddoc {
			name: "foo_doc",
			srcs: ["a.java"],
			custom_template: "droiddoc-templates-sdk",
			sdk_version: "none",
			system_modules: "baz",
		}
	`)

	barDoc := ctx.ModuleForTests(t, "foo_doc", "android_common")
	javaDoc := barDoc.Rule("javadoc")
	if strings.Contains(javaDoc.RuleParams.Command, "--system=") {
		t.Errorf("foo_doc command contains flag --system=, but should not as environment overrides Java version to 1.8\n%q", javaDoc.RuleParams.Command)
	}
}
