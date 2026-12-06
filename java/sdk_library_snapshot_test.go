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

package java

import (
	"fmt"
	"testing"

	"android/soong/android"

	"github.com/google/blueprint"
	"github.com/google/blueprint/proptools"
)

func checkModuleHasDependencyAndList(t *testing.T, ctx *android.TestContext, moduleName, variant string, desiredTag blueprint.DependencyTag, depName string) {
	t.Helper()
	hasDep := false
	if desiredTag != nil {
		hasDep = CheckModuleHasDependencyWithTag(t, ctx, moduleName, variant, desiredTag, depName)
	} else {
		hasDep = CheckModuleHasDependency(t, ctx, moduleName, variant, depName)
	}
	if !hasDep {
		var deps []string
		ctx.VisitDirectDeps(ctx.ModuleForTests(t, moduleName, variant).Module(), func(m android.Module) {
			deps = append(deps, m.Name())
		})
		t.Errorf("%s dependencies: %v", moduleName, deps)
	}
	tagStr := ""
	if desiredTag != nil {
		tagStr = " with tag " + fmt.Sprintf("%v", desiredTag)
	}
	android.AssertBoolEquals(t, moduleName+" should depend on "+depName+tagStr, true, hasDep)
}

func TestDroidstubsDependsOnFromSourcePlatformStubs(t *testing.T) {
	t.Parallel()
	result := android.GroupFixturePreparers(
		prepareForJavaTest,
		PrepareForTestWithJavaSdkLibraryFiles,
		FixtureWithLastReleaseApis("foo", "bar"),
		android.PrepareForTestWithBuildFlag("RELEASE_HIDDEN_API_EXPORTABLE_STUBS", "true"),
		android.FixtureModifyProductVariables(func(variables android.FixtureProductVariables) {
			variables.BuildFromSourceStub = proptools.BoolPtr(false)
			variables.DroidstubsFromSourceStub = proptools.BoolPtr(true)
			variables.Always_use_prebuilt_sdks = proptools.BoolPtr(false)
		}),
	).RunTestWithBp(t, `
		java_sdk_library {
			name: "foo",
			srcs: ["a.java"],
			api_packages: ["foo"],
			sdk_version: "system_current",
		}
	`)

	// Test that we depend on from-source platform stubs for droidstubs even though the
	// default stubs references from-text.
	checkModuleHasDependencyAndList(t, result.TestContext, "foo.stubs.source.system", "android_common", nil, "android_system_stubs_current.from-source")
	checkModuleHasDependencyAndList(t, result.TestContext, "foo.stubs.system", "android_common", nil, "foo.stubs.system.from-text")
}

func TestDroidstubsDependsOnFromSourceModuleStubs(t *testing.T) {
	t.Parallel()

	result := android.GroupFixturePreparers(
		prepareForJavaTest,
		PrepareForTestWithJavaSdkLibraryFiles,
		FixtureWithLastReleaseApis("foo"),
		android.PrepareForTestWithBuildFlag("RELEASE_HIDDEN_API_EXPORTABLE_STUBS", "true"),
		android.FixtureModifyProductVariables(func(variables android.FixtureProductVariables) {
			variables.BuildFromSourceStub = proptools.BoolPtr(false)
			variables.DroidstubsFromSourceStub = proptools.BoolPtr(true)
			variables.Always_use_prebuilt_sdks = proptools.BoolPtr(false)
		}),
		android.FixtureModifyConfig(func(config android.Config) {
			libs := javaSdkLibraries(config)
			*libs = append(*libs, "test-lib")
		}),
	).RunTestWithBp(t, `
		java_library {
			name: "test-lib",
			srcs: ["b.java"],
			sdk_version: "system_current",
		}
		java_library {
			name: "test-lib.stubs.from-source",
			srcs: ["b.java"],
			sdk_version: "system_current",
		}
		java_library {
			name: "baz",
			srcs: ["c.java"],
			sdk_version: "system_current",
		}
		java_sdk_library {
			name: "foo",
			srcs: ["a.java"],
			api_packages: ["foo"],
			sdk_version: "system_current",
			libs: ["test-lib", "baz", "android_system_stubs_current"],
			api_only: true,
		}
	`)

	checkModuleHasDependencyAndList(t, result.TestContext, "foo.stubs.source.system", "android_common", libTag, "test-lib.stubs.from-source")
	checkModuleHasDependencyAndList(t, result.TestContext, "foo.stubs.source.system", "android_common", libTag, "baz")
	checkModuleHasDependencyAndList(t, result.TestContext, "foo.stubs.source.system", "android_common", libTag, "android_system_stubs_current.from-source")
}
