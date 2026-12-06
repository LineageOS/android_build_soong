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
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	tests := []struct {
		name       string
		suiteIndex *SuiteIndex
		results    []FileResult
		moduleInfo map[string]bool
		wantEmpty  bool
		verify     func(t *testing.T, d Diagnostics)
	}{
		{
			name: "success",
			suiteIndex: &SuiteIndex{
				TestSuitesMap: map[string][]string{
					"MyValidTest": {"general-tests"},
					"AnotherTest": {"device-tests", "mts"},
				},
				EnabledMap: map[string]bool{
					"MyValidTest": true,
					"AnotherTest": true,
				},
			},
			results: []FileResult{
				{
					Path: "a/TEST_MAPPING",
					RawData: map[string]json.RawMessage{
						"presubmit":         json.RawMessage(`[{"name": "MyValidTest"}]`),
						"hwasan-postsubmit": json.RawMessage(`[{"name": "AnotherTest"}]`),
						"imports":           json.RawMessage(`[{"path": "b/path"}]`),
					},
				},
			},
			wantEmpty: true,
		},
		{
			name: "group level imports success",
			suiteIndex: &SuiteIndex{
				TestSuitesMap: map[string][]string{
					"MyValidTest": {"general-tests"},
				},
				EnabledMap: map[string]bool{
					"MyValidTest": true,
				},
			},
			results: []FileResult{
				{
					Path: "a/TEST_MAPPING",
					RawData: map[string]json.RawMessage{
						"presubmit": json.RawMessage(`[
							{"name": "MyValidTest"},
							{"imports": [{"path": "starfleet/enterprise"}]}
						]`),
					},
				},
			},
			moduleInfo: map[string]bool{
				"MyValidTest": true,
			},
			wantEmpty: true,
		},
		{
			name: "mainline bracket formatting success",
			suiteIndex: &SuiteIndex{
				TestSuitesMap: map[string][]string{"CtsGestureTestCases": {"general-tests"}},
				EnabledMap:    map[string]bool{"CtsGestureTestCases": true},
			},
			results: []FileResult{
				{
					Path: "a/TEST_MAPPING",
					RawData: map[string]json.RawMessage{
						"presubmit": json.RawMessage(`[{"name": "CtsGestureTestCases[com.google.android.ipsec.apex]"}]`),
					},
				},
			},
			wantEmpty: true,
		},
		{
			name: "non existent module bypassed without module info",
			suiteIndex: &SuiteIndex{
				TestSuitesMap: map[string][]string{"MyValidTest": {"general-tests"}},
				EnabledMap:    map[string]bool{"MyValidTest": true},
			},
			results: []FileResult{
				{
					Path: "a/TEST_MAPPING",
					RawData: map[string]json.RawMessage{
						"presubmit": json.RawMessage(`[{"name": "MyValidTest"}, {"name": "FakeTestModule"}]`),
					},
				},
			},
			wantEmpty: true,
		},
		{
			name: "non existent module fallback warning WITH module info",
			suiteIndex: &SuiteIndex{
				TestSuitesMap: map[string][]string{"MyValidTest": {"general-tests"}},
				EnabledMap:    map[string]bool{"MyValidTest": true},
			},
			results: []FileResult{
				{
					Path: "a/TEST_MAPPING",
					RawData: map[string]json.RawMessage{
						"presubmit": json.RawMessage(`[{"name": "MyValidTest"}, {"name": "FakeTestModule"}]`),
					},
				},
			},
			moduleInfo: map[string]bool{
				"MyValidTest": true,
			},
			wantEmpty: false,
			verify: func(t *testing.T, d Diagnostics) {
				fd, exists := d.FileIssues["a/TEST_MAPPING"]
				if !exists {
					t.Fatalf("expected issues under 'a/TEST_MAPPING'")
				}
				if len(fd.NonExistent) != 1 {
					t.Errorf("expected 1 non-existent module error, got %d", len(fd.NonExistent))
				}
				if fd.NonExistent[0] != `"FakeTestModule"` {
					t.Errorf("expected FakeTestModule in NonExistent, got %q", fd.NonExistent[0])
				}
			},
		},
		{
			name: "exists but not in a test suite",
			suiteIndex: &SuiteIndex{
				TestSuitesMap: map[string][]string{},
				EnabledMap:    map[string]bool{"libcutils": true},
			},
			results: []FileResult{
				{
					Path: "a/TEST_MAPPING",
					RawData: map[string]json.RawMessage{
						"presubmit": json.RawMessage(`[{"name": "libcutils"}]`),
					},
				},
			},
			wantEmpty: false,
			verify: func(t *testing.T, d Diagnostics) {
				fd, exists := d.FileIssues["a/TEST_MAPPING"]
				if !exists {
					t.Fatalf("expected issues under 'a/TEST_MAPPING'")
				}
				if len(fd.NoSuites) != 1 {
					t.Fatalf("expected 1 no-suites error, got %d", len(fd.NoSuites))
				}
				if !strings.Contains(fd.NoSuites[0], `"libcutils"`) {
					t.Errorf("expected error to contain libcutils, got %q", fd.NoSuites[0])
				}
			},
		},
		{
			name: "exists but zero test suites array",
			suiteIndex: &SuiteIndex{
				TestSuitesMap: map[string][]string{"libg3a.coordinator_test": {}},
				EnabledMap:    map[string]bool{"libg3a.coordinator_test": true},
			},
			results: []FileResult{
				{
					Path: "a/TEST_MAPPING",
					RawData: map[string]json.RawMessage{
						"presubmit": json.RawMessage(`[{"name": "libg3a.coordinator_test"}]`),
					},
				},
			},
			wantEmpty: false,
			verify: func(t *testing.T, d Diagnostics) {
				fd := d.FileIssues["a/TEST_MAPPING"]
				if len(fd.NoSuites) != 1 || !strings.Contains(fd.NoSuites[0], `"libg3a.coordinator_test"`) {
					t.Errorf("expected libg3a.coordinator_test in no suites, got %+v", fd.NoSuites)
				}
			},
		},
		{
			name:       "parsing error propagated",
			suiteIndex: &SuiteIndex{},
			results: []FileResult{
				{
					Path: "bad/TEST_MAPPING",
					Err:  fmt.Errorf("invalid character 'x'"),
				},
			},
			wantEmpty: false,
			verify: func(t *testing.T, d Diagnostics) {
				fd := d.FileIssues["bad/TEST_MAPPING"]
				if !strings.Contains(fd.ParsingError, "invalid character 'x'") {
					t.Errorf("expected parsing error to contain character 'x', got %q", fd.ParsingError)
				}
			},
		},
		{
			name:       "empty test name error",
			suiteIndex: &SuiteIndex{},
			results: []FileResult{
				{
					Path: "a/TEST_MAPPING",
					RawData: map[string]json.RawMessage{
						"presubmit": json.RawMessage(`[{"name": ""}]`),
					},
				},
			},
			wantEmpty: false,
			verify: func(t *testing.T, d Diagnostics) {
				fd := d.FileIssues["a/TEST_MAPPING"]
				if len(fd.NonExistent) != 1 {
					t.Errorf("expected 1 non-existent error, got %d", len(fd.NonExistent))
				}
				if fd.NonExistent[0] != `""` {
					t.Errorf("expected empty name in NonExistent, got %q", fd.NonExistent[0])
				}
			},
		},
		{
			name: "non existent spelling typo suggestion error",
			suiteIndex: &SuiteIndex{
				TestSuitesMap: map[string][]string{
					"CtsGestureTestCases":   {"general-tests"},
					"CtsGestureTestCasesV2": {"general-tests"},
				},
				EnabledMap: map[string]bool{
					"CtsGestureTestCases":   true,
					"CtsGestureTestCasesV2": true,
				},
			},
			results: []FileResult{
				{
					Path: "a/TEST_MAPPING",
					RawData: map[string]json.RawMessage{
						"presubmit": json.RawMessage(`[{"name": "CtsGetureTestCases"}]`),
					},
				},
			},
			moduleInfo: map[string]bool{
				"CtsGestureTestCases": true,
			},
			wantEmpty: false,
			verify: func(t *testing.T, d Diagnostics) {
				fd := d.FileIssues["a/TEST_MAPPING"]
				if len(fd.NonExistent) != 1 {
					t.Fatalf("expected 1 non-existent error, got %d", len(fd.NonExistent))
				}
				expected := `"CtsGetureTestCases" (did you mean "CtsGestureTestCases" or "CtsGestureTestCasesV2"?)`
				if !strings.Contains(fd.NonExistent[0], expected) {
					t.Errorf("expected error %q, got %q", expected, fd.NonExistent[0])
				}
			},
		},
		{
			name: "module info pruned bypass and typo fail",
			suiteIndex: &SuiteIndex{
				TestSuitesMap: map[string][]string{},
				EnabledMap:    map[string]bool{},
			},
			results: []FileResult{
				{
					Path: "a/TEST_MAPPING",
					RawData: map[string]json.RawMessage{
						"presubmit": json.RawMessage(`[{"name": "CameraAppALPESmokeTestCases"}, {"name": "TrueTypoModule"}]`),
					},
				},
			},
			moduleInfo: map[string]bool{
				"CameraAppALPESmokeTestCases": true,
			},
			wantEmpty: false,
			verify: func(t *testing.T, d Diagnostics) {
				fd := d.FileIssues["a/TEST_MAPPING"]
				if len(fd.NonExistent) != 1 || fd.NonExistent[0] != `"TrueTypoModule"` {
					t.Errorf("expected TrueTypoModule in NonExistent errors, got %+v", fd.NonExistent)
				}
			},
		},
		{
			name: "module exists but is disabled",
			suiteIndex: &SuiteIndex{
				TestSuitesMap: map[string][]string{}, // Not in Modules because disabled
				EnabledMap: map[string]bool{
					"MyDisabledTest": false, // Exists but disabled
				},
			},
			results: []FileResult{
				{
					Path: "a/TEST_MAPPING",
					RawData: map[string]json.RawMessage{
						"presubmit": json.RawMessage(`[{"name": "MyDisabledTest"}]`),
					},
				},
			},
			wantEmpty: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := validate(tc.suiteIndex, tc.results, tc.moduleInfo)
			if got.IsEmpty() != tc.wantEmpty {
				t.Errorf("validate() IsEmpty = %v, want %v", got.IsEmpty(), tc.wantEmpty)
			}
			if tc.verify != nil {
				tc.verify(t, got)
			}
		})
	}
}

func TestLevenshteinDistance(t *testing.T) {
	tests := []struct {
		s, t string
		want int
	}{
		{s: "", t: "", want: 0},
		{s: "a", t: "", want: 1},
		{s: "", t: "a", want: 1},
		{s: "abc", t: "abc", want: 0},
		{s: "kitten", t: "sitting", want: 3},
		{s: "flaw", t: "lawn", want: 2},
		{s: "CtsGestureTestCases", t: "CtsGetureTestCases", want: 1},
	}

	for _, tc := range tests {
		t.Run(fmt.Sprintf("%q vs %q", tc.s, tc.t), func(t *testing.T) {
			var prev, curr []int
			if got := levenshteinDistance(tc.s, tc.t, &prev, &curr); got != tc.want {
				t.Errorf("levenshteinDistance(%q, %q) = %d, want %d", tc.s, tc.t, got, tc.want)
			}
		})
	}
}

func TestFindClosestTestModules_AdaptiveThresholds(t *testing.T) {
	modules := map[string][]string{
		"abc":    {},
		"abcdef": {},
		"abcde":  {},
	}

	// Target "abx" (len 3): short limit < 4, threshold is 1.
	// Distance to "abc" is 1 (<= 1), so "abc" should be suggested.
	s1 := findClosestTestModules("abx", modules)
	if !slices.Equal(s1, []string{"abc"}) {
		t.Errorf("suggestions for abx = %v, want [abc]", s1)
	}

	// Target "axx" (len 3): short limit < 4, threshold is 1.
	// Distance to "abc" is 2 (> 1), so "abc" should NOT be suggested.
	s2 := findClosestTestModules("axx", modules)
	if len(s2) != 0 {
		t.Errorf("suggestions for axx = %v, want []", s2)
	}

	// Target "abcxx" (len 5): medium limit < 6, threshold is 2.
	// Distance to "abc" and "abcde" is 2 (<= 2), so both should be suggested.
	s3 := findClosestTestModules("abcxx", modules)
	if !slices.Equal(s3, []string{"abc", "abcde"}) {
		t.Errorf("suggestions for abcxx = %v, want [abc abcde]", s3)
	}
}

func TestStripComments(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name: "standard and inline comments",
			input: `{
		// This is a line comment
		"key": "value", // inline comment
		/* This is a
		   block comment */
		"url": "http://example.com/path",
		"escaped_quotes": "hello \"//world\" inside"
	}`,
			expected: `{

		"key": "value",

		"url": "http://example.com/path",
		"escaped_quotes": "hello \"//world\" inside"
	}`,
		},
		{
			name: "comments within strings must be preserved",
			input: `{
				"text": "This // is not a comment",
				"block": "This /* is not */ a block comment"
			}`,
			expected: `{
				"text": "This // is not a comment",
				"block": "This /* is not */ a block comment"
			}`,
		},
		{
			name: "nested brackets and backslashes inside string value",
			input: `{
				"escaped": "value with \\\" escaped quote inside",
				"comment": "not active // here"
			}`,
			expected: `{
				"escaped": "value with \\\" escaped quote inside",
				"comment": "not active // here"
			}`,
		},
		{
			name:     "trailing escaped backslash",
			input:    `{"path": "foo\\"}`,
			expected: `{"path": "foo\\"}`,
		},
		{
			name:     "unclosed block comment at EOF",
			input:    `{"a": 1} /* unclosed comment`,
			expected: `{"a": 1} `,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			actual := string(stripComments([]byte(tc.input)))
			normActual := trimTrailingWhitespace(actual)
			normExpected := trimTrailingWhitespace(tc.expected)
			if normActual != normExpected {
				t.Errorf("expected: %q\ngot: %q", normExpected, normActual)
			}
		})
	}
}

func TestLoadModuleInfoKeys(t *testing.T) {
	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "module-info.json")

	content := `{
		"CtsGestureTestCases": {
			"class": ["JAVA_LIBRARIES"],
			"path": ["cts/tests/gesture"]
		},
		"libcutils": {
			"class": ["SHARED_LIBRARIES"],
			"path": ["system/core/libcutils"]
		}
	}`

	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("failed to write temp module-info: %v", err)
	}

	keys, err := loadModuleInfoKeys(path)
	if err != nil {
		t.Fatalf("loadModuleInfoKeys failed: %v", err)
	}

	if len(keys) != 2 {
		t.Errorf("expected 2 keys, got %d: %+v", len(keys), keys)
	}

	if !keys["CtsGestureTestCases"] || !keys["libcutils"] {
		t.Errorf("missing expected keys in result: %+v", keys)
	}
}

func TestRun(t *testing.T) {
	tempDir := t.TempDir()

	// 1. Setup files
	suiteIndexFile := filepath.Join(tempDir, "suite_index.json")
	suiteIndexData := SuiteIndex{
		TestSuitesMap: map[string][]string{"MyValidTest": {"general-tests"}},
		EnabledMap:    map[string]bool{"MyValidTest": true},
	}
	indexBytes, _ := json.Marshal(suiteIndexData)
	_ = os.WriteFile(suiteIndexFile, indexBytes, 0644)

	testMappingFile := filepath.Join(tempDir, "TEST_MAPPING")
	testMappingContent := `{"presubmit": [{"name": "MyValidTest"}]}`
	_ = os.WriteFile(testMappingFile, []byte(testMappingContent), 0644)

	fileListFile := filepath.Join(tempDir, "TEST_MAPPING.list")
	_ = os.WriteFile(fileListFile, []byte(testMappingFile+"\n"), 0644)

	stampFile := filepath.Join(tempDir, "stamp")
	depFile := filepath.Join(tempDir, "depfile.d")

	// 2. Run happy path
	var stdout, stderr bytes.Buffer
	args := []string{
		"--file-list", fileListFile,
		"--suite-index", suiteIndexFile,
		"--stamp", stampFile,
		"--depfile", depFile,
	}

	err := run(args, &stdout, &stderr)
	if err != nil {
		t.Fatalf("run returned unexpected error: %v", err)
	}

	// Verify stamp exists
	if _, err := os.Stat(stampFile); os.IsNotExist(err) {
		t.Errorf("expected stamp file to be touched")
	}

	// Verify depfile exists
	if _, err := os.Stat(depFile); os.IsNotExist(err) {
		t.Errorf("expected depfile to be created")
	}

	// 3. Run with typo error (should print warning but succeed)
	badTestMappingFile := filepath.Join(tempDir, "BAD_TEST_MAPPING")
	badTestMappingContent := `{"presubmit": [{"name": "MyValdTest"}]}` // Spelling typo!
	_ = os.WriteFile(badTestMappingFile, []byte(badTestMappingContent), 0644)
	_ = os.WriteFile(fileListFile, []byte(badTestMappingFile+"\n"), 0644)

	moduleInfoFile := filepath.Join(tempDir, "module-info.json")
	moduleInfoContent := `{"MyValidTest": {}}`
	_ = os.WriteFile(moduleInfoFile, []byte(moduleInfoContent), 0644)

	argsWithTypo := []string{
		"--file-list", fileListFile,
		"--suite-index", suiteIndexFile,
		"--module-info", moduleInfoFile,
		"--stamp", stampFile,
	}

	var errStdout, errStderr bytes.Buffer
	err = run(argsWithTypo, &errStdout, &errStderr)
	if err != nil {
		t.Errorf("expected run to succeed with typo under warning mode, got error: %v", err)
	}

	if !strings.Contains(errStdout.String(), "TEST_MAPPING Validation Warnings") {
		t.Errorf("expected stdout validation warnings report for typo, got:\n%s", errStdout.String())
	}
}

func trimTrailingWhitespace(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t\r")
	}
	return strings.Join(lines, "\n")
}
