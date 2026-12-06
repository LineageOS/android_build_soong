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

package dexopt_tools_lib

import (
	"android/soong/third_party/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func createTestZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	defer zw.Close()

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
}

func TestExtractZip(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "zip_test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	zipPath := filepath.Join(tempDir, "test.zip")
	destDir := filepath.Join(tempDir, "dest")

	files := map[string]string{
		"file1.txt":      "content1",
		"dir1/file2.txt": "content2",
	}
	createTestZip(t, zipPath, files)

	fs := &ZipFilesystem{}
	if err := fs.extractZip(zipPath, destDir); err != nil {
		t.Fatalf("extractZip failed: %v", err)
	}

	for name, content := range files {
		extractedPath := filepath.Join(destDir, name)
		gotContent, err := os.ReadFile(extractedPath)
		if err != nil {
			t.Errorf("failed to read extracted file %s: %v", name, err)
			continue
		}
		if string(gotContent) != content {
			t.Errorf("content mismatch for %s: expected %q, got %q", name, content, string(gotContent))
		}
	}
}

func TestExtractZipPathTraversal(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "zip_test_traversal")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	zipPath := filepath.Join(tempDir, "traversal.zip")
	destDir := filepath.Join(tempDir, "dest")
	if err := os.MkdirAll(destDir, 0755); err != nil {
		t.Fatal(err)
	}

	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	// We can't use zw.Create because it cleans the path.
	// We need to manually construct the zip header for traversal.
	h := &zip.FileHeader{
		Name:   "../traversal.txt",
		Method: zip.Store,
	}
	w, err := zw.CreateHeader(h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("traversal content")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	fs := &ZipFilesystem{}
	err = fs.extractZip(zipPath, destDir)
	if err == nil {
		t.Error("expected error for path traversal, but got nil")
	} else if !bytes.Contains([]byte(err.Error()), []byte("illegal file path attempted traversal")) {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestGetFileOnHost(t *testing.T) {
	fs := &ZipFilesystem{
		DeviceFsDir: "/host/fs",
	}

	tests := []struct {
		devicePath string
		want       string
	}{
		{"/system/bin/sh", "/host/fs/system/bin/sh"},
		{"/vendor/lib/libfoo.so", "/host/fs/vendor/lib/libfoo.so"},
		{"/data/local/tmp/foo", "/host/fs/data/local/tmp/foo"},
		{"/apex/com.android.runtime/bin/linker", "/host/fs/apex/com.android.runtime/bin/linker"},
		{"/system", "/host/fs/system"},
		{"/", "/host/fs"},
	}

	for _, tt := range tests {
		got := fs.GetFileOnHost(DevicePath(tt.devicePath))
		if got.String() != tt.want {
			t.Errorf("GetFileOnHost(%q) = %q, want %q", tt.devicePath, got, tt.want)
		}
	}
}

func TestGetFilesystemType(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "fs_type_test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	// Create a fake erofs image
	erofsPath := filepath.Join(tempDir, "erofs.img")
	erofsData := make([]byte, 2048)
	// EROFS magic at 1024: 0xE0F5E1E2
	erofsData[1024] = 0xE2
	erofsData[1025] = 0xE1
	erofsData[1026] = 0xF5
	erofsData[1027] = 0xE0
	if err := os.WriteFile(erofsPath, erofsData, 0644); err != nil {
		t.Fatal(err)
	}

	// Create a fake ext4 image
	ext4Path := filepath.Join(tempDir, "ext4.img")
	ext4Data := make([]byte, 2048)
	// EXT4 magic at 1080: 0xEF53
	ext4Data[1080] = 0x53
	ext4Data[1081] = 0xEF
	if err := os.WriteFile(ext4Path, ext4Data, 0644); err != nil {
		t.Fatal(err)
	}

	// Create an unknown image
	unknownPath := filepath.Join(tempDir, "unknown.img")
	if err := os.WriteFile(unknownPath, make([]byte, 2048), 0644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		path string
		want filesystemType
		fail bool
	}{
		{erofsPath, fsErofs, false},
		{ext4Path, fsExt4, false},
		{unknownPath, fsUnknown, true},
	}

	for _, tt := range tests {
		got, err := getFilesystemType(tt.path)
		if tt.fail {
			if err == nil {
				t.Errorf("getFilesystemType(%s) expected error, got nil", tt.path)
			}
		} else {
			if err != nil {
				t.Errorf("getFilesystemType(%s) failed: %v", tt.path, err)
			}
			if got != tt.want {
				t.Errorf("getFilesystemType(%s) = %v, want %v", tt.path, got, tt.want)
			}
		}
	}
}

func TestZipFilesystem_PullFiles(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "zip_pull_test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	fsDir := filepath.Join(tempDir, "fs")
	if err := os.MkdirAll(filepath.Join(fsDir, "system/bin"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fsDir, "system/bin/sh"), []byte("sh"), 0755); err != nil {
		t.Fatal(err)
	}

	fs := &ZipFilesystem{
		DeviceFsDir: HostPath(fsDir),
	}

	tests := []struct {
		paths []DevicePath
		fail  bool
	}{
		{[]DevicePath{"/system/bin/sh"}, false},
		{[]DevicePath{"/system/bin/sh", "/system/bin/nonexistent"}, true},
	}

	for _, tt := range tests {
		got, err := fs.PullFiles(tt.paths)
		if tt.fail {
			if err == nil {
				t.Errorf("PullFiles(%v) expected error, got nil", tt.paths)
			}
		} else {
			if err != nil {
				t.Errorf("PullFiles(%v) failed: %v", tt.paths, err)
			}
			if len(got) != len(tt.paths) {
				t.Errorf("PullFiles(%v) returned %d paths, want %d", tt.paths, len(got), len(tt.paths))
			}
		}
	}
}

func TestZipFilesystem_Exists(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "zip_exists_test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	fsDir := filepath.Join(tempDir, "fs")
	if err := os.MkdirAll(filepath.Join(fsDir, "system/bin"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fsDir, "system/bin/sh"), []byte("sh"), 0755); err != nil {
		t.Fatal(err)
	}

	fs := &ZipFilesystem{
		DeviceFsDir: HostPath(fsDir),
	}

	tests := []struct {
		path string
		want bool
	}{
		{"/system/bin/sh", true},
		{"/system/bin/ls", false},
	}

	for _, tt := range tests {
		got, err := fs.Exists(DevicePath(tt.path))
		if err != nil {
			t.Errorf("Exists(%q) failed: %v", tt.path, err)
		}
		if got != tt.want {
			t.Errorf("Exists(%q) = %v, want %v", tt.path, got, tt.want)
		}
	}
}

func TestZipFilesystem_ListDir(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "zip_listdir_test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	fsDir := filepath.Join(tempDir, "fs")
	if err := os.MkdirAll(filepath.Join(fsDir, "system/bin"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fsDir, "system/bin/sh"), []byte("sh"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fsDir, "system/bin/ls"), []byte("ls"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(fsDir, "system/lib"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(fsDir, "apex/com.android.runtime"), 0755); err != nil {
		t.Fatal(err)
	}

	fs := &ZipFilesystem{
		DeviceFsDir: HostPath(fsDir),
	}

	tests := []struct {
		path     string
		dirsOnly bool
		want     []string
	}{
		{"/system/bin", false, []string{"/system/bin/sh", "/system/bin/ls"}},
		{"/system", true, []string{"/system/bin", "/system/lib"}},
		{"/apex", false, []string{"/apex/com.android.runtime"}},
	}

	for _, tt := range tests {
		got, err := fs.ListDir(DevicePath(tt.path), tt.dirsOnly)
		if err != nil {
			t.Errorf("ListDir(%q) failed: %v", tt.path, err)
		}

		gotStrings := make(map[string]bool)
		for _, p := range got {
			gotStrings[p.String()] = true
		}

		if len(got) != len(tt.want) {
			t.Errorf("ListDir(%q) returned %d entries, want %d: %v", tt.path, len(got), len(tt.want), got)
			continue
		}

		for _, w := range tt.want {
			if !gotStrings[w] {
				t.Errorf("ListDir(%q) missing entry %q", tt.path, w)
			}
		}
	}
}

func TestExtractApex(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "apex_extract_test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	// Create an inner zip (original_apex)
	innerZipPath := filepath.Join(tempDir, "original.zip")
	innerFiles := map[string]string{
		"apex_payload.img": "payload",
		"apex_manifest.pb": "manifest",
	}
	createTestZip(t, innerZipPath, innerFiles)

	// Create the outer zip
	outerZipPath := filepath.Join(tempDir, "outer.apex")
	f, err := os.Create(outerZipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	w, err := zw.Create("original_apex")
	if err != nil {
		t.Fatal(err)
	}
	innerData, err := os.ReadFile(innerZipPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(innerData); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	destDir := filepath.Join(tempDir, "dest")
	if err := os.MkdirAll(destDir, 0755); err != nil {
		t.Fatal(err)
	}

	fs := &ZipFilesystem{}
	if err := fs.extractApex(outerZipPath, HostPath(destDir)); err != nil {
		t.Fatalf("extractApex failed: %v", err)
	}

	for name, content := range innerFiles {
		got, err := os.ReadFile(filepath.Join(destDir, name))
		if err != nil {
			t.Errorf("failed to read %s: %v", name, err)
			continue
		}
		if string(got) != content {
			t.Errorf("content mismatch for %s: expected %q, got %q", name, content, string(got))
		}
	}
}

func TestExtractAllApexes(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "extract_all_apexes_test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	// Create a fake aprotoc
	aprotocPath := filepath.Join(tempDir, "aprotoc")
	if err := os.WriteFile(aprotocPath, []byte("#!/bin/sh\necho 'name: \"com.android.test\"'"), 0755); err != nil {
		t.Fatal(err)
	}

	// Create a fake fsck.erofs
	fsckPath := filepath.Join(tempDir, "fsck.erofs")
	if err := os.WriteFile(fsckPath, []byte("#!/bin/sh\nexit 0"), 0755); err != nil {
		t.Fatal(err)
	}

	fsDir := filepath.Join(tempDir, "fs")
	apexDir := filepath.Join(fsDir, "system/apex")
	if err := os.MkdirAll(apexDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create a .apex and a .capex
	payloadImg := make([]byte, 2048)
	payloadImg[1024] = 0xE2
	payloadImg[1025] = 0xE1
	payloadImg[1026] = 0xF5
	payloadImg[1027] = 0xE0

	apexFiles := map[string]string{
		"apex_payload.img": string(payloadImg),
		"apex_manifest.pb": "manifest",
	}
	createTestZip(t, filepath.Join(apexDir, "test.apex"), apexFiles)

	// We need to make the .capex actually valid so extractApex can recurse
	innerZipPath := filepath.Join(tempDir, "inner.zip")
	createTestZip(t, innerZipPath, map[string]string{
		"apex_payload.img": string(payloadImg),
		"apex_manifest.pb": "manifest",
	})
	innerData, _ := os.ReadFile(innerZipPath)
	createTestZip(t, filepath.Join(apexDir, "compressed.capex"), map[string]string{
		"original_apex":    string(innerData),
		"apex_manifest.pb": "manifest",
	})

	fs := &ZipFilesystem{
		DeviceFsDir:    HostPath(fsDir),
		ApexStagingDir: HostPath(filepath.Join(tempDir, "apex_extracted")),
		ToolPaths: map[string]ToolPath{
			"aprotoc":    ToolPath(aprotocPath),
			"fsck.erofs": ToolPath(fsckPath),
		},
		ApexProtoPath: "fake.proto",
	}

	if err := fs.extractAllApexes(); err != nil {
		t.Fatalf("extractAllApexes failed: %v", err)
	}

	for _, name := range []string{"test", "compressed"} {
		extractedDir := filepath.Join(tempDir, "apex_extracted", name)
		if _, err := os.Stat(extractedDir); err != nil {
			t.Errorf("extracted directory for %s missing: %v", name, err)
			continue
		}
		for f, content := range apexFiles {
			got, err := os.ReadFile(filepath.Join(extractedDir, f))
			if err != nil {
				t.Errorf("failed to read %s for %s: %v", f, name, err)
				continue
			}
			if string(got) != content {
				t.Errorf("content mismatch for %s in %s: expected %q, got %q", f, name, content, string(got))
			}
		}
	}
}
