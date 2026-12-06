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
	"reflect"
	"testing"

	"github.com/google/blueprint/pathtools"
)

func TestDecodeGlobFile(t *testing.T) {
	globs := []pathtools.GlobResult{
		{
			Args: pathtools.GlobArgs{
				Pattern:                "a/*.go",
				Excludes:               []string{"a/exclude.go"},
				Follow:                 pathtools.FollowSymlinks,
				FilterDanglingSymlinks: true,
			},
			Matches: []string{"a/1.go", "a/2.go"},
			Deps:    []string{"a/1.go", "a/2.go", "a/exclude.go"},
		},
	}

	buf := &bytes.Buffer{}
	if err := pathtools.WriteGlobFile(buf, globs); err != nil {
		t.Fatalf("failed to write glob file: %s", err)
	}

	t.Run("text format", func(t *testing.T) {
		out := &bytes.Buffer{}
		if err := decodeGlobFile(bytes.NewReader(buf.Bytes()), out, false); err != nil {
			t.Fatalf("decodeGlobFile failed: %s", err)
		}

		expected := `Pattern: a/*.go
Excludes: [a/exclude.go]
Follow: FollowSymlinks
FilterDanglingSymlinks: true
ExpandBraces: false
Matches:
  a/1.go
  a/2.go
Deps:
  a/1.go
  a/2.go
  a/exclude.go
`
		if out.String() != expected {
			t.Errorf("expected:\n%s\ngot:\n%s", expected, out.String())
		}
	})

	t.Run("JSON format", func(t *testing.T) {
		out := &bytes.Buffer{}
		if err := decodeGlobFile(bytes.NewReader(buf.Bytes()), out, true); err != nil {
			t.Fatalf("decodeGlobFile failed: %s", err)
		}

		var decoded []pathtools.GlobResult
		if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
			t.Fatalf("failed to unmarshal JSON output: %s. Output was:\n%s", err, out.String())
		}

		if !reflect.DeepEqual(decoded, globs) {
			t.Errorf("expected decoded JSON to match original globs. Got:\n%+v\nExpected:\n%+v", decoded, globs)
		}
	})
}
