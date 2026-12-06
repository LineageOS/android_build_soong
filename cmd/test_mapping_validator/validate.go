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

package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

const importsKey = "imports"

// validate traverses all parsed results and verifies module existence and suite memberships,
// returning a Diagnostics struct populated with file-grouped issues.
// If moduleInfo is provided, validates test presence using the whole workspace metadata.
func validate(suiteIndex *SuiteIndex, results []FileResult, moduleInfo map[string]bool) Diagnostics {
	d := Diagnostics{
		FileIssues: make(map[string]*FileDiagnostics),
	}

	for _, result := range results {
		fd := &FileDiagnostics{}

		if result.Err != nil {
			fd.ParsingError = result.Err.Error()
			d.FileIssues[result.Path] = fd
			continue
		}

		if result.RawData == nil {
			continue
		}

		var errs []string
		// Iterate through all configured groups dynamically
		for key, rawVal := range result.RawData {
			if key == importsKey {
				continue
			}

			// Any key that is not "imports" is a list of test configurations
			var rawTests []json.RawMessage
			if err := json.Unmarshal(rawVal, &rawTests); err != nil {
				errs = append(errs, fmt.Sprintf("failed to parse test group %q: %v", key, err))
				continue
			}

			for _, rawTest := range rawTests {
				var inspect map[string]json.RawMessage
				if err := json.Unmarshal(rawTest, &inspect); err == nil {
					if _, hasImports := inspect["imports"]; hasImports {
						// This is a group-level imports config element, skip module-info verification.
						continue
					}
				}

				// Otherwise, unmarshal and validate as a standard TestConfig
				var test TestConfig
				if err := json.Unmarshal(rawTest, &test); err != nil {
					errs = append(errs, fmt.Sprintf("failed to parse test entry in group %q: %v", key, err))
					continue
				}
				validateTestEntry(test, suiteIndex, moduleInfo, fd)
			}
		}

		if len(errs) > 0 {
			fd.ParsingError = strings.Join(errs, "; ")
		}

		// Record issues if the file contains any.
		if !fd.IsEmpty() {
			d.FileIssues[result.Path] = fd
		}
	}
	return d
}

// validateTestEntry checks the existence and suite mapping for a single test config entry.
func validateTestEntry(test TestConfig, suiteIndex *SuiteIndex, moduleInfo map[string]bool, fd *FileDiagnostics) {
	testModuleName, _, _ := strings.Cut(test.Name, "[")
	if testModuleName == "" {
		fd.NonExistent = append(fd.NonExistent, `""`)
		return
	}
	suites, hasSuites := suiteIndex.TestSuitesMap[testModuleName]
	if !hasSuites {
		enabled, exists := suiteIndex.EnabledMap[testModuleName]
		if exists && !enabled {
			// Disabled modules don't export their test suites; skip the check.
			return
		}
		if !exists {
			// We can only check for non-existent modules if we have the full workspace module-info.json.
			// Without it, target modules on host-only builds would be falsely flagged as non-existent.
			if len(moduleInfo) == 0 {
				return
			}

			if moduleInfo[testModuleName] {
				// Physically exists on disk but pruned/disabled in this product configuration!
				return
			}

			// Find suggestions against active compiled test modules
			suggestions := findClosestTestModules(testModuleName, suiteIndex.TestSuitesMap)
			if len(suggestions) > 0 {
				// Possible typo detected.
				fd.NonExistent = append(fd.NonExistent, fmt.Sprintf("%q (did you mean %s?)", test.Name, formatSuggestions(suggestions)))
			} else {
				// Could not find the test module.
				fd.NonExistent = append(fd.NonExistent, fmt.Sprintf("%q", test.Name))
			}
			return
		}
	}

	if len(suites) == 0 {
		fd.NoSuites = append(fd.NoSuites, fmt.Sprintf("%q", test.Name))
	}
}
