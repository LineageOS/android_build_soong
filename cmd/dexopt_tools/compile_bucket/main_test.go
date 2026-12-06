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
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func must2[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func createZip(t *testing.T, path string, files map[string]string) {
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, err = w.Write([]byte(content))
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCompile(t *testing.T) {
	tempDir := must2(os.MkdirTemp("", "compile_test"))
	defer os.RemoveAll(tempDir)

	commonZipPath := filepath.Join(tempDir, "common.zip")
	createZip(t, commonZipPath, map[string]string{
		"boot.art": "boot content",
	})

	bucketZipPath := filepath.Join(tempDir, "bucket.zip")
	manifest := Manifest{
		Commands: []Command{
			{
				OutDir: "system/app/MyApp/oat/arm64",
				Args: []string{
					"--oat-file=system/app/MyApp/oat/arm64/MyApp.odex",
					"--app-image-file=system/app/MyApp/oat/arm64/MyApp.art",
					"--oat-symbols=system/app/MyApp/oat/arm64/MyApp.symbols.odex",
				},
			},
		},
	}
	manifestBytes := must2(json.Marshal(manifest))
	createZip(t, bucketZipPath, map[string]string{
		"commands.json": string(manifestBytes),
		"base.apk":      "apk content",
	})

	// Mock dex2oat
	dex2oatPath := filepath.Join(tempDir, "dex2oat")
	dex2oatContent := `#!/bin/bash
for arg in "$@"; do
  if [[ $arg == --oat-file=* ]]; then
    file="${arg#*=}"
    mkdir -p "$(dirname "$file")"
    touch "$file"
  fi
  if [[ $arg == --app-image-file=* ]]; then
    file="${arg#*=}"
    mkdir -p "$(dirname "$file")"
    touch "$file"
  fi
  if [[ $arg == --oat-symbols=* ]]; then
    file="${arg#*=}"
    mkdir -p "$(dirname "$file")"
    touch "$file"
  fi
done
`
	must(os.WriteFile(dex2oatPath, []byte(dex2oatContent), 0755))

	outZipPath := filepath.Join(tempDir, "out.zip")
	symbolsZipPath := filepath.Join(tempDir, "symbols.zip")

	if err := compile(commonZipPath, bucketZipPath, outZipPath, symbolsZipPath, dex2oatPath); err != nil {
		t.Fatalf("compile failed: %v", err)
	}

	// Verify output zip
	r, err := zip.OpenReader(outZipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	foundOdex := false
	foundArt := false
	for _, f := range r.File {
		if strings.HasSuffix(f.Name, "MyApp.odex") {
			foundOdex = true
		}
		if strings.HasSuffix(f.Name, "MyApp.art") {
			foundArt = true
		}
	}

	if !foundOdex {
		t.Errorf("MyApp.odex not found in output zip")
	}
	if !foundArt {
		t.Errorf("MyApp.art not found in output zip")
	}

	// Verify symbols zip
	rs, err := zip.OpenReader(symbolsZipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()

	foundSymbols := false
	for _, f := range rs.File {
		if strings.HasSuffix(f.Name, "MyApp.symbols.odex") {
			foundSymbols = true
		}
	}

	if !foundSymbols {
		t.Errorf("MyApp.symbols.odex not found in symbols zip")
	}
}

func TestCompileEmpty(t *testing.T) {
	tempDir := must2(os.MkdirTemp("", "compile_empty_test"))
	defer os.RemoveAll(tempDir)

	commonZipPath := filepath.Join(tempDir, "common.zip")
	createZip(t, commonZipPath, map[string]string{})

	bucketZipPath := filepath.Join(tempDir, "bucket.zip")
	createZip(t, bucketZipPath, map[string]string{})

	outZipPath := filepath.Join(tempDir, "out.zip")
	symbolsZipPath := filepath.Join(tempDir, "symbols.zip")
	dex2oatPath := "/bin/true"

	if err := compile(commonZipPath, bucketZipPath, outZipPath, symbolsZipPath, dex2oatPath); err != nil {
		t.Fatalf("compile failed: %v", err)
	}

	// Verify output zip is actually empty, not just that it exists
	r, err := zip.OpenReader(outZipPath)
	if err != nil {
		t.Fatalf("failed to open output zip: %v", err)
	}
	defer r.Close()

	if len(r.File) > 0 {
		t.Errorf("expected output zip to be empty, but found %d files", len(r.File))
	}

	// Verify symbols zip is also empty
	rs, err := zip.OpenReader(symbolsZipPath)
	if err != nil {
		t.Fatalf("failed to open symbols zip: %v", err)
	}
	defer rs.Close()

	if len(rs.File) > 0 {
		t.Errorf("expected symbols zip to be empty, but found %d files", len(rs.File))
	}
}

func TestCompile_InvalidManifest(t *testing.T) {
	tempDir := must2(os.MkdirTemp("", "compile_invalid_test"))
	defer os.RemoveAll(tempDir)

	commonZipPath := filepath.Join(tempDir, "common.zip")
	createZip(t, commonZipPath, map[string]string{})

	bucketZipPath := filepath.Join(tempDir, "bucket.zip")
	// Insert a completely invalid JSON string
	createZip(t, bucketZipPath, map[string]string{
		"commands.json": "{ invalid_json_here [}",
	})

	outZipPath := filepath.Join(tempDir, "out.zip")
	symbolsZipPath := filepath.Join(tempDir, "symbols.zip")
	dex2oatPath := "/bin/true"

	err := compile(commonZipPath, bucketZipPath, outZipPath, symbolsZipPath, dex2oatPath)
	if err == nil {
		t.Fatalf("compile should have failed on invalid manifest, but it succeeded")
	}
	if !strings.Contains(err.Error(), "failed to parse commands.json") {
		t.Errorf("unexpected error message: %v", err)
	}
}
