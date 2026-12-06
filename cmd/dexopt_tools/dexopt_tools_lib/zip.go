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
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// ZipFilesystem implements the Filesystem interface over pre-filtered zip files.
// It extracts the zips to a staging directory and provides access to them.
// It natively handles extracting payloads from APEX files using fsck.erofs.
type ZipFilesystem struct {
	DeviceFsDir    HostPath
	ToolPaths      map[string]ToolPath
	PartitionZips  map[string]HostPath
	ApexStagingDir HostPath
	ApexProtoPath  HostPath
}

// NewZipFilesystem initializes the zip filesystem wrapper. It automatically extracts
// the provided zips into the staging directory and identifies APEX payloads.
func NewZipFilesystem(contextDir HostPath, partitionZips map[string]HostPath, toolPaths map[string]ToolPath, apexProtoPath HostPath) *ZipFilesystem {
	fs := &ZipFilesystem{
		DeviceFsDir:    contextDir.Join("fs"),
		ToolPaths:      toolPaths,
		PartitionZips:  partitionZips,
		ApexStagingDir: contextDir.Join("apex_extracted"),
		ApexProtoPath:  apexProtoPath,
	}

	if err := fs.extractAllZips(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to extract zips: %v\n", err)
		os.Exit(1)
	}

	if err := fs.extractAllApexes(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to extract apexes: %v\n", err)
		os.Exit(1)
	}

	return fs
}

func (fs *ZipFilesystem) extractAllZips() error {
	if err := os.MkdirAll(fs.DeviceFsDir.String(), 0755); err != nil {
		return err
	}

	for mountPoint, zipPath := range fs.PartitionZips {
		partitionName := strings.TrimPrefix(mountPoint, "/")
		dest := filepath.Join(fs.DeviceFsDir.String(), partitionName)
		if err := fs.extractZip(zipPath.String(), dest); err != nil {
			return err
		}
	}
	return nil
}

func extractZipFile(f *zip.File, dest string) error {
	cleanDest := filepath.Clean(dest)

	if f.Mode().IsDir() {
		return os.MkdirAll(cleanDest, 0755)
	}

	if err := os.MkdirAll(filepath.Dir(cleanDest), 0755); err != nil {
		return err
	}

	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	out, err := os.OpenFile(cleanDest, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode())
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, rc)
	return err
}

func (fs *ZipFilesystem) extractZip(zipPath string, destDir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()

	for _, f := range r.File {
		cleanDest := filepath.Clean(filepath.Join(destDir, f.Name))
		if !strings.HasPrefix(cleanDest, filepath.Clean(destDir)+string(os.PathSeparator)) && cleanDest != filepath.Clean(destDir) {
			return fmt.Errorf("illegal file path attempted traversal: %s", f.Name)
		}

		if err := extractZipFile(f, cleanDest); err != nil {
			return err
		}
	}
	return nil
}

var apexPrefetchTargets = []string{
	"javalib", "etc/permissions", "etc/classpaths",
}

type filesystemType int

const (
	fsUnknown filesystemType = iota
	fsErofs
	fsExt4
)

func getFilesystemType(imgPath string) (filesystemType, error) {
	f, err := os.Open(imgPath)
	if err != nil {
		return fsUnknown, err
	}
	defer f.Close()

	// Check EROFS magic (offset 1024, 4 bytes)
	erofsMagic := make([]byte, 4)
	if _, err := f.ReadAt(erofsMagic, 1024); err == nil {
		if binary.LittleEndian.Uint32(erofsMagic) == 0xE0F5E1E2 {
			return fsErofs, nil
		}
	}

	// Check EXT4 magic (offset 1080, 2 bytes)
	ext4Magic := make([]byte, 2)
	if _, err := f.ReadAt(ext4Magic, 1080); err == nil {
		if binary.LittleEndian.Uint16(ext4Magic) == 0xEF53 {
			return fsExt4, nil
		}
	}

	return fsUnknown, fmt.Errorf("unknown filesystem; only erofs and ext4 are supported")
}

func (fs *ZipFilesystem) extractAllApexes() error {
	if err := os.MkdirAll(fs.ApexStagingDir.String(), 0755); err != nil {
		return err
	}

	var wg sync.WaitGroup
	errChan := make(chan error, 100)

	for _, partition := range []string{"system", "system_ext", "product", "vendor", "odm"} {
		apexDir := filepath.Join(fs.DeviceFsDir.String(), partition, "apex")
		apexes, err := os.ReadDir(apexDir)
		if err != nil {
			if !os.IsNotExist(err) {
				errChan <- err
			}
			continue
		}

		for _, entry := range apexes {
			if entry.IsDir() {
				continue
			}

			var suffix string
			if strings.HasSuffix(entry.Name(), ".apex") {
				suffix = ".apex"
			} else if strings.HasSuffix(entry.Name(), ".capex") {
				suffix = ".capex"
			} else {
				continue
			}

			wg.Add(1)
			apexFile := entry.Name()
			apexHostPath := filepath.Join(fs.DeviceFsDir.String(), partition, "apex", apexFile)
			extractedDir := fs.ApexStagingDir.Join(strings.TrimSuffix(apexFile, suffix))

			go func(apexHostPath string, extractedDir HostPath, apexFile string) {
				defer wg.Done()

				if err := os.MkdirAll(extractedDir.String(), 0755); err != nil {
					errChan <- err
					return
				}

				if err := fs.extractApex(apexHostPath, extractedDir); err != nil {
					errChan <- fmt.Errorf("failed to extract apex %s: %w", apexFile, err)
					return
				}

				moduleName, err := fs.getApexModuleName(extractedDir.Join("apex_manifest.pb").String())
				if err != nil {
					errChan <- fmt.Errorf("failed to get module name for %s: %w", apexFile, err)
					return
				}

				payloadImg := extractedDir.Join("apex_payload.img")
				fsType, err := getFilesystemType(payloadImg.String())
				if err != nil {
					errChan <- fmt.Errorf("failed to get the filesystem for %s: %w", payloadImg, err)
					return
				}

				for _, target := range apexPrefetchTargets {
					dest := fs.GetFileOnHost(DevicePath("/apex").Join(moduleName, target))
					if err := os.MkdirAll(dest.Dir().String(), 0755); err != nil {
						continue
					}

					switch fsType {
					case fsErofs:
						_ = Command(fs.ToolPaths["fsck.erofs"],
							"--extract="+dest.String(),
							"--path=/"+target,
							"--force", "--overwrite",
							payloadImg.String()).Run()
					case fsExt4:
						_ = Command(fs.ToolPaths["debugfs"],
							"-R", fmt.Sprintf("rdump /%s %s", target, dest.Dir().String()),
							payloadImg.String()).Run()
					default:
						errChan <- fmt.Errorf("cannot extract files from unknown filesystem %s", payloadImg)
						return
					}
				}

			}(apexHostPath, extractedDir, apexFile)
		}
	}

	wg.Wait()
	close(errChan)

	for err := range errChan {
		return err
	}

	return nil
}

func (fs *ZipFilesystem) extractApex(zipPath string, destDir HostPath) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()

	extractFile := func(f *zip.File, dest HostPath) error {
		cleanDest := HostPath(filepath.Clean(dest.String()))
		if !strings.HasPrefix(cleanDest.String(), filepath.Clean(destDir.String())+string(os.PathSeparator)) {
			return fmt.Errorf("illegal file path attempted traversal: %s", dest)
		}

		return extractZipFile(f, cleanDest.String())
	}

	for _, f := range r.File {
		if f.Name == "original_apex" {
			tmpPath := destDir.Join("original_apex.tmp")
			if err := extractFile(f, tmpPath); err != nil {
				return err
			}
			defer os.RemoveAll(tmpPath.String())
			return fs.extractApex(tmpPath.String(), destDir)
		}
	}

	neededFiles := map[string]bool{
		"apex_payload.img": true,
		"apex_manifest.pb": true,
	}

	for _, f := range r.File {
		if neededFiles[f.Name] {
			if err := extractFile(f, destDir.Join(f.Name)); err != nil {
				return err
			}
		}
	}
	return nil
}

var apexNameRegex = regexp.MustCompile(`name:\s*"(.*)"`)

func (fs *ZipFilesystem) getApexModuleName(manifestPb string) (string, error) {
	aprotoc, ok := fs.ToolPaths["aprotoc"]
	if !ok {
		return "", fmt.Errorf("aprotoc not found")
	}

	if fs.ApexProtoPath == "" {
		return "", fmt.Errorf("apex_manifest.proto path was not provided to context")
	}

	data, err := os.ReadFile(manifestPb)
	if err != nil {
		return "", err
	}

	cmd := Command(aprotoc, "--decode=apex.proto.ApexManifest", fmt.Sprintf("--proto_path=%s", fs.ApexProtoPath.Dir().String()), fs.ApexProtoPath.String())
	cmd.Stdin = bytes.NewReader(data)
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("aprotoc decode failed: %w", err)
	}

	matches := apexNameRegex.FindSubmatch(output)
	if len(matches) > 1 {
		return string(matches[1]), nil
	}

	return "", fmt.Errorf("could not find apex module name in %s", manifestPb)
}

func (fs *ZipFilesystem) GetFileOnHost(devicePath DevicePath) HostPath {
	return fs.DeviceFsDir.Join(strings.TrimPrefix(devicePath.String(), "/"))
}

func (fs *ZipFilesystem) PullFiles(devicePaths []DevicePath) ([]HostPath, error) {
	var hostPaths []HostPath
	var missing []string

	for _, dp := range devicePaths {
		hostPath := fs.GetFileOnHost(dp)
		hostPaths = append(hostPaths, hostPath)
		if _, err := os.Stat(hostPath.String()); os.IsNotExist(err) {
			missing = append(missing, dp.String())
		}
	}

	if len(missing) > 0 {
		return nil, fmt.Errorf("failed to pull required files: %v", missing)
	}

	return hostPaths, nil
}

func (fs *ZipFilesystem) Exists(devicePath DevicePath) (bool, error) {
	hostPath := fs.GetFileOnHost(devicePath)
	_, err := os.Stat(hostPath.String())
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

func (fs *ZipFilesystem) ListDir(devicePath DevicePath, dirsOnly bool) ([]DevicePath, error) {
	dp := devicePath.String()
	hostPath := fs.GetFileOnHost(devicePath)
	entries, err := os.ReadDir(hostPath.String())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var results []DevicePath
	for _, entry := range entries {
		if dirsOnly && !entry.IsDir() {
			continue
		}
		results = append(results, DevicePath(filepath.ToSlash(filepath.Join(dp, entry.Name()))))
	}
	return results, nil
}
