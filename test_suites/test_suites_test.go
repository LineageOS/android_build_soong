// Copyright 2024 Google Inc. All rights reserved.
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

package testsuites

import (
	"strings"
	"testing"

	"android/soong/android"
)

func TestBuildTestList(t *testing.T) {
	t.Parallel()
	ctx := android.GroupFixturePreparers(
		prepareForFakeTestSuite,
		android.PrepareForTestWithHostTools("soong_zip"),
		android.FixtureRegisterWithContext(func(ctx android.RegistrationContext) {
			ctx.RegisterParallelSingletonType("testsuites", testSuiteFilesFactory).AddToolDeps("soong_zip")
		}),
	).RunTestWithBp(t, `
		fake_module {
			name: "module1",
			outputs: [
				"Test1/Test1.config",
				"Test1/Test1.apk",
			],
			test_suites: ["ravenwood-tests"],
		}
		fake_module {
			name: "module2",
			outputs: [
				"Test2/Test21/Test21.config",
				"Test2/Test21/Test21.apk",
			],
			test_suites: ["ravenwood-tests", "robolectric-tests"],
		}
		fake_module {
			name: "module_without_config",
			outputs: [
				"BadTest/BadTest.jar",
			],
			test_suites: ["robolectric-tests"],
		}
	`)

	config := ctx.SingletonForTests(t, "testsuites")

	wantContents := map[string]string{
		"out/soong/packaging/robolectric-tests_list": `host/testcases/Test2/Test21/Test21.config
`,
		"out/soong/packaging/ravenwood-tests_list": `host/testcases/Test1/Test1.config
host/testcases/Test2/Test21/Test21.config
`,
	}
	for file, want := range wantContents {
		got := android.ContentFromFileRuleForTests(t, ctx.TestContext, config.Output(file))

		if want != got {
			t.Errorf("want %q, got %q", want, got)
		}
	}
}

type fake_module struct {
	android.ModuleBase
	props struct {
		Outputs     []string
		Test_suites []string
	}
}

func fakeTestSuiteFactory() android.Module {
	module := &fake_module{}
	module.AddProperties(&module.props)
	android.InitAndroidModule(module)
	return module
}

func fixtureWithBonsaiFilter(content string) android.FixturePreparer {
	return android.FixtureModifyConfig(func(config android.Config) {
		SetTestBonsaiFilter(config, content)
	})
}

var prepareForFakeTestSuite = android.GroupFixturePreparers(
	android.FixtureRegisterWithContext(func(ctx android.RegistrationContext) {
		ctx.RegisterModuleType("fake_module", fakeTestSuiteFactory)
	}),
	fixtureWithBonsaiFilter("#DISABLED\n"),
)

func (f *fake_module) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	for _, output := range f.props.Outputs {
		f := android.PathForModuleOut(ctx, output)
		ctx.InstallFile(pathForTestCases(ctx), output, f)
	}

	android.SetProvider(ctx, android.TestSuiteInfoProvider, android.TestSuiteInfo{
		TestSuites: f.TestSuites(),
	})
}

func (f *fake_module) TestSuites() []string {
	return f.props.Test_suites
}

func TestLoadBonsaiFilter_Disabled(t *testing.T) {
	// 1. Inactive/empty filter
	filter := loadBonsaiFilterFromData("")
	if filter.enabled || filter.isPruned("CtsCameraTestCases") {
		t.Errorf("Expected empty filter to be disabled and prune nothing")
	}

	// 2. #DISABLED sentinel
	filter = loadBonsaiFilterFromData("#DISABLED\n")
	if filter.enabled || filter.isPruned("CtsCameraTestCases") {
		t.Errorf("Expected #DISABLED filter to be disabled and prune nothing")
	}
}

func TestLoadBonsaiFilter_Denylist(t *testing.T) {
	filter := loadBonsaiFilterFromData("#MODE:DENYLIST\nUnselectedTest\nAnotherUnselectedTest\n")
	if !filter.enabled {
		t.Fatalf("Expected filter to be enabled")
	}
	if !filter.isDenylist {
		t.Errorf("Expected isDenylist to be true")
	}

	// Unselected test in denylist should be pruned
	if !filter.isPruned("UnselectedTest") {
		t.Errorf("Expected UnselectedTest to be pruned in denylist mode")
	}

	// Selected test not in denylist should NOT be pruned
	if filter.isPruned("SelectedTest") {
		t.Errorf("Expected SelectedTest NOT to be pruned in denylist mode")
	}
}

func TestLoadBonsaiFilter_Allowlist(t *testing.T) {
	filter := loadBonsaiFilterFromData("#MODE:ALLOWLIST\nSelectedTest\n")
	if !filter.enabled {
		t.Fatalf("Expected filter to be enabled")
	}
	if filter.isDenylist {
		t.Errorf("Expected isDenylist to be false in allowlist mode")
	}

	// Selected test in allowlist should NOT be pruned
	if filter.isPruned("SelectedTest") {
		t.Errorf("Expected SelectedTest NOT to be pruned in allowlist mode")
	}

	// Unselected test not in allowlist should be pruned
	if !filter.isPruned("UnselectedTest") {
		t.Errorf("Expected UnselectedTest to be pruned in allowlist mode")
	}
}

func TestPlaceholderConfigContent(t *testing.T) {
	if !strings.Contains(placeholderConfigContent, "com.android.tradefed.testtype.StubTest") {
		t.Errorf("placeholderConfigContent missing StubTest class definition, got: %s", placeholderConfigContent)
	}
	if !strings.Contains(placeholderConfigContent, "<configuration") {
		t.Errorf("placeholderConfigContent missing <configuration> root, got: %s", placeholderConfigContent)
	}
}

func TestBonsaiPruningLoop(t *testing.T) {
	ctx := android.GroupFixturePreparers(
		android.FixtureRegisterWithContext(func(ctx android.RegistrationContext) {
			ctx.RegisterModuleType("fake_module", fakeTestSuiteFactory)
		}),
		fixtureWithBonsaiFilter("#MODE:DENYLIST\nmodule1\n"),
		android.PrepareForTestWithHostTools("soong_zip"),
		android.FixtureRegisterWithContext(func(ctx android.RegistrationContext) {
			ctx.RegisterParallelSingletonType("testsuites", testSuiteFilesFactory).AddToolDeps("soong_zip")
		}),
	).RunTestWithBp(t, `
		fake_module {
			name: "module1",
			outputs: [
				"Test1/Test1.config",
				"Test1/Test1.apk",
			],
			test_suites: ["ravenwood-tests"],
		}
		fake_module {
			name: "module2",
			outputs: [
				"Test2/Test2.config",
				"Test2/Test2.apk",
			],
			test_suites: ["ravenwood-tests"],
		}
	`)

	config := ctx.SingletonForTests(t, "testsuites")
	testListContent := android.ContentFromFileRuleForTests(t, ctx.TestContext, config.Output("out/soong/packaging/ravenwood-tests_list"))

	// Pruned module1 is omitted
	if strings.Contains(testListContent, "Test1/Test1.config") {
		t.Errorf("Expected pruned Test1/Test1.config to be omitted, got: %s", testListContent)
	}
	// Selected module2 is included
	if !strings.Contains(testListContent, "Test2/Test2.config") {
		t.Errorf("Expected selected Test2/Test2.config in test list, got: %s", testListContent)
	}

	reportContent := android.ContentFromFileRuleForTests(t, ctx.TestContext, config.Output("out/soong/.intermediates/bonsai_pruning_report.json"))
	if !strings.Contains(reportContent, `"bonsai_enabled": true`) || !strings.Contains(reportContent, `"pruned_modules_count": 1`) {
		t.Errorf("Expected valid pruning report, got: %s", reportContent)
	}
}

func TestMultipleEmptyTestSuites_Placeholders(t *testing.T) {
	result := android.GroupFixturePreparers(
		android.FixtureRegisterWithContext(func(ctx android.RegistrationContext) {
			ctx.RegisterModuleType("fake_module", fakeTestSuiteFactory)
		}),
		fixtureWithBonsaiFilter("#MODE:DENYLIST\npruned_mod1\n"),
		android.PrepareForTestWithHostTools("soong_zip"),
		android.FixtureRegisterWithContext(func(ctx android.RegistrationContext) {
			ctx.RegisterParallelSingletonType("testsuites", testSuiteFilesFactory).AddToolDeps("soong_zip")
		}),
	).RunTestWithBp(t, `
		fake_module {
			name: "pruned_mod1",
			outputs: ["Test1/Test1.config"],
			test_suites: ["ravenwood-tests"],
		}
	`)

	singleton := result.SingletonForTests(t, "testsuites")
	if singleton.MaybeOutput("out/soong/packaging/ravenwood-tests.zip").Rule == nil {
		t.Fatalf("Expected ravenwood-tests.zip packaging rule to exist")
	}
}

type fakeDerivedModule struct {
	android.ModuleBase
	props struct {
		Outputs     []string
		Test_suites []string
		Base        string
	}
}

func (f *fakeDerivedModule) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	for _, output := range f.props.Outputs {
		outPath := android.PathForModuleOut(ctx, output)
		ctx.InstallFile(pathForTestCases(ctx), output, outPath)
	}

	android.SetProvider(ctx, android.TestSuiteInfoProvider, android.TestSuiteInfo{
		TestSuites:           f.TestSuites(),
		TestModuleConfigBase: f.props.Base,
	})
}

func (f *fakeDerivedModule) TestSuites() []string {
	return f.props.Test_suites
}

func fakeDerivedModuleFactory() android.Module {
	module := &fakeDerivedModule{}
	module.AddProperties(&module.props)
	android.InitAndroidModule(module)
	return module
}

func TestDerivedTestModuleConfigPruning(t *testing.T) {
	result := android.GroupFixturePreparers(
		android.FixtureRegisterWithContext(func(ctx android.RegistrationContext) {
			ctx.RegisterModuleType("fake_module", fakeTestSuiteFactory)
			ctx.RegisterModuleType("fake_derived_module", fakeDerivedModuleFactory)
		}),
		fixtureWithBonsaiFilter("#MODE:DENYLIST\nBaseTestCases\n"),
		android.PrepareForTestWithHostTools("soong_zip"),
		android.FixtureRegisterWithContext(func(ctx android.RegistrationContext) {
			ctx.RegisterParallelSingletonType("testsuites", testSuiteFilesFactory).AddToolDeps("soong_zip")
		}),
	).RunTestWithBp(t, `
		fake_module {
			name: "BaseTestCases",
			outputs: ["Base/Base.config"],
			test_suites: ["ravenwood-tests"],
		}
		fake_derived_module {
			name: "BaseTestCases_derived",
			base: "BaseTestCases",
			outputs: ["Derived/Derived.config"],
			test_suites: ["ravenwood-tests"],
		}
	`)

	singleton := result.SingletonForTests(t, "testsuites")
	testListContent := android.ContentFromFileRuleForTests(t, result.TestContext, singleton.Output("out/soong/packaging/ravenwood-tests_list"))
	if !strings.Contains(testListContent, "Base/Base.config") {
		t.Errorf("Expected base module Base/Base.config to be retained for derived module, got: %s", testListContent)
	}
	if !strings.Contains(testListContent, "Derived/Derived.config") {
		t.Errorf("Expected derived module Derived/Derived.config to be included in test list, got: %s", testListContent)
	}
}

func TestChainedDerivedTestModuleConfigPruning(t *testing.T) {
	result := android.GroupFixturePreparers(
		android.FixtureRegisterWithContext(func(ctx android.RegistrationContext) {
			ctx.RegisterModuleType("fake_module", fakeTestSuiteFactory)
			ctx.RegisterModuleType("fake_derived_module", fakeDerivedModuleFactory)
		}),
		fixtureWithBonsaiFilter("#MODE:DENYLIST\nRootBase\nIntermediateDerived\n"),
		android.PrepareForTestWithHostTools("soong_zip"),
		android.FixtureRegisterWithContext(func(ctx android.RegistrationContext) {
			ctx.RegisterParallelSingletonType("testsuites", testSuiteFilesFactory).AddToolDeps("soong_zip")
		}),
	).RunTestWithBp(t, `
		fake_module {
			name: "RootBase",
			outputs: ["Root/Root.config"],
			test_suites: ["ravenwood-tests"],
		}
		fake_derived_module {
			name: "IntermediateDerived",
			base: "RootBase",
			outputs: ["Inter/Inter.config"],
			test_suites: ["ravenwood-tests"],
		}
		fake_derived_module {
			name: "LeafDerived",
			base: "IntermediateDerived",
			outputs: ["Leaf/Leaf.config"],
			test_suites: ["ravenwood-tests"],
		}
	`)

	singleton := result.SingletonForTests(t, "testsuites")
	testListContent := android.ContentFromFileRuleForTests(t, result.TestContext, singleton.Output("out/soong/packaging/ravenwood-tests_list"))
	// LeafDerived is retained -> IntermediateDerived is rescued -> RootBase is transitively rescued
	if !strings.Contains(testListContent, "Root/Root.config") {
		t.Errorf("Expected root base Root/Root.config to be transitively retained, got: %s", testListContent)
	}
	if !strings.Contains(testListContent, "Inter/Inter.config") {
		t.Errorf("Expected intermediate base Inter/Inter.config to be retained, got: %s", testListContent)
	}
	if !strings.Contains(testListContent, "Leaf/Leaf.config") {
		t.Errorf("Expected leaf Leaf/Leaf.config to be retained, got: %s", testListContent)
	}
}

func TestLoadBonsaiFilter_ReferencedSuites(t *testing.T) {
	// general-tests is omitted from REFERENCED_SUITES, but must never be pruned as default suite
	filter := loadBonsaiFilterFromData("#MODE:DENYLIST\n#REFERENCED_SUITES: device-tests, vts\nUnselectedTest\n")

	if filter.isSuitePruned("general-tests") {
		t.Errorf("Expected default suite general-tests NEVER to be pruned")
	}
	if filter.isSuitePruned("device-tests") {
		t.Errorf("Expected device-tests NOT to be pruned")
	}
	if !filter.isSuitePruned("cts") {
		t.Errorf("Expected cts to be pruned when not in REFERENCED_SUITES")
	}
}
