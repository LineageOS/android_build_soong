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

package bonsai

import (
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestParseBuildContextFilters(t *testing.T) {
	bcJSON := []byte(`{
		"testContext": {
			"testInfos": [
				{
					"name": "cts",
					"isTestMapping": false,
					"targetTestModules": ["TargetModA", "TargetModB[instant]"],
					"extraOptions": [
						{"key": "test-mapping-test-group", "values": ["presubmit", "sysui-unit-test"]},
						{"key": "include-filter", "values": ["arm64-v8a IncludedModC com.foo.Bar#test", "'x86_64 IncludedModD'"]},
						{"key": "module", "values": ["IncludedModE"]},
						{"key": "test-arg", "values": [
							"com.android.tradefed.testtype.AndroidJUnitTest:include-filter:CtsArgFilterTestCases",
							"CtsScopedMod:com.android.tradefed.testtype.AndroidJUnitTest:include-filter:com.foo.BarTest#test"
						]}
					]
				}
			]
		}
	}`)

	ctx := &mockContext{}
	targetGroups := make(map[string]bool)
	extractedTests := make(map[string]bool)
	inc := parseBuildContextFilters(ctx, bcJSON, targetGroups, extractedTests)

	sort.Strings(inc)

	expectedInc := []string{"CtsArgFilterTestCases", "CtsScopedMod", "IncludedModC", "IncludedModD", "IncludedModE", "TargetModA", "TargetModB"}

	if !reflect.DeepEqual(inc, expectedInc) {
		t.Errorf("Expected included %v, got %v", expectedInc, inc)
	}
	if !targetGroups["sysui-unit-test"] || !targetGroups["presubmit"] {
		t.Errorf("Expected targetGroups to contain presubmit and sysui-unit-test")
	}
	if !extractedTests["TargetModB"] || !extractedTests["CtsScopedMod"] || !extractedTests["IncludedModE"] {
		t.Errorf("Expected modules to remain in extractedTests")
	}

	badBcJSON := []byte(`{invalid json`)
	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Errorf("Expected parseBuildContextFilters to panic via Fatalf on invalid JSON")
			}
		}()
		parseBuildContextFilters(ctx, badBcJSON, targetGroups, make(map[string]bool))
	}()
	if len(ctx.logged) == 0 || !strings.Contains(ctx.logged[len(ctx.logged)-1], "Failed to parse BUILD_CONTEXT") {
		t.Errorf("Expected parseBuildContextFilters to log JSON error, got: %v", ctx.logged)
	}
}

func TestExtractBaseModuleName(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"plain module", "CtsFooTestCases", "CtsFooTestCases"},
		{"module with dots", "com.android.tzdata", "com.android.tzdata"},
		{"module with dots 2", "androidx.test.rules", "androidx.test.rules"},
		{"abi + module", "arm64-v8a CtsFooTestCases", "CtsFooTestCases"},
		{"abi + module with dots", "arm64-v8a com.android.tzdata", "com.android.tzdata"},
		{"abi + module with apex", "x86_64 CtsCameraTestCases[com.google.android.camera.apex]", "CtsCameraTestCases"},
		{"abi + module with dots and apex", "x86_64 com.android.tzdata[com.google.android.tzdata.apex]", "com.android.tzdata"},
		{"riscv64 abi", "riscv64 MyRiscvTest", "MyRiscvTest"},
		{"riscv32 abi", "riscv32 MyRiscv32Test", "MyRiscv32Test"},
		{"riscv128 abi", "riscv128 MyRiscv128Test", "MyRiscv128Test"},
		{"arm64-v9a abi", "arm64-v9a CtsFooTestCases", "CtsFooTestCases"},
		{"loongarch64 abi", "loongarch64 MyLoongTest", "MyLoongTest"},
		{"module + test class/method", "vintf-vibrator-test com.android.test.FooTest#bar", "vintf-vibrator-test"},
		{"module with dots + test class/method", "com.android.tzdata com.android.tzdata.TzDataTest#test", "com.android.tzdata"},
		{"abi + module + test method", "arm64-v8a vintf-vibrator-test com.android.test.FooTest#bar", "vintf-vibrator-test"},
		{"abi + module with dots + test method", "arm64-v8a com.android.tzdata com.android.tzdata.TzDataTest#test", "com.android.tzdata"},
		{"quoted string", "'arm64-v8a CtsFooTestCases'", "CtsFooTestCases"},
		{"double quoted with params", "\"x86_64 CtsCameraTestCases[instant]\"", "CtsCameraTestCases"},
		{"module named with arch prefix", "arm-spe-tests com.foo.BarTest#test", "arm-spe-tests"},
		{"abi + module named with arch prefix", "arm64-v8a arm-spe-tests com.foo.BarTest#test", "arm-spe-tests"},
		{"parameterized junit method", "CtsFooTestCases BarTest#testMethod[0]", "CtsFooTestCases"},
		{"method alone without module", "com.android.foo.BarTest#testMethod", ""},
		{"abi alone", "arm64-v8a", ""},
		{"x86_64 abi alone", "x86_64", ""},
		{"empty string", "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			actual := extractBaseModuleName(tc.input)
			if actual != tc.expected {
				t.Errorf("extractBaseModuleName(%q) = %q, expected %q", tc.input, actual, tc.expected)
			}
		})
	}
}

func TestExtractTradefedFilters(t *testing.T) {
	ti := &testInfo{
		TargetTestModules: []string{"Target1"},
		ExtraOptions: []extraOption{
			{Key: "include-filter", Values: []string{"Mod1", "arm64-v8a Mod2"}},
			{Key: "include-filters", Values: []string{"Mod3"}},
			{Key: "module", Values: []string{"Mod4"}},
			{Key: "modules", Values: []string{"Mod5"}},
			{Key: "test-arg", Values: []string{
				"Runner:include-filter:Mod6",
				"ScopedMod7:Runner:include-filter:Class#test",
				"DirectMod8:include-filter:Class#test",
				"Runner:include-filter:TrailingMod9:extra:value",
			}},
		},
	}
	targetGroups := make(map[string]bool)
	extractedTests := make(map[string]bool)
	inc := extractTradefedFilters(ti, targetGroups, extractedTests)

	sort.Strings(inc)

	expectedInc := []string{"DirectMod8", "Mod1", "Mod2", "Mod3", "Mod4", "Mod5", "Mod6", "ScopedMod7", "Target1", "TrailingMod9"}

	if !reflect.DeepEqual(inc, expectedInc) {
		t.Errorf("Expected inc %v, got %v", expectedInc, inc)
	}
}
