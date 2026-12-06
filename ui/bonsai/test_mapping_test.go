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
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestStripComments(t *testing.T) {
	input := []byte(`{
		// single line comment
		"presubmit": [
			/* multi line comment */
			{"name": "foo_test"}
		]
	}`)
	clean := stripComments(input)
	var m map[string]interface{}
	if err := json.Unmarshal(clean, &m); err != nil {
		t.Fatalf("Failed to unmarshal stripped json: %v", err)
	}
}

func TestParseTestMappingFile(t *testing.T) {
	tmpDir := t.TempDir()
	subDir := filepath.Join(tmpDir, "sub")
	os.MkdirAll(subDir, 0755)

	os.WriteFile(filepath.Join(subDir, "TEST_MAPPING"), []byte(`{
		"presubmit": [
			{"name": "sub_test"}
		]
	}`), 0644)

	mainTM := filepath.Join(tmpDir, "TEST_MAPPING")
	os.WriteFile(mainTM, []byte(`{
		"presubmit": [
			{"name": "main_test"},
			{"name": "apex_test[com.google.android.sdkext.apex]"}
		],
		"mainline-presubmit": [
			{"name": "mainline_test"}
		],
		"presubmit-large": [
			{"name": "large_test"}
		],
		"postsubmit": [
			{"name": "ignored_postsubmit_test"}
		],
		"imports": [
			{"path": "`+subDir+`"}
		]
	}`), 0644)

	ctx := &mockContext{}
	targetGroups := map[string]bool{"presubmit": true, "mainline-presubmit": true, "presubmit-large": true}
	extractedTests := make(map[string]bool)
	visitedMappings := make(map[string]bool)

	parseTestMappingFile(ctx, mainTM, targetGroups, extractedTests, visitedMappings)

	expected := []string{"apex_test", "large_test", "main_test", "mainline_test", "sub_test"}
	var actual []string
	for testName := range extractedTests {
		actual = append(actual, testName)
	}
	sort.Strings(actual)

	if !reflect.DeepEqual(actual, expected) {
		t.Errorf("Expected extracted tests %v, got %v", expected, actual)
	}

	badTM := filepath.Join(tmpDir, "bad_TEST_MAPPING")
	os.WriteFile(badTM, []byte(`{invalid json`), 0644)
	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Errorf("Expected parseTestMappingFile to panic via Fatalf on invalid JSON")
			}
		}()
		parseTestMappingFile(ctx, badTM, targetGroups, make(map[string]bool), make(map[string]bool))
	}()
	if len(ctx.logged) == 0 || !strings.Contains(ctx.logged[len(ctx.logged)-1], "Failed to parse TEST_MAPPING") {
		t.Errorf("Expected parseTestMappingFile to log JSON error via Fatalf, got: %v", ctx.logged)
	}
}

func TestGetTestMappingPaths(t *testing.T) {
	rootTM := "TEST_MAPPING"
	pkgTM := filepath.Join("pkg", "TEST_MAPPING")

	changedFile := filepath.Join("pkg", "sub", "file.go")
	known := map[string]bool{pkgTM: true, rootTM: true}

	paths := getTestMappingPaths(changedFile, known)
	sort.Strings(paths)

	expected := []string{pkgTM, rootTM}
	sort.Strings(expected)

	if !reflect.DeepEqual(paths, expected) {
		t.Errorf("Expected paths %v, got %v", expected, paths)
	}
}

func TestLoadKnownTestMappings(t *testing.T) {
	config := &mockConfig{
		testMappingFiles: []string{"a/b/TEST_MAPPING", "c/TEST_MAPPING"},
	}
	known := loadKnownTestMappings(config)
	if len(known) != 2 || !known["a/b/TEST_MAPPING"] || !known["c/TEST_MAPPING"] {
		t.Errorf("Expected known test mappings map from config, got %v", known)
	}
}

func TestTestMappingGroupFiltering(t *testing.T) {
	tmpDir := t.TempDir()
	tmPath := filepath.Join(tmpDir, "TEST_MAPPING")
	os.WriteFile(tmPath, []byte(`{
		"presubmit": [
			{"name": "ModCommon"},
			{"name": "ModPresubmitOnly"}
		],
		"sysui-unit-test": [
			{"name": "ModCommon"},
			{"name": "ModSysuiOnly"}
		],
		"postsubmit": [
			{"name": "ModPostsubmit"}
		]
	}`), 0644)

	ctx := &mockContext{}
	targetGroups := map[string]bool{"presubmit": true, "sysui-unit-test": true}
	extractedTests := make(map[string]bool)
	visited := make(map[string]bool)

	parseTestMappingFile(ctx, tmPath, targetGroups, extractedTests, visited)

	expected := []string{"ModCommon", "ModPresubmitOnly", "ModSysuiOnly"}
	var actual []string
	for k := range extractedTests {
		actual = append(actual, k)
	}
	sort.Strings(actual)

	if !reflect.DeepEqual(actual, expected) {
		t.Errorf("Expected extracted %v, got %v", expected, actual)
	}
	if extractedTests["ModPostsubmit"] {
		t.Errorf("Expected ModPostsubmit to be excluded because postsubmit was not in targetGroups")
	}
}
