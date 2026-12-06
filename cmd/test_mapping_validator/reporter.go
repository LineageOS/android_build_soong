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
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// printDiagnostics prints a beautifully structured report grouped by TEST_MAPPING file path.
func printDiagnostics(out io.Writer, header string, d Diagnostics) {
	category := d.Category()
	totalIssues := category.ErrorCount + category.WarningCount

	if totalIssues == 0 {
		fmt.Fprintln(out, "\n====================================================")
		fmt.Fprintln(out, "TEST_MAPPING Validation PASSED: No issues found.!")
		fmt.Fprintln(out, "====================================================")
		return
	}

	fmt.Fprintln(out, "\n====================================================")
	fmt.Fprintf(out, "%s (%d issues detected%s):\n", header, totalIssues, formatSummary(category))

	// Sort the file paths to keep outputs deterministic
	var filePaths []string
	for path := range d.FileIssues {
		filePaths = append(filePaths, path)
	}
	sort.Strings(filePaths)

	const printLimit = 50
	printedCount := 0
	for _, path := range filePaths {
		fd := d.FileIssues[path]
		if fd.IsEmpty() {
			continue
		}

		if printedCount >= printLimit {
			fmt.Fprintf(out, "\n  ... and %d more files with issues\n", len(filePaths)-printedCount)
			break
		}

		fmt.Fprintf(out, "\n  File: %s\n", path)
		printedCount++

		if fd.ParsingError != "" {
			fmt.Fprintf(out, "    - [Syntax Error] Failed to parse JSON: %s\n", fd.ParsingError)
			continue // syntax error blocks other validations
		}

		if fd.EmptyNamesCount > 0 {
			fmt.Fprintf(out, "    - [Empty Names] Contains %d test block(s) with empty test name \"\"\n", fd.EmptyNamesCount)
		}

		if len(fd.NonExistent) > 0 {
			fmt.Fprintln(out, "    - [Non-Existent Modules] References test module not found in codebase:")
			for _, m := range fd.NonExistent {
				fmt.Fprintf(out, "        * %s\n", m)
			}
		}

		if len(fd.NoSuites) > 0 {
			fmt.Fprintln(out, "    - [Missing Test Suites] References module which exists but belongs to zero test suites (missing test_suites in Android.bp?):")
			for _, m := range fd.NoSuites {
				fmt.Fprintf(out, "        * %s\n", m)
			}
		}
	}

	fmt.Fprintln(out, "====================================================")
}

// formatSummary returns a concise list of non-zero counts for each category.
func formatSummary(category FileDiagnosticsCategory) string {
	var parts []string

	if category.Counts.ParsingErrors > 0 {
		parts = append(parts, fmt.Sprintf("%d syntax errors", category.Counts.ParsingErrors))
	}
	if category.Counts.EmptyNames > 0 {
		parts = append(parts, fmt.Sprintf("%d empty names", category.Counts.EmptyNames))
	}
	if category.Counts.NonExistent > 0 {
		parts = append(parts, fmt.Sprintf("%d non-existent modules", category.Counts.NonExistent))
	}
	if category.Counts.NoSuites > 0 {
		parts = append(parts, fmt.Sprintf("%d modules missing suites", category.Counts.NoSuites))
	}
	if category.Counts.Unresolved > 0 {
		parts = append(parts, fmt.Sprintf("%d unresolved warnings", category.Counts.Unresolved))
	}

	if len(parts) == 0 {
		return ""
	}
	return ": " + strings.Join(parts, ", ")
}

// writeStamp writes the validation report to the stamp file.
func writeStamp(path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, content, 0644)
}

// writeDepfile generates a standard Ninja dependency file (.d).
func writeDepfile(depfile string, stamp string, inputs []string) error {
	if err := os.MkdirAll(filepath.Dir(depfile), 0755); err != nil {
		return err
	}
	file, err := os.Create(depfile)
	if err != nil {
		return err
	}
	defer file.Close()

	// Format: stamp: file1 file2 file3 ...
	_, err = io.WriteString(file, fmt.Sprintf("%s : %s\n", stamp, strings.Join(inputs, " ")))
	return err
}
