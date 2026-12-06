// Copyright 2025 Google Inc. All rights reserved.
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

package android

import (
	"encoding/json"
	"slices"
	"strings"
)

func init() {
	InitRegistrationContext.RegisterParallelSingletonType("test_mapping_zip_singleton", testMappingZipSingletonFactory).
		AddToolDeps("soong_zip", "test_mapping_validator")
}

func testMappingZipSingletonFactory() Singleton {
	return &testMappingZipSingleton{}
}

type testMappingZipSingleton struct{}

func (s *testMappingZipSingleton) GenerateBuildActions(ctx SingletonContext) {
	fileListFile := PathForArbitraryOutput(ctx, ".module_paths", "TEST_MAPPING.list")
	out := PathForOutput(ctx, "test_mappings.zip")

	// 1. Extract module info for test mapping validation
	moduleInfo := TestMappingSuiteIndex{
		TestSuitesMap: make(map[string][]string),
		EnabledMap:    make(map[string]bool),
	}

	ctx.VisitAllModuleProxies(func(proxy ModuleProxy) {
		if ctx.ModuleType(proxy) == "package" {
			return
		}
		if proxy.Name() == "" || strings.HasPrefix(proxy.Name(), "//") {
			return
		}
		if commonInfo, ok := OtherModuleProvider(ctx, proxy, CommonModuleInfoProvider); ok {
			enabled := commonInfo.Enabled &&
				!ctx.Config().NdkAbis() &&
				!ctx.Config().AmlAbis() &&
				!commonInfo.SkipAndroidMkProcessing &&
				!commonInfo.SkipInstall
			moduleInfo.EnabledMap[proxy.Name()] = enabled
		}
		if testSuiteInfo, ok := OtherModuleProvider(ctx, proxy, TestSuiteInfoProvider); ok {
			testSuites := slices.Clone(testSuiteInfo.TestSuites)
			slices.Sort(testSuites)
			moduleInfo.TestSuitesMap[proxy.Name()] = testSuites
		}
	})

	moduleInfoData, err := json.Marshal(moduleInfo)
	if err != nil {
		ctx.Errorf("failed to marshal test mapping module info: %v", err)
	}

	indexFile := PathForOutput(ctx, "test_mapping_module_index.json")
	WriteFileRuleVerbatim(ctx, indexFile, string(moduleInfoData))

	// 2. Register Ninja validation action using test_mapping_validator
	validatedStamp := PathForOutput(ctx, "test_mappings.validated")
	validatedDep := PathForOutput(ctx, "test_mappings.validated.d")

	implicits := PathsForSourceListFile(ctx, fileListFile)

	valBuilder := NewRuleBuilder(pctx, ctx)
	cmd := valBuilder.Command().
		BuiltTool("test_mapping_validator").
		FlagWithInput("--file-list ", fileListFile).
		FlagWithInput("--suite-index ", indexFile).
		Implicits(implicits)

	if ctx.Config().HasDeviceProduct() {
		moduleInfoPath := pathForInstall(ctx, Android, X86_64, "", "module-info.json")
		cmd.FlagWithInput("--module-info ", moduleInfoPath)
	}

	cmd.FlagWithOutput("--stamp ", validatedStamp).
		FlagWithDepFile("--depfile ", validatedDep)

	valBuilder.Build("test_mapping_validation", "validate TEST_MAPPING files")

	// 3. Link the ZIP packaging rule to depend implicitly on the validation stamp
	builder := NewRuleBuilder(pctx, ctx)
	builder.Command().BuiltTool("soong_zip").
		FlagWithOutput("-o ", out).
		FlagWithInput("-l ", fileListFile).
		Implicit(validatedStamp). // Wire the dependency
		Implicits(implicits)
	builder.Build("test_mappings_zip", "build TEST_MAPPING zip")

	ctx.Phony("test_mapping", out)
	ctx.DistForGoals([]string{"dist_files", "test_mapping"}, out, validatedStamp)
}

// TestMappingSuiteIndex holds the Soong-generated test-to-suites index structure.
type TestMappingSuiteIndex struct {
	TestSuitesMap map[string][]string `json:"test_suites_map"`
	EnabledMap    map[string]bool     `json:"enabled_map"`
}
