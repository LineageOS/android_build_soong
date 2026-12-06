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
	"os"
	"path/filepath"
	"testing"

	"android/soong/cmd/dexopt_tools/dexopt_tools_lib"
	"android/soong/third_party/zip"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func must2[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

type mockFs struct {
	hostRoot string
}

func (m *mockFs) PullFiles(devicePaths []dexopt_tools_lib.DevicePath) ([]dexopt_tools_lib.HostPath, error) {
	var res []dexopt_tools_lib.HostPath
	for _, p := range devicePaths {
		hostPath := m.GetFileOnHost(p)
		if _, err := os.Stat(hostPath.String()); os.IsNotExist(err) {
			return nil, fmt.Errorf("mock file %s not found", hostPath)
		}
		res = append(res, hostPath)
	}
	return res, nil
}

func (m *mockFs) GetFileOnHost(devicePath dexopt_tools_lib.DevicePath) dexopt_tools_lib.HostPath {
	return dexopt_tools_lib.HostPath(filepath.Join(m.hostRoot, devicePath.String()))
}

func (m *mockFs) ListDir(devicePath dexopt_tools_lib.DevicePath, dirsOnly bool) ([]dexopt_tools_lib.DevicePath, error) {
	hostPath := m.GetFileOnHost(devicePath).String()
	entries, err := os.ReadDir(hostPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var res []dexopt_tools_lib.DevicePath
	for _, e := range entries {
		if dirsOnly && !e.IsDir() {
			continue
		}
		res = append(res, dexopt_tools_lib.DevicePath(filepath.Join(devicePath.String(), e.Name())))
	}
	return res, nil
}

func (m *mockFs) Exists(devicePath dexopt_tools_lib.DevicePath) (bool, error) {
	hostPath := m.GetFileOnHost(devicePath).String()
	_, err := os.Stat(hostPath)
	return err == nil, nil
}

func TestRun(t *testing.T) {
	tempDir := must2(os.MkdirTemp("", "generate_common_test"))
	defer os.RemoveAll(tempDir)

	hostRoot := filepath.Join(tempDir, "host_root")
	must(os.MkdirAll(filepath.Join(hostRoot, "system"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/etc/classpaths"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/framework/arm64"), 0755))

	// Mock build.prop
	buildProp := `ro.product.cpu.abilist=arm64-v8a
ro.build.version.sdk=34
ro.build.version.codename=REL
ro.build.version.known_codenames=REL
`
	must(os.WriteFile(filepath.Join(hostRoot, "system/build.prop"), []byte(buildProp), 0644))

	// Mock bootclasspath.pb
	must(os.WriteFile(filepath.Join(hostRoot, "system/etc/classpaths/bootclasspath.pb"), []byte("pb content"), 0644))

	// Mock boot.art etc.
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/arm64/boot.art"), []byte("art content"), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/arm64/boot.oat"), []byte("oat content"), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/arm64/boot.vdex"), []byte("vdex content"), 0644))

	// Mock tool paths
	derivePath := filepath.Join(tempDir, "derive_classpath")
	// derive_classpath output format: "DEX2OATBOOTCLASSPATH /system/framework/core-oj.jar:/system/framework/core-libart.jar"
	// and "BOOTCLASSPATH ..."
	deriveContent := `#!/bin/bash
echo "export DEX2OATBOOTCLASSPATH /system/framework/core-oj.jar"
echo "export BOOTCLASSPATH /system/framework/core-oj.jar"
`
	must(os.WriteFile(derivePath, []byte(deriveContent), 0755))

	// Mock BCP jar
	must(os.MkdirAll(filepath.Join(hostRoot, "system/framework"), 0755))
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/core-oj.jar"), []byte("jar content"), 0644))

	toolPaths := map[string]dexopt_tools_lib.ToolPath{
		"derive_classpath": dexopt_tools_lib.ToolPath(derivePath),
	}

	fs := &mockFs{hostRoot: hostRoot}
	outZipPath := filepath.Join(tempDir, "common.zip")
	bootImageDir := dexopt_tools_lib.HostPath(filepath.Join(tempDir, "boot_images"))

	if err := run(fs, toolPaths, bootImageDir, tempDir, outZipPath, "", ""); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	// Verify zip
	r := must2(zip.OpenReader(outZipPath))
	defer r.Close()

	foundArt := false
	foundJar := false
	for _, f := range r.File {
		if filepath.Base(f.Name) == "boot.art" {
			foundArt = true
		}
		if filepath.Base(f.Name) == "core-oj.jar" {
			foundJar = true
		}
	}

	if !foundArt {
		t.Errorf("boot.art not found in common.zip")
	}
	if !foundJar {
		t.Errorf("core-oj.jar not found in common.zip")
	}
}

func TestRun_WithBootconfig(t *testing.T) {
	tempDir := must2(os.MkdirTemp("", "generate_common_test_bootconfig"))
	defer os.RemoveAll(tempDir)

	hostRoot := filepath.Join(tempDir, "host_root")
	must(os.MkdirAll(filepath.Join(hostRoot, "system"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/etc/classpaths"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/framework/arm64"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "product/etc"), 0755))

	// Mock build.prop with unresolved import
	buildProp := `ro.product.cpu.abilist=arm64-v8a
ro.build.version.sdk=34
ro.build.version.codename=REL
ro.build.version.known_codenames=REL
import /product/etc/build_${ro.boot.hardware}.prop
`
	must(os.WriteFile(filepath.Join(hostRoot, "system/build.prop"), []byte(buildProp), 0644))

	// Mock the imported prop file
	must(os.WriteFile(filepath.Join(hostRoot, "product/etc/build_generic_hardware.prop"), []byte("ro.product.device=generic_device"), 0644))

	// Mock bootclasspath.pb
	must(os.WriteFile(filepath.Join(hostRoot, "system/etc/classpaths/bootclasspath.pb"), []byte("pb content"), 0644))

	// Mock boot.art etc.
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/arm64/boot.art"), []byte("art content"), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/arm64/boot.oat"), []byte("oat content"), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/arm64/boot.vdex"), []byte("vdex content"), 0644))

	// Mock tool paths
	derivePath := filepath.Join(tempDir, "derive_classpath")
	deriveContent := `#!/bin/bash
echo "export DEX2OATBOOTCLASSPATH /system/framework/core-oj.jar"
echo "export BOOTCLASSPATH /system/framework/core-oj.jar"
`
	must(os.WriteFile(derivePath, []byte(deriveContent), 0755))

	// Mock BCP jar
	must(os.MkdirAll(filepath.Join(hostRoot, "system/framework"), 0755))
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/core-oj.jar"), []byte("jar content"), 0644))

	toolPaths := map[string]dexopt_tools_lib.ToolPath{
		"derive_classpath": dexopt_tools_lib.ToolPath(derivePath),
	}

	fs := &mockFs{hostRoot: hostRoot}
	outZipPath := filepath.Join(tempDir, "common.zip")
	bootImageDir := dexopt_tools_lib.HostPath(filepath.Join(tempDir, "boot_images"))

	// 1. Test with bootconfig string
	if err := run(fs, toolPaths, bootImageDir, tempDir, outZipPath, `androidboot.hardware="generic_hardware"`, ""); err != nil {
		t.Fatalf("run with bootconfig string failed: %v", err)
	}

	// 2. Test with bootconfig file
	bootconfigFile := filepath.Join(tempDir, "bootconfig.txt")
	must(os.WriteFile(bootconfigFile, []byte(`androidboot.hardware="generic_hardware"`), 0644))
	outZipPath2 := filepath.Join(tempDir, "common2.zip")
	if err := run(fs, toolPaths, bootImageDir, tempDir, outZipPath2, "", bootconfigFile); err != nil {
		t.Fatalf("run with bootconfig file failed: %v", err)
	}
}
