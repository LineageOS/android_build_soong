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
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBonsaiShouldRun(t *testing.T) {
	t.Setenv("CHANGE_INFO", "/tmp/change_info.json")
	config := &mockConfig{}
	if !BonsaiShouldRun(config) {
		t.Errorf("Expected BonsaiShouldRun to be true when CHANGE_INFO is set")
	}

	t.Setenv("CHANGE_INFO", "")
	if BonsaiShouldRun(config) {
		t.Errorf("Expected BonsaiShouldRun to be false when CHANGE_INFO is empty")
	}
}

func TestRunBonsaiGeneratorInactive(t *testing.T) {
	tmpDir := t.TempDir()
	config := &mockConfig{outDir: tmpDir}
	ctx := &mockContext{}

	t.Setenv("CHANGE_INFO", "")
	RunBonsaiGenerator(ctx, config)

	filterFile := filepath.Join(tmpDir, "bonsai_filter.txt")
	data, err := os.ReadFile(filterFile)
	if err != nil || string(data) != "#DISABLED\n" {
		t.Errorf("Expected #DISABLED\\n, got error: %v, content: %s", err, string(data))
	}
}

func TestRunBonsaiGeneratorExplicitlyDisabled(t *testing.T) {
	tmpDir := t.TempDir()
	ciPath := filepath.Join(tmpDir, "change_info.json")
	os.WriteFile(ciPath, []byte(`{
		"changes": [{
			"projectPath": "frameworks/base",
			"revisions": [{
				"patchSet": 1,
				"commit": {"commitMessage": "Revert change\n\nTEST_SUITE_PRUNING=false"},
				"fileInfos": [{"path": "core/java/Foo.java"}]
			}]
		}]
	}`), 0644)
	t.Setenv("CHANGE_INFO", ciPath)

	logsDir := filepath.Join(tmpDir, "logs")
	config := &mockConfig{
		outDir: tmpDir,
		logsDir: logsDir,
	}
	ctx := &mockContext{}

	RunBonsaiGenerator(ctx, config)

	filterFile := filepath.Join(tmpDir, "bonsai_filter.txt")
	data, err := os.ReadFile(filterFile)
	if err != nil || string(data) != "#DISABLED\n" {
		t.Errorf("Expected #DISABLED\\n on killswitch, got: %s", string(data))
	}
}

func TestRunBonsaiGeneratorDifferentialDenylist(t *testing.T) {
	tmpDir := t.TempDir()
	t.Chdir(tmpDir)

	// Create test mapping in changed dir
	changedTM := "frameworks/base/TEST_MAPPING"
	os.MkdirAll(filepath.Dir(changedTM), 0755)
	os.WriteFile(changedTM, []byte(`{
		"presubmit": [{"name": "RelevantTest"}]
	}`), 0644)

	// Create test mapping in untouched dir
	untouchedTM := "packages/apps/Settings/TEST_MAPPING"
	os.MkdirAll(filepath.Dir(untouchedTM), 0755)
	os.WriteFile(untouchedTM, []byte(`{
		"presubmit": [{"name": "UntouchedTest"}],
		"postsubmit": [{"name": "PostsubmitTest"}]
	}`), 0644)

	ciPath := filepath.Join(tmpDir, "change_info.json")
	os.WriteFile(ciPath, []byte(`{
		"changes": [{
			"projectPath": "frameworks/base",
			"revisions": [{
				"patchSet": 1,
				"commit": {"commitMessage": "Test feature\n\nTEST_SUITE_PRUNING=true"},
				"fileInfos": [{"path": "core/java/Foo.java"}]
			}]
		}]
	}`), 0644)
	t.Setenv("CHANGE_INFO", ciPath)

	logsDir := filepath.Join(tmpDir, "logs")
	config := &mockConfig{
		outDir: tmpDir,
		logsDir:          logsDir,
		testMappingFiles: []string{changedTM, untouchedTM},
	}
	ctx := &mockContext{}

	RunBonsaiGenerator(ctx, config)

	filterFile := filepath.Join(tmpDir, "bonsai_filter.txt")
	data, err := os.ReadFile(filterFile)
	if err != nil {
		t.Fatalf("Failed to read filter file: %v", err)
	}

	expectedContent := "#MODE:DENYLIST\nPostsubmitTest\nUntouchedTest\n"
	if string(data) != expectedContent {
		t.Errorf("Expected filter content %q, got %q", expectedContent, string(data))
	}
}

func TestRunBonsaiGeneratorDryRun(t *testing.T) {
	tmpDir := t.TempDir()
	t.Chdir(tmpDir)

	changedTM := "frameworks/base/TEST_MAPPING"
	os.MkdirAll(filepath.Dir(changedTM), 0755)
	os.WriteFile(changedTM, []byte(`{"presubmit": [{"name": "RelevantTest"}]}`), 0644)

	untouchedTM := "packages/apps/Settings/TEST_MAPPING"
	os.MkdirAll(filepath.Dir(untouchedTM), 0755)
	os.WriteFile(untouchedTM, []byte(`{"presubmit": [{"name": "UntouchedTest"}]}`), 0644)

	ciPath := filepath.Join(tmpDir, "change_info.json")
	// Commit message without TEST_SUITE_PRUNING -> Dry run mode
	os.WriteFile(ciPath, []byte(`{
		"changes": [{
			"projectPath": "frameworks/base",
			"revisions": [{
				"patchSet": 1,
				"commit": {"commitMessage": "Regular commit message"},
				"fileInfos": [{"path": "core/java/Foo.java"}]
			}]
		}]
	}`), 0644)
	t.Setenv("CHANGE_INFO", ciPath)

	logsDir := filepath.Join(tmpDir, "logs")
	config := &mockConfig{
		outDir: tmpDir,
		logsDir:          logsDir,
		testMappingFiles: []string{changedTM, untouchedTM},
	}
	ctx := &mockContext{}

	RunBonsaiGenerator(ctx, config)

	// OutDir should have #DISABLED\n
	filterFile := filepath.Join(tmpDir, "bonsai_filter.txt")
	data, err := os.ReadFile(filterFile)
	if err != nil || string(data) != "#DISABLED\n" {
		t.Errorf("Expected #DISABLED\\n in outDir during dry-run, got: %s", string(data))
	}

	// LogsDir should have bonsai_debug_summary.json with excluded filters
	summaryFile := filepath.Join(logsDir, "bonsai", "bonsai_debug_summary.json")
	sumData, err := os.ReadFile(summaryFile)
	if err != nil || !strings.Contains(string(sumData), "UntouchedTest") {
		t.Errorf("Expected debug summary containing UntouchedTest, got error: %v, content: %s", err, string(sumData))
	}
}

func TestRunBonsaiGeneratorZeroChangedFiles(t *testing.T) {
	tmpDir := t.TempDir()
	ciPath := filepath.Join(tmpDir, "change_info.json")
	os.WriteFile(ciPath, []byte(`{"changes": [{"revisions": [{"patchSet": 1, "commit": {"commitMessage": "Empty change"}, "fileInfos": []}]}]}`), 0644)
	t.Setenv("CHANGE_INFO", ciPath)

	config := &mockConfig{outDir: tmpDir}
	ctx := &mockContext{}

	RunBonsaiGenerator(ctx, config)

	filterFile := filepath.Join(tmpDir, "bonsai_filter.txt")
	data, err := os.ReadFile(filterFile)
	if err != nil || string(data) != "#DISABLED\n" {
		t.Errorf("Expected #DISABLED\\n on zero changed files, got: %s", string(data))
	}
}
