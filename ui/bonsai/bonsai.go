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
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/google/blueprint/pathtools"
)

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func writeFilterFile(config Config, content string) {
	pathtools.WriteFileIfChanged(filepath.Join(config.OutDir(), "bonsai_filter.txt"), []byte(content), 0644)
}

func writeSummary(config Config, summary BonsaiDebugSummary) {
	if config.Dist() || config.LogsDir() != "" {
		logDir := filepath.Join(config.LogsDir(), "bonsai")
		os.MkdirAll(logDir, 0755)
		if data, _ := json.MarshalIndent(summary, "", "  "); len(data) > 0 {
			pathtools.WriteFileIfChanged(filepath.Join(logDir, "bonsai_debug_summary.json"), data, 0644)
		}
	}
}

// BonsaiShouldRun returns true if the CHANGE_INFO environment variable is set.
func BonsaiShouldRun(config Config) bool {
	return os.Getenv("CHANGE_INFO") != ""
}

// RunGenerator is an alias for RunBonsaiGenerator for idiomatic usage.
func RunGenerator(ctx Context, config Config) {
	RunBonsaiGenerator(ctx, config)
}

// RunBonsaiGenerator parses Gerrit CHANGE_INFO and produces out/bonsai_filter.txt
func RunBonsaiGenerator(ctx Context, config Config) {
	if !BonsaiShouldRun(config) {
		writeFilterFile(config, BonsaiSentinelDisabled)
		return
	}

	ciPath := os.Getenv("CHANGE_INFO")
	data, err := os.ReadFile(ciPath)
	if err != nil {
		writeFilterFile(config, BonsaiSentinelDisabled)
		writeSummary(config, BonsaiDebugSummary{DisabledReason: "Could not read CHANGE_INFO file"})
		return
	}
	var ci changeInfo
	if err := json.Unmarshal(data, &ci); err != nil {
		writeFilterFile(config, BonsaiSentinelDisabled)
		writeSummary(config, BonsaiDebugSummary{DisabledReason: "Could not parse CHANGE_INFO"})
		if ctx != nil {
			ctx.Fatalf("[Bonsai] Failed to parse CHANGE_INFO JSON file at %s: %v", ciPath, err)
		}
		return
	}

	directive := getPruningDirectiveFromChangeInfo(&ci)
	if directive == pruningDisabled {
		writeFilterFile(config, BonsaiSentinelDisabled)
		writeSummary(config, BonsaiDebugSummary{DisabledReason: "Explicitly disabled via TEST_SUITE_PRUNING=false"})
		return
	}

	changedFiles := extractChangedFiles(&ci)
	if len(changedFiles) == 0 {
		writeFilterFile(config, BonsaiSentinelDisabled)
		writeSummary(config, BonsaiDebugSummary{DisabledReason: "CHANGE_INFO contained 0 changed files"})
		return
	}

	// Resolve test groups and CLI overrides from BUILD_CONTEXT.
	targetGroups := make(map[string]bool)
	extractedTests, visited := make(map[string]bool), make(map[string]bool)

	bcPath := os.Getenv("BUILD_CONTEXT")
	var includedFilters []string
	if bcPath != "" {
		if bcData, err := os.ReadFile(bcPath); err == nil {
			includedFilters = parseBuildContextFilters(ctx, bcData, targetGroups, extractedTests)
		}
	}
	if len(targetGroups) == 0 {
		targetGroups["presubmit"] = true
	}

	// Extract tests from TEST_MAPPINGs of changed directories.
	knownTMs := loadKnownTestMappings(config)
	var testMappingsFound []string
	tmSet := make(map[string]bool)
	for _, cf := range changedFiles {
		for _, tm := range getTestMappingPaths(cf, knownTMs) {
			if !tmSet[tm] {
				tmSet[tm] = true
				testMappingsFound = append(testMappingsFound, tm)
			}
		}
	}
	sort.Strings(testMappingsFound)

	for _, tm := range testMappingsFound {
		parseTestMappingFile(ctx, tm, targetGroups, extractedTests, visited)
	}

	// Scan all TEST_MAPPINGs across ALL groups in the repository.
	allTestMappingTests := make(map[string]bool)
	visitedAll := make(map[string]bool)
	for _, tm := range config.TestMappingFiles() {
		parseTestMappingFile(nil, tm, nil, allTestMappingTests, visitedAll)
	}

	// Differential denylist: all unselected tests across the repository.
	var denylist []string
	for t := range allTestMappingTests {
		if !extractedTests[t] {
			denylist = append(denylist, t)
		}
	}
	sort.Strings(denylist)

	// Write output filter file.
	enabled := directive == pruningEnabled
	if enabled {
		content := BonsaiSentinelDenylist + strings.Join(denylist, "\n")
		if len(denylist) > 0 {
			content += "\n"
		}
		writeFilterFile(config, content)
	} else {
		// Dry run mode
		writeFilterFile(config, BonsaiSentinelDisabled)
	}

	writeSummary(config, BonsaiDebugSummary{
		Active:            enabled,
		ChangedFiles:      changedFiles,
		TestMappingsFound: testMappingsFound,
		TestMappingGroups: sortedKeys(targetGroups),
		AllowlistedTests:  sortedKeys(extractedTests),
		IncludedFilters:   includedFilters,
		ExcludedFilters:   denylist,
	})
}
