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

import "encoding/json"

// TestConfig represents the structured JSON config schema of individual test entries.
type TestConfig struct {
	Name string `json:"name"`
}

// SuiteIndex holds the Soong-generated test-to-suites index structure.
type SuiteIndex struct {
	TestSuitesMap map[string][]string `json:"test_suites_map"`
	EnabledMap    map[string]bool     `json:"enabled_map"`
}

// FileResult wraps parallel parsing results.
type FileResult struct {
	Path    string
	RawData map[string]json.RawMessage
	Err     error
}

// FileDiagnostics represents file-grouped validation issues.
type FileDiagnostics struct {
	ParsingError    string   // syntax parsing error if any
	EmptyNamesCount int      // count of empty test name blocks
	NonExistent     []string // modules not in codebase (actual spelling typos intended to FAIL the build in the future)
	NoSuites        []string // exists in codebase but belongs to zero test suites
}

// IsEmpty returns true if the file contains any build-blocking validation errors.
// Unresolved warnings do not block the build.
func (fd *FileDiagnostics) IsEmpty() bool {
	return fd.ParsingError == "" &&
		fd.EmptyNamesCount == 0 &&
		len(fd.NonExistent) == 0 &&
		len(fd.NoSuites) == 0
}

// FileDiagnosticsCount contains cumulative counts for a diagnostic run.
type FileDiagnosticsCount struct {
	ParsingErrors int
	EmptyNames    int
	NonExistent   int
	NoSuites      int
	Unresolved    int
}

// FileDiagnosticsCategory counts cumulative issues across all parsed files.
type FileDiagnosticsCategory struct {
	WarningCount int
	ErrorCount   int
	Counts       FileDiagnosticsCount
}

// Category returns structured categories.
func (d *Diagnostics) Category() FileDiagnosticsCategory {
	cat := FileDiagnosticsCategory{}
	for _, fd := range d.FileIssues {
		if fd.ParsingError != "" {
			cat.Counts.ParsingErrors++
			cat.ErrorCount++
		}
		if fd.EmptyNamesCount > 0 {
			cat.Counts.EmptyNames += fd.EmptyNamesCount
			cat.ErrorCount += fd.EmptyNamesCount
		}
		if len(fd.NonExistent) > 0 {
			cat.Counts.NonExistent += len(fd.NonExistent)
			cat.ErrorCount += len(fd.NonExistent)
		}
		if len(fd.NoSuites) > 0 {
			cat.Counts.NoSuites += len(fd.NoSuites)
			cat.ErrorCount += len(fd.NoSuites)
		}
	}
	return cat
}

// Diagnostics aggregates results across multiple scanned TEST_MAPPING files.
type Diagnostics struct {
	FileIssues map[string]*FileDiagnostics
}

// IsEmpty returns true if there are zero build-blocking validation errors across all files.
func (d *Diagnostics) IsEmpty() bool {
	if len(d.FileIssues) == 0 {
		return true
	}
	for _, fd := range d.FileIssues {
		if !fd.IsEmpty() {
			return false
		}
	}
	return true
}

// Size returns total count of diagnostics.
func (d *Diagnostics) Size() int {
	return len(d.FileIssues)
}
