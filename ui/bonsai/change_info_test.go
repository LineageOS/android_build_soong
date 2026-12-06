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
	"strings"
	"testing"
)

func TestChangeInfoFlagParsing(t *testing.T) {
	tests := []struct {
		name string
		json string
		want pruningDirective
	}{
		{
			name: "enabled flag",
			json: `{"changes": [{"revisions": [{"patchSet": 1, "commit": {"commitMessage": "Test\n\nTEST_SUITE_PRUNING=true"}}]}]}`,
			want: pruningEnabled,
		},
		{
			name: "disabled flag (emergency killswitch)",
			json: `{"changes": [{"revisions": [{"patchSet": 1, "commit": {"commitMessage": "Test\n\nTEST_SUITE_PRUNING=false"}}]}]}`,
			want: pruningDisabled,
		},
		{
			name: "spaces around key and value",
			json: `{"changes": [{"revisions": [{"patchSet": 1, "commit": {"commitMessage": "Test\n\n  TEST_SUITE_PRUNING  =  true  "}}]}]}`,
			want: pruningEnabled,
		},
		{
			name: "lowercase key is ignored (case sensitive)",
			json: `{"changes": [{"revisions": [{"patchSet": 1, "commit": {"commitMessage": "Test\n\ntest_suite_pruning=true"}}]}]}`,
			want: pruningUnset,
		},
		{
			name: "patchset override: PS2 removes flag",
			json: `{
				"changes": [{
					"revisions": [
						{"patchSet": 1, "commit": {"commitMessage": "PS1\n\nTEST_SUITE_PRUNING=true"}},
						{"patchSet": 2, "commit": {"commitMessage": "PS2 clean"}}
					]
				}]
			}`,
			want: pruningUnset,
		},
		{
			name: "out-of-order revisions: latest patchset wins",
			json: `{
				"changes": [{
					"revisions": [
						{"patchSet": 2, "commit": {"commitMessage": "PS2\n\nTEST_SUITE_PRUNING=false"}},
						{"patchSet": 1, "commit": {"commitMessage": "PS1\n\nTEST_SUITE_PRUNING=true"}}
					]
				}]
			}`,
			want: pruningDisabled,
		},
		{
			name: "multi-change topic: false strictly dominates true",
			json: `{
				"changes": [
					{"revisions": [{"patchSet": 1, "commit": {"commitMessage": "Change 1\n\nTEST_SUITE_PRUNING=true"}}]},
					{"revisions": [{"patchSet": 1, "commit": {"commitMessage": "Change 2\n\nTEST_SUITE_PRUNING=false"}}]}
				]
			}`,
			want: pruningDisabled,
		},
		{
			name: "empty changes",
			json: `{"changes": []}`,
			want: pruningUnset,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var ci changeInfo
			if err := json.Unmarshal([]byte(tc.json), &ci); err != nil {
				t.Fatalf("Failed to unmarshal JSON: %v", err)
			}
			if got := getPruningDirectiveFromChangeInfo(&ci); got != tc.want {
				t.Errorf("getPruningDirectiveFromChangeInfo() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestExtractChangedFiles(t *testing.T) {
	data := []byte(`{
		"changes": [
			{
				"projectPath": "build/soong",
				"revisions": [
					{
						"patchSet": 1,
						"fileInfos": [{"path": "obsolete/file.go"}]
					},
					{
						"patchSet": 2,
						"fileInfos": [{"path": "ui/bonsai/types.go"}]
					}
				]
			},
			{
				"project": "platform/frameworks/base",
				"revisions": [
					{
						"patchSet": 1,
						"fileInfos": [{"path": "core/java/Foo.java"}]
					}
				]
			}
		]
	}`)
	var ci changeInfo
	if err := json.Unmarshal(data, &ci); err != nil {
		t.Fatalf("Failed to parse changeInfo: %v", err)
	}
	files := extractChangedFiles(&ci)
	expected := []string{
		"build/soong/ui/bonsai/types.go",
		"frameworks/base/core/java/Foo.java",
	}
	if !reflect.DeepEqual(files, expected) {
		t.Errorf("extractChangedFiles() = %v, expected %v", files, expected)
	}
}

func TestRunBonsaiGeneratorInvalidChangeInfo(t *testing.T) {
	tmpDir := t.TempDir()
	badCI := filepath.Join(tmpDir, "change_info.json")
	os.WriteFile(badCI, []byte(`{invalid json`), 0644)
	t.Setenv("CHANGE_INFO", badCI)

	config := &mockConfig{
		outDir: tmpDir,
	}
	ctx := &mockContext{}

	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Errorf("Expected RunBonsaiGenerator to panic via Fatalf on invalid CHANGE_INFO JSON")
			}
		}()
		RunBonsaiGenerator(ctx, config)
	}()
	if len(ctx.logged) == 0 || !strings.Contains(ctx.logged[len(ctx.logged)-1], "Failed to parse CHANGE_INFO") {
		t.Errorf("Expected RunBonsaiGenerator to log JSON error via Fatalf, got: %v", ctx.logged)
	}
}
