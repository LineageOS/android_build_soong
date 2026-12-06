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
	"encoding/json"
	"strings"
)

type extraOption struct {
	Key    string   `json:"key"`
	Values []string `json:"values"`
}

type testInfo struct {
	TargetTestModules []string      `json:"targetTestModules"`
	ExtraOptions      []extraOption `json:"extraOptions"`
}

type testContext struct {
	TestInfos []testInfo `json:"testInfos"`
}

type buildContext struct {
	TestContext testContext `json:"testContext"`
}

// parseBuildContextFilters extracts test-mapping-test-group targets and include-filter overrides.
func parseBuildContextFilters(ctx Context, data []byte, targetGroups, extractedTests map[string]bool) (inc []string) {
	if len(data) == 0 {
		return nil
	}
	var bc buildContext
	if err := json.Unmarshal(data, &bc); err != nil {
		if ctx != nil {
			ctx.Fatalf("[Bonsai] Failed to parse BUILD_CONTEXT JSON: %v", err)
		}
		return nil
	}
	for _, ti := range bc.TestContext.TestInfos {
		inc = append(inc, extractTradefedFilters(&ti, targetGroups, extractedTests)...)
	}
	return inc
}

func cleanToken(s string) string {
	return strings.Trim(strings.TrimSpace(s), "\"'")
}

func stripContainer(s string) string {
	if i := strings.IndexByte(s, '['); i >= 0 {
		s = s[:i]
	}
	return cleanToken(s)
}

func isAbi(s string) bool {
	switch s {
	case "arm64-v8a", "armeabi-v7a", "armeabi", "arm64-v9a", "arm64", "arm",
		"x86", "x86_64", "x86-64",
		"mips", "mips64",
		"riscv32", "riscv64", "riscv128",
		"loongarch32", "loongarch64":
		return true
	}
	return false
}

// extractBaseModuleName extracts the base Soong module name from Tradefed filter strings.
// Supported filter formats:
//   - "<module>" (e.g. "CtsFooTestCases", "com.android.tzdata")
//   - "<module>[<apex>]" (e.g. "CtsCameraTestCases[com.google.android.camera.apex]")
//   - "<abi> <module>" (e.g. "arm64-v8a CtsFooTestCases", "arm64-v8a com.android.tzdata")
//   - "<module> <test>" (e.g. "CtsFooTestCases com.google.android.foo.BarTest#testMethod")
//   - "<abi> <module> <test>" (e.g. "arm64-v8a CtsFooTestCases com.google.android.foo.BarTest#testMethod")
func extractBaseModuleName(filter string) string {
	filter = cleanToken(filter)
	if filter == "" {
		return ""
	}

	parts := strings.Fields(filter)
	var mod string
	switch len(parts) {
	case 0:
		return ""
	case 1:
		mod = parts[0]
	case 2:
		// If the first token is an ABI, parts[1] is the module;
		// otherwise parts[0] is the module and parts[1] is the test class/method.
		if isAbi(parts[0]) {
			mod = parts[1]
		} else {
			mod = parts[0]
		}
	default: // >= 3
		// If the first token is an ABI, parts[1] is the module;
		// otherwise parts[0] is the module.
		if isAbi(parts[0]) {
			mod = parts[1]
		} else {
			mod = parts[0]
		}
	}

	mod = stripContainer(mod)
	if isAbi(mod) || strings.ContainsAny(mod, "#/:") {
		return ""
	}
	return mod
}

func isRunner(s string) bool {
	if strings.Contains(s, ".") {
		return true
	}
	switch s {
	case "Runner", "AndroidJUnitTest", "HostTest", "JarHostTest", "GTest", "GoogleBenchmarkTest", "PythonBinaryHostTest", "RustBinaryTest", "MoblyBinaryHostTest":
		return true
	}
	return false
}

func extractFromTestArg(val string, addInclude func(string)) {
	parts := strings.Split(cleanToken(val), ":")
	for i, p := range parts {
		if strings.Contains(p, "include-filter") {
			if i >= 1 && !isRunner(parts[0]) {
				addInclude(parts[0])
			}
			if i+1 < len(parts) {
				addInclude(parts[i+1])
			}
		}
	}
}

func extractTradefedFilters(ti *testInfo, targetGroups, extractedTests map[string]bool) (inc []string) {
	addInclude := func(val string) {
		if baseMod := extractBaseModuleName(val); baseMod != "" {
			extractedTests[baseMod] = true
			inc = append(inc, baseMod)
		}
	}

	for _, mod := range ti.TargetTestModules {
		addInclude(mod)
	}

	for _, opt := range ti.ExtraOptions {
		key := strings.TrimSpace(opt.Key)
		for _, val := range opt.Values {
			val = cleanToken(val)
			if val == "" {
				continue
			}
			switch key {
			case "test-mapping-test-group":
				targetGroups[val] = true
			case "include-filter", "include-filters", "module", "modules":
				addInclude(val)
			case "test-arg", "compatibility:test-arg":
				extractFromTestArg(val, addInclude)
			}
		}
	}

	return inc
}
