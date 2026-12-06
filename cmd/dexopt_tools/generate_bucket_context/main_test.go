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
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"android/soong/cmd/dexopt_tools/dexopt_tools_lib"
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
	hostRoot   string
	failOnApks bool // Add this flag
}

func (m *mockFs) PullFiles(devicePaths []dexopt_tools_lib.DevicePath) ([]dexopt_tools_lib.HostPath, error) {
	var res []dexopt_tools_lib.HostPath
	for _, p := range devicePaths {
		// Simulate failure only when pulling APKs
		if m.failOnApks && strings.HasSuffix(p.String(), ".apk") {
			return nil, fmt.Errorf("mock error: simulated pull failure for %s", p)
		}

		hostPath := m.GetFileOnHost(p)
		if _, err := os.Stat(hostPath.String()); os.IsNotExist(err) {
			os.MkdirAll(filepath.Dir(hostPath.String()), 0755)
			os.WriteFile(hostPath.String(), []byte("mock pulled content"), 0644)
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

func createApkWithDex(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	w, err := zw.Create("classes.dex")
	if err != nil {
		return err
	}
	w.Write([]byte("dex content"))
	return zw.Close()
}

func TestRun(t *testing.T) {
	tempDir := must2(os.MkdirTemp("", "generate_bucket_test"))
	defer os.RemoveAll(tempDir)

	hostRoot := filepath.Join(tempDir, "host_root")
	must(os.MkdirAll(filepath.Join(hostRoot, "system/app/MyApp"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/etc/classpaths"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/framework/arm64"), 0755))

	// Mock build.prop
	buildProp := `ro.product.cpu.abilist=arm64-v8a
ro.product.cpu.abilist64=arm64-v8a
ro.build.version.sdk=34
ro.build.version.codename=REL
ro.build.version.known_codenames=REL
ro.bionic.arch=arm64-v8a
`
	must(os.WriteFile(filepath.Join(hostRoot, "system/build.prop"), []byte(buildProp), 0644))

	// Mock bootclasspath.pb
	must(os.WriteFile(filepath.Join(hostRoot, "system/etc/classpaths/bootclasspath.pb"), []byte("pb content"), 0644))

	// Mock boot.art
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/arm64/boot.art"), []byte("art content"), 0644))

	// Mock APK
	must(createApkWithDex(filepath.Join(hostRoot, "system/app/MyApp/MyApp.apk")))

	// Mock tools
	derivePath := filepath.Join(tempDir, "derive_classpath")
	must(os.WriteFile(derivePath, []byte("#!/bin/bash\necho \"export DEX2OATBOOTCLASSPATH /system/framework/core-oj.jar\"\necho \"export BOOTCLASSPATH /system/framework/core-oj.jar\"\n"), 0755))

	aapt2Path := filepath.Join(tempDir, "aapt2")
	must(os.WriteFile(aapt2Path, []byte("#!/bin/bash\necho \"targetSdkVersion:'34'\"\n"), 0755))

	cfg := config{
		Partition:           "system",
		NumBuckets:          4,
		OutDir:              filepath.Join(tempDir, "out"),
		Threads:             1,
		DeriveClasspathPath: derivePath,
		Aapt2Path:           aapt2Path,
	}

	fs := &mockFs{hostRoot: hostRoot}

	if err := run(fs, cfg, tempDir); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	// Verify output
	outFiles := must2(os.ReadDir(cfg.OutDir))
	if len(outFiles) != 5 { // 4 buckets + 1 dexopt bucket
		t.Errorf("expected 5 outputs but was %d", len(outFiles))
	}

	var foundManifest bool
	for _, f := range outFiles {
		if !strings.HasSuffix(f.Name(), ".zip") {
			continue
		}

		zipPath := filepath.Join(cfg.OutDir, f.Name())
		r, err := zip.OpenReader(zipPath)
		if err != nil {
			t.Fatalf("failed to open generated zip %s: %v", f.Name(), err)
		}

		for _, zf := range r.File {
			if zf.Name == "commands.json" {
				foundManifest = true
				rc := must2(zf.Open())
				data := must2(io.ReadAll(rc))
				rc.Close()

				var manifest manifest
				if err := json.Unmarshal(data, &manifest); err != nil {
					t.Fatalf("failed to parse commands.json: %v", err)
				}

				if len(manifest.Commands) == 0 {
					continue // Empty buckets are fine, but let's check the populated one
				}

				cmd := manifest.Commands[0]
				argsStr := strings.Join(cmd.Args, " ")

				if !strings.Contains(argsStr, "--dex-file=apps/app/MyApp/MyApp.apk") {
					t.Errorf("missing expected --dex-file argument in manifest: %s", argsStr)
				}
				if !strings.Contains(argsStr, "--instruction-set=arm64") {
					t.Errorf("missing expected --instruction-set argument in manifest: %s", argsStr)
				}
				if !strings.Contains(argsStr, "--compiler-filter=verify") {
					t.Errorf("missing expected --compiler-filter=verify in manifest: %s", argsStr)
				}
			}
		}
		r.Close()
	}

	if !foundManifest {
		t.Errorf("failed to find any commands.json in generated buckets")
	}
}

func TestRun_PullError(t *testing.T) {
	tempDir := must2(os.MkdirTemp("", "generate_bucket_test_neg"))
	defer os.RemoveAll(tempDir)

	hostRoot := filepath.Join(tempDir, "host_root")

	// Create the minimum scaffolding for NewContext to pass
	must(os.MkdirAll(filepath.Join(hostRoot, "system/app/MyApp"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/etc/classpaths"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/framework/arm64"), 0755))
	must(os.WriteFile(filepath.Join(hostRoot, "system/build.prop"), []byte("ro.product.cpu.abilist=arm64-v8a\nro.product.cpu.abilist64=arm64-v8a\nro.build.version.sdk=34"), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/etc/classpaths/bootclasspath.pb"), []byte("pb"), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/arm64/boot.art"), []byte("art"), 0644))

	// Create a dummy APK so it gets bucketed
	must(createApkWithDex(filepath.Join(hostRoot, "system/app/MyApp/MyApp.apk")))

	// Create a broken mock FS that will fail ONLY when pulling the APK
	brokenFs := &mockFs{
		hostRoot:   hostRoot,
		failOnApks: true,
	}

	derivePath := filepath.Join(tempDir, "derive_classpath")
	must(os.WriteFile(derivePath, []byte("#!/bin/bash\n"), 0755))

	cfg := config{
		Partition:           "system",
		NumBuckets:          1,
		OutDir:              filepath.Join(tempDir, "out"),
		Threads:             1,
		DeriveClasspathPath: derivePath,
		Aapt2Path:           "/bin/true",
	}

	// This should fail gracefully and return the error from the goroutine
	err := run(brokenFs, cfg, tempDir)
	if err == nil {
		t.Fatalf("expected run() to fail when file pulling fails, but it succeeded")
	}
	if !strings.Contains(err.Error(), "simulated pull failure") {
		t.Errorf("expected pull error, got: %v", err)
	}
}

func TestRun_WithBootconfig(t *testing.T) {
	tempDir := must2(os.MkdirTemp("", "generate_bucket_test_bootconfig"))
	defer os.RemoveAll(tempDir)

	hostRoot := filepath.Join(tempDir, "host_root")
	must(os.MkdirAll(filepath.Join(hostRoot, "system/app/MyApp"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/etc/classpaths"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/framework/arm64"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "product/etc"), 0755))

	// Mock build.prop with unresolved import
	buildProp := `ro.product.cpu.abilist=arm64-v8a
ro.product.cpu.abilist64=arm64-v8a
ro.build.version.sdk=34
ro.build.version.codename=REL
ro.build.version.known_codenames=REL
ro.bionic.arch=arm64-v8a
import /product/etc/build_${ro.boot.hardware}.prop
`
	must(os.WriteFile(filepath.Join(hostRoot, "system/build.prop"), []byte(buildProp), 0644))

	// Mock the imported prop file
	must(os.WriteFile(filepath.Join(hostRoot, "product/etc/build_generic_hardware.prop"), []byte("ro.product.device=generic_device"), 0644))

	// Mock bootclasspath.pb
	must(os.WriteFile(filepath.Join(hostRoot, "system/etc/classpaths/bootclasspath.pb"), []byte("pb content"), 0644))

	// Mock boot.art etc.
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/arm64/boot.art"), []byte("art content"), 0644))

	// Mock APK
	must(createApkWithDex(filepath.Join(hostRoot, "system/app/MyApp/MyApp.apk")))

	// Mock tools
	derivePath := filepath.Join(tempDir, "derive_classpath")
	must(os.WriteFile(derivePath, []byte("#!/bin/bash\necho \"export DEX2OATBOOTCLASSPATH /system/framework/core-oj.jar\"\necho \"export BOOTCLASSPATH /system/framework/core-oj.jar\"\n"), 0755))

	aapt2Path := filepath.Join(tempDir, "aapt2")
	must(os.WriteFile(aapt2Path, []byte("#!/bin/bash\necho \"targetSdkVersion:'34'\"\n"), 0755))

	cfg := config{
		Partition:           "system",
		NumBuckets:          1,
		OutDir:              filepath.Join(tempDir, "out"),
		Threads:             1,
		DeriveClasspathPath: derivePath,
		Aapt2Path:           aapt2Path,
		Bootconfig:          `androidboot.hardware="generic_hardware"`,
	}

	fs := &mockFs{hostRoot: hostRoot}

	if err := run(fs, cfg, tempDir); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	// Verify output
	outFiles := must2(os.ReadDir(cfg.OutDir))
	if len(outFiles) != 2 { // 1 bucket + 1 dexopt bucket
		t.Errorf("expected 2 outputs but was %d", len(outFiles))
	}
}

func TestRun_WithDefaultCompilerFilter(t *testing.T) {
	tempDir := must2(os.MkdirTemp("", "generate_bucket_test_filter"))
	defer os.RemoveAll(tempDir)

	hostRoot := filepath.Join(tempDir, "host_root")
	must(os.MkdirAll(filepath.Join(hostRoot, "system/app/MyApp"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/etc/classpaths"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/framework/arm64"), 0755))

	buildProp := `ro.product.cpu.abilist=arm64-v8a
ro.product.cpu.abilist64=arm64-v8a
ro.build.version.sdk=34
ro.build.version.codename=REL
ro.build.version.known_codenames=REL
ro.bionic.arch=arm64-v8a
`
	must(os.WriteFile(filepath.Join(hostRoot, "system/build.prop"), []byte(buildProp), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/etc/classpaths/bootclasspath.pb"), []byte("pb content"), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/arm64/boot.art"), []byte("art content"), 0644))
	must(createApkWithDex(filepath.Join(hostRoot, "system/app/MyApp/MyApp.apk")))

	derivePath := filepath.Join(tempDir, "derive_classpath")
	must(os.WriteFile(derivePath, []byte("#!/bin/bash\necho \"export DEX2OATBOOTCLASSPATH /system/framework/core-oj.jar\"\necho \"export BOOTCLASSPATH /system/framework/core-oj.jar\"\n"), 0755))

	aapt2Path := filepath.Join(tempDir, "aapt2")
	must(os.WriteFile(aapt2Path, []byte("#!/bin/bash\necho \"targetSdkVersion:'34'\"\n"), 0755))

	cfg := config{
		Partition:             "system",
		NumBuckets:            1,
		OutDir:                filepath.Join(tempDir, "out"),
		Threads:               1,
		DeriveClasspathPath:   derivePath,
		Aapt2Path:             aapt2Path,
		DefaultCompilerFilter: "speed",
	}

	fs := &mockFs{hostRoot: hostRoot}

	if err := run(fs, cfg, tempDir); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	outFiles := must2(os.ReadDir(cfg.OutDir))
	var foundManifest bool
	for _, f := range outFiles {
		if !strings.HasSuffix(f.Name(), ".zip") {
			continue
		}

		zipPath := filepath.Join(cfg.OutDir, f.Name())
		r, err := zip.OpenReader(zipPath)
		if err != nil {
			t.Fatalf("failed to open generated zip %s: %v", f.Name(), err)
		}

		for _, zf := range r.File {
			if zf.Name == "commands.json" {
				foundManifest = true
				rc := must2(zf.Open())
				data := must2(io.ReadAll(rc))
				rc.Close()

				var manifest manifest
				if err := json.Unmarshal(data, &manifest); err != nil {
					t.Fatalf("failed to parse commands.json: %v", err)
				}

				if len(manifest.Commands) == 0 {
					continue
				}

				cmd := manifest.Commands[0]
				argsStr := strings.Join(cmd.Args, " ")

				if !strings.Contains(argsStr, "--compiler-filter=speed") {
					t.Errorf("missing expected --compiler-filter=speed in manifest: %s", argsStr)
				}
			}
		}
		r.Close()
	}

	if !foundManifest {
		t.Errorf("failed to find any commands.json in generated buckets")
	}
}

func TestRun_WithSubdirectoryApk(t *testing.T) {
	tempDir := must2(os.MkdirTemp("", "generate_bucket_test_subdir"))
	defer os.RemoveAll(tempDir)

	hostRoot := filepath.Join(tempDir, "host_root")
	// MyApp is in a subdirectory under PrebuiltGmsCore
	must(os.MkdirAll(filepath.Join(hostRoot, "system/priv-app/PrebuiltGmsCore/app_chimera/m/MyApp"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/etc/classpaths"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/framework/arm64"), 0755))

	buildProp := `ro.product.cpu.abilist=arm64-v8a
ro.product.cpu.abilist64=arm64-v8a
ro.build.version.sdk=34
ro.build.version.codename=REL
ro.build.version.known_codenames=REL
ro.bionic.arch=arm64-v8a
`
	must(os.WriteFile(filepath.Join(hostRoot, "system/build.prop"), []byte(buildProp), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/etc/classpaths/bootclasspath.pb"), []byte("pb content"), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/arm64/boot.art"), []byte("art content"), 0644))
	must(createApkWithDex(filepath.Join(hostRoot, "system/priv-app/PrebuiltGmsCore/app_chimera/m/MyApp/MyApp.apk")))

	derivePath := filepath.Join(tempDir, "derive_classpath")
	must(os.WriteFile(derivePath, []byte("#!/bin/bash\necho \"export DEX2OATBOOTCLASSPATH /system/framework/core-oj.jar\"\necho \"export BOOTCLASSPATH /system/framework/core-oj.jar\"\n"), 0755))

	aapt2Path := filepath.Join(tempDir, "aapt2")
	must(os.WriteFile(aapt2Path, []byte("#!/bin/bash\necho \"targetSdkVersion:'34'\"\necho \"uses-library:'android.ext.adservices'\"\n"), 0755))

	cfg := config{
		Partition:             "system",
		NumBuckets:            1,
		OutDir:                filepath.Join(tempDir, "out"),
		Threads:               1,
		DeriveClasspathPath:   derivePath,
		Aapt2Path:             aapt2Path,
		DefaultCompilerFilter: "speed", // Even if default is speed
	}

	fs := &mockFs{hostRoot: hostRoot}

	if err := run(fs, cfg, tempDir); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	outFiles := must2(os.ReadDir(cfg.OutDir))
	var foundManifest bool
	for _, f := range outFiles {
		if !strings.HasSuffix(f.Name(), ".zip") {
			continue
		}

		zipPath := filepath.Join(cfg.OutDir, f.Name())
		r, err := zip.OpenReader(zipPath)
		if err != nil {
			t.Fatalf("failed to open generated zip %s: %v", f.Name(), err)
		}

		for _, zf := range r.File {
			if zf.Name == "commands.json" {
				foundManifest = true
				rc := must2(zf.Open())
				data := must2(io.ReadAll(rc))
				rc.Close()

				var manifest manifest
				if err := json.Unmarshal(data, &manifest); err != nil {
					t.Fatalf("failed to parse commands.json: %v", err)
				}

				if len(manifest.Commands) == 0 {
					continue
				}

				cmd := manifest.Commands[0]
				argsStr := strings.Join(cmd.Args, " ")

				// 1. Should have --compiler-filter=verify (overridden from speed)
				if !strings.Contains(argsStr, "--compiler-filter=verify") {
					t.Errorf("expected --compiler-filter=verify in manifest: %s", argsStr)
				}

				// 2. Should have PCL[] (empty CLC) even though it has uses-library in aapt2
				if !strings.Contains(argsStr, "--class-loader-context=PCL[]") {
					t.Errorf("expected --class-loader-context=PCL[] in manifest: %s", argsStr)
				}

				// 3. Should NOT have --app-image-file (since filter is verify, not speed-profile)
				if strings.Contains(argsStr, "--app-image-file=") {
					t.Errorf("unexpected --app-image-file in manifest: %s", argsStr)
				}

				// 4. Output directory should match the subdirectory structure
				expectedOutDir := "system/priv-app/PrebuiltGmsCore/app_chimera/m/MyApp/oat/arm64"
				if cmd.OutDir != expectedOutDir {
					t.Errorf("expected out_dir %q, got %q", expectedOutDir, cmd.OutDir)
				}
			}
		}
		r.Close()
	}

	if !foundManifest {
		t.Errorf("failed to find any commands.json in generated buckets")
	}
}

func TestRun_WithStandardAppToVerifyNotForcedToVerify(t *testing.T) {
	tempDir := must2(os.MkdirTemp("", "generate_bucket_test_standard"))
	defer os.RemoveAll(tempDir)

	hostRoot := filepath.Join(tempDir, "host_root")
	// Standard app structure (depth 4: system/priv-app/StandardApp/StandardApp.apk)
	must(os.MkdirAll(filepath.Join(hostRoot, "system/priv-app/StandardApp"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/etc/classpaths"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/framework/arm64"), 0755))

	buildProp := `ro.product.cpu.abilist=arm64-v8a
ro.product.cpu.abilist64=arm64-v8a
ro.build.version.sdk=34
ro.build.version.codename=REL
ro.build.version.known_codenames=REL
ro.bionic.arch=arm64-v8a
`
	must(os.MkdirAll(filepath.Join(hostRoot, "system/etc/permissions"), 0755))
	must(os.WriteFile(filepath.Join(hostRoot, "system/etc/permissions/adservices.xml"), []byte(`<permissions><library name="android.ext.adservices" file="/system/framework/android.ext.adservices.jar"/></permissions>`), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/android.ext.adservices.jar"), []byte("jar content"), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/build.prop"), []byte(buildProp), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/etc/classpaths/bootclasspath.pb"), []byte("pb content"), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/arm64/boot.art"), []byte("art content"), 0644))
	must(createApkWithDex(filepath.Join(hostRoot, "system/priv-app/StandardApp/StandardApp.apk")))

	derivePath := filepath.Join(tempDir, "derive_classpath")
	must(os.WriteFile(derivePath, []byte("#!/bin/bash\necho \"export DEX2OATBOOTCLASSPATH /system/framework/core-oj.jar\"\necho \"export BOOTCLASSPATH /system/framework/core-oj.jar\"\n"), 0755))

	aapt2Path := filepath.Join(tempDir, "aapt2")
	must(os.WriteFile(aapt2Path, []byte("#!/bin/bash\necho \"targetSdkVersion:'34'\"\necho \"uses-library:'android.ext.adservices'\"\n"), 0755))

	cfg := config{
		Partition:             "system",
		NumBuckets:            1,
		OutDir:                filepath.Join(tempDir, "out"),
		Threads:               1,
		DeriveClasspathPath:   derivePath,
		Aapt2Path:             aapt2Path,
		DefaultCompilerFilter: "speed",
	}

	fs := &mockFs{hostRoot: hostRoot}

	if err := run(fs, cfg, tempDir); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	outFiles := must2(os.ReadDir(cfg.OutDir))
	var foundManifest bool
	for _, f := range outFiles {
		if !strings.HasSuffix(f.Name(), ".zip") {
			continue
		}

		zipPath := filepath.Join(cfg.OutDir, f.Name())
		r, err := zip.OpenReader(zipPath)
		if err != nil {
			t.Fatalf("failed to open generated zip %s: %v", f.Name(), err)
		}

		for _, zf := range r.File {
			if zf.Name == "commands.json" {
				foundManifest = true
				rc := must2(zf.Open())
				data := must2(io.ReadAll(rc))
				rc.Close()

				var manifest manifest
				if err := json.Unmarshal(data, &manifest); err != nil {
					t.Fatalf("failed to parse commands.json: %v", err)
				}

				if len(manifest.Commands) == 0 {
					continue
				}

				cmd := manifest.Commands[0]
				argsStr := strings.Join(cmd.Args, " ")

				// 1. Should NOT have filter verify overridden (stays speed)
				if !strings.Contains(argsStr, "--compiler-filter=speed") {
					t.Errorf("expected --compiler-filter=speed in manifest: %s", argsStr)
				}

				// 2. Should NOT have empty CLC PCL[] if we have uses-library
				var clcArg string
				for _, arg := range cmd.Args {
					if strings.HasPrefix(arg, "--class-loader-context=") {
						clcArg = arg
						break
					}
				}
				if clcArg == "--class-loader-context=PCL[]" {
					t.Errorf("unexpected empty CLC --class-loader-context=PCL[] in manifest: %s", argsStr)
				}

				// 3. Output directory should match the standard structure
				expectedOutDir := "system/priv-app/StandardApp/oat/arm64"
				if cmd.OutDir != expectedOutDir {
					t.Errorf("expected out_dir %q, got %q", expectedOutDir, cmd.OutDir)
				}
			}
		}
		r.Close()
	}

	if !foundManifest {
		t.Errorf("failed to find any commands.json in generated buckets")
	}
}

func TestRun_WithOptionalUsesLibraryMissingDependency(t *testing.T) {
	tempDir := must2(os.MkdirTemp("", "generate_bucket_test_opt_missing_dep"))
	defer os.RemoveAll(tempDir)

	hostRoot := filepath.Join(tempDir, "host_root")
	must(os.MkdirAll(filepath.Join(hostRoot, "system/priv-app/StandardApp"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/etc/classpaths"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/framework/arm64"), 0755))

	buildProp := `ro.product.cpu.abilist=arm64-v8a
ro.product.cpu.abilist64=arm64-v8a
ro.build.version.sdk=34
ro.build.version.codename=REL
ro.build.version.known_codenames=REL
ro.bionic.arch=arm64-v8a
`
	must(os.MkdirAll(filepath.Join(hostRoot, "system/etc/permissions"), 0755))
	// Mock shared library libA (present) which requires libB (missing)
	must(os.WriteFile(filepath.Join(hostRoot, "system/etc/permissions/libA.xml"), []byte(`<permissions><library name="libA" file="/system/framework/libA.jar" dependency="libB"/></permissions>`), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/libA.jar"), []byte("libA jar content"), 0644))

	must(os.WriteFile(filepath.Join(hostRoot, "system/build.prop"), []byte(buildProp), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/etc/classpaths/bootclasspath.pb"), []byte("pb content"), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/arm64/boot.art"), []byte("art content"), 0644))
	must(createApkWithDex(filepath.Join(hostRoot, "system/priv-app/StandardApp/StandardApp.apk")))

	derivePath := filepath.Join(tempDir, "derive_classpath")
	must(os.WriteFile(derivePath, []byte("#!/bin/bash\necho \"export DEX2OATBOOTCLASSPATH /system/framework/core-oj.jar\"\necho \"export BOOTCLASSPATH /system/framework/core-oj.jar\"\n"), 0755))

	aapt2Path := filepath.Join(tempDir, "aapt2")
	// uses-library-not-required is optional uses library!
	must(os.WriteFile(aapt2Path, []byte("#!/bin/bash\necho \"targetSdkVersion:'34'\"\necho \"uses-library-not-required:'libA'\"\n"), 0755))

	cfg := config{
		Partition:             "system",
		NumBuckets:            1,
		OutDir:                filepath.Join(tempDir, "out"),
		Threads:               1,
		DeriveClasspathPath:   derivePath,
		Aapt2Path:             aapt2Path,
		DefaultCompilerFilter: "speed",
	}

	fs := &mockFs{hostRoot: hostRoot}

	if err := run(fs, cfg, tempDir); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	outFiles := must2(os.ReadDir(cfg.OutDir))
	var foundManifest bool
	for _, f := range outFiles {
		if !strings.HasSuffix(f.Name(), ".zip") {
			continue
		}

		zipPath := filepath.Join(cfg.OutDir, f.Name())
		r, err := zip.OpenReader(zipPath)
		if err != nil {
			t.Fatalf("failed to open generated zip %s: %v", f.Name(), err)
		}

		for _, zf := range r.File {
			if zf.Name == "commands.json" {
				foundManifest = true
				rc := must2(zf.Open())
				data := must2(io.ReadAll(rc))
				rc.Close()

				var manifest manifest
				if err := json.Unmarshal(data, &manifest); err != nil {
					t.Fatalf("failed to parse commands.json: %v", err)
				}

				if len(manifest.Commands) == 0 {
					continue
				}

				cmd := manifest.Commands[0]
				argsStr := strings.Join(cmd.Args, " ")

				// 1. Compiler filter should remain speed (not fallback to verify!)
				if !strings.Contains(argsStr, "--compiler-filter=speed") {
					t.Errorf("expected --compiler-filter=speed in manifest: %s", argsStr)
				}

				// 2. CLC should contain libA but NOT libB
				var clcArg string
				for _, arg := range cmd.Args {
					if strings.HasPrefix(arg, "--class-loader-context=") {
						clcArg = arg
						break
					}
				}
				if !strings.Contains(clcArg, "libA.jar") {
					t.Errorf("expected libA.jar in --class-loader-context, got: %s", clcArg)
				}
				if strings.Contains(clcArg, "libB.jar") {
					t.Errorf("unexpected libB.jar in --class-loader-context, got: %s", clcArg)
				}
			}
		}
		r.Close()
	}

	if !foundManifest {
		t.Errorf("failed to find any commands.json in generated buckets")
	}
}

func TestRun_WithRequiredUsesLibraryMissingDependency(t *testing.T) {
	tempDir := must2(os.MkdirTemp("", "generate_bucket_test_req_missing_dep"))
	defer os.RemoveAll(tempDir)

	hostRoot := filepath.Join(tempDir, "host_root")
	must(os.MkdirAll(filepath.Join(hostRoot, "system/priv-app/StandardApp"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/etc/classpaths"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/framework/arm64"), 0755))

	buildProp := `ro.product.cpu.abilist=arm64-v8a
ro.product.cpu.abilist64=arm64-v8a
ro.build.version.sdk=34
ro.build.version.codename=REL
ro.build.version.known_codenames=REL
ro.bionic.arch=arm64-v8a
`
	must(os.WriteFile(filepath.Join(hostRoot, "system/build.prop"), []byte(buildProp), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/etc/classpaths/bootclasspath.pb"), []byte("pb content"), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/arm64/boot.art"), []byte("art content"), 0644))
	must(createApkWithDex(filepath.Join(hostRoot, "system/priv-app/StandardApp/StandardApp.apk")))

	derivePath := filepath.Join(tempDir, "derive_classpath")
	must(os.WriteFile(derivePath, []byte("#!/bin/bash\necho \"export DEX2OATBOOTCLASSPATH /system/framework/core-oj.jar\"\necho \"export BOOTCLASSPATH /system/framework/core-oj.jar\"\n"), 0755))

	aapt2Path := filepath.Join(tempDir, "aapt2")
	// libA is required uses library!
	must(os.WriteFile(aapt2Path, []byte("#!/bin/bash\necho \"targetSdkVersion:'34'\"\necho \"uses-library:'libA'\"\n"), 0755))

	cfg := config{
		Partition:             "system",
		NumBuckets:            1,
		OutDir:                filepath.Join(tempDir, "out"),
		Threads:               1,
		DeriveClasspathPath:   derivePath,
		Aapt2Path:             aapt2Path,
		DefaultCompilerFilter: "speed",
	}

	fs := &mockFs{hostRoot: hostRoot}

	// This should fail because libA (required) is missing from the context
	err := run(fs, cfg, tempDir)
	if err == nil {
		t.Fatalf("expected run to fail due to missing required uses-library, but it succeeded")
	}
	if !strings.Contains(err.Error(), "required shared library \"libA\" not found") {
		t.Errorf("expected error about missing required library libA, got: %v", err)
	}
}

func runCompatTest(t *testing.T, targetSdkVersion string, usesLibraries, usesOptionalLibraries []string, mockLibraries []string, expectedClc string, expectError bool) {
	tempDir := must2(os.MkdirTemp("", "generate_bucket_compat_test"))
	defer os.RemoveAll(tempDir)

	hostRoot := filepath.Join(tempDir, "host_root")
	must(os.MkdirAll(filepath.Join(hostRoot, "system/priv-app/StandardApp"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/etc/classpaths"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/framework/arm64"), 0755))

	buildProp := `ro.product.cpu.abilist=arm64-v8a
ro.product.cpu.abilist64=arm64-v8a
ro.build.version.sdk=34
ro.build.version.codename=REL
ro.build.version.known_codenames=REL
ro.bionic.arch=arm64-v8a
`
	must(os.WriteFile(filepath.Join(hostRoot, "system/build.prop"), []byte(buildProp), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/etc/classpaths/bootclasspath.pb"), []byte("pb content"), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/arm64/boot.art"), []byte("art content"), 0644))
	must(createApkWithDex(filepath.Join(hostRoot, "system/priv-app/StandardApp/StandardApp.apk")))

	must(os.MkdirAll(filepath.Join(hostRoot, "system/etc/permissions"), 0755))
	for _, lib := range mockLibraries {
		must(os.WriteFile(filepath.Join(hostRoot, fmt.Sprintf("system/etc/permissions/%s.xml", lib)),
			[]byte(fmt.Sprintf(`<permissions><library name="%s" file="/system/framework/%s.jar"/></permissions>`, lib, lib)), 0644))
		must(os.WriteFile(filepath.Join(hostRoot, fmt.Sprintf("system/framework/%s.jar", lib)), []byte("jar content"), 0644))
	}

	derivePath := filepath.Join(tempDir, "derive_classpath")
	must(os.WriteFile(derivePath, []byte("#!/bin/bash\necho \"export DEX2OATBOOTCLASSPATH /system/framework/core-oj.jar\"\necho \"export BOOTCLASSPATH /system/framework/core-oj.jar\"\n"), 0755))

	aapt2Path := filepath.Join(tempDir, "aapt2")
	var aapt2Out strings.Builder
	aapt2Out.WriteString(fmt.Sprintf("echo \"targetSdkVersion:'%s'\"\n", targetSdkVersion))
	for _, lib := range usesLibraries {
		aapt2Out.WriteString(fmt.Sprintf("echo \"uses-library:'%s'\"\n", lib))
	}
	for _, lib := range usesOptionalLibraries {
		aapt2Out.WriteString(fmt.Sprintf("echo \"uses-library-not-required:'%s'\"\n", lib))
	}
	must(os.WriteFile(aapt2Path, []byte("#!/bin/bash\n"+aapt2Out.String()), 0755))

	cfg := config{
		Partition:             "system",
		NumBuckets:            1,
		OutDir:                filepath.Join(tempDir, "out"),
		Threads:               1,
		DeriveClasspathPath:   derivePath,
		Aapt2Path:             aapt2Path,
		DefaultCompilerFilter: "speed",
	}

	fs := &mockFs{hostRoot: hostRoot}

	err := run(fs, cfg, tempDir)
	if expectError {
		if err == nil {
			t.Fatalf("expected run to fail, but it succeeded")
		}
		return
	}
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}

	outFiles := must2(os.ReadDir(cfg.OutDir))
	var foundManifest bool
	for _, f := range outFiles {
		if !strings.HasSuffix(f.Name(), ".zip") {
			continue
		}

		zipPath := filepath.Join(cfg.OutDir, f.Name())
		r, err := zip.OpenReader(zipPath)
		if err != nil {
			t.Fatalf("failed to open generated zip %s: %v", f.Name(), err)
		}

		for _, zf := range r.File {
			if zf.Name == "commands.json" {
				foundManifest = true
				rc := must2(zf.Open())
				data := must2(io.ReadAll(rc))
				rc.Close()

				var manifest manifest
				if err := json.Unmarshal(data, &manifest); err != nil {
					t.Fatalf("failed to parse commands.json: %v", err)
				}

				if len(manifest.Commands) == 0 {
					continue
				}

				cmd := manifest.Commands[0]
				var clcArg string
				for _, arg := range cmd.Args {
					if strings.HasPrefix(arg, "--class-loader-context=") {
						clcArg = arg
						break
					}
				}
				expectedClcArg := "--class-loader-context=" + expectedClc
				if clcArg != expectedClcArg {
					t.Errorf("expected %q, got: %q", expectedClcArg, clcArg)
				}
			}
		}
		r.Close()
	}

	if !foundManifest {
		t.Errorf("failed to find any commands.json in generated buckets")
	}
}

func TestRun_WearSdkRemoved(t *testing.T) {
	runCompatTest(t, "34", []string{"wear-sdk"}, nil, []string{"wear-sdk"}, "PCL[]", false)
}

func TestRun_IkeRemoved(t *testing.T) {
	runCompatTest(t, "34", []string{"android.net.ipsec.ike"}, nil, []string{"android.net.ipsec.ike"}, "PCL[]", false)
}

func TestRun_MapsRemoved(t *testing.T) {
	runCompatTest(t, "34", []string{"com.google.android.maps"}, nil, []string{"com.google.android.maps"}, "PCL[]", false)
}

func TestRun_OrgApacheHttpLegacyAdded(t *testing.T) {
	runCompatTest(t, "27", nil, nil,
		[]string{"org.apache.http.legacy", "android.hidl.base-V1.0-java", "android.hidl.manager-V1.0-java", "android.test.base"},
		"PCL[]{PCL[host_root/system/framework/android.test.base.jar]#PCL[host_root/system/framework/android.hidl.manager-V1.0-java.jar]#PCL[host_root/system/framework/android.hidl.base-V1.0-java.jar]#PCL[host_root/system/framework/org.apache.http.legacy.jar]}",
		false)
}

func TestRun_AndroidHidlAdded(t *testing.T) {
	runCompatTest(t, "28", nil, nil,
		[]string{"android.hidl.base-V1.0-java", "android.hidl.manager-V1.0-java", "android.test.base"},
		"PCL[]{PCL[host_root/system/framework/android.test.base.jar]#PCL[host_root/system/framework/android.hidl.manager-V1.0-java.jar]#PCL[host_root/system/framework/android.hidl.base-V1.0-java.jar]}",
		false)
}

func TestRun_AndroidHidlRemoved(t *testing.T) {
	// target 29 -> HIDL removed, but test.base added (requires test.base in context)
	runCompatTest(t, "29", []string{"android.hidl.base-V1.0-java", "android.hidl.manager-V1.0-java"}, nil,
		[]string{"android.hidl.base-V1.0-java", "android.hidl.manager-V1.0-java", "android.test.base"},
		"PCL[]{PCL[host_root/system/framework/android.test.base.jar]}",
		false)
}

func TestRun_AndroidTestRunnerSplit(t *testing.T) {
	// target 30 -> runner split (adds mock and base implicitly)
	runCompatTest(t, "30", []string{"android.test.runner"}, nil,
		[]string{"android.test.runner", "android.test.mock", "android.test.base"},
		"PCL[]{PCL[host_root/system/framework/android.test.base.jar]#PCL[host_root/system/framework/android.test.mock.jar]#PCL[host_root/system/framework/android.test.runner.jar]}",
		false)
}

func TestRun_AndroidTestBaseAdded_Legacy(t *testing.T) {
	runCompatTest(t, "29", nil, nil, []string{"android.test.base"},
		"PCL[]{PCL[host_root/system/framework/android.test.base.jar]}",
		false)
}

func TestRun_AndroidTestBaseAdded_Implicit(t *testing.T) {
	runCompatTest(t, "30", []string{"android.test.runner"}, nil,
		[]string{"android.test.runner", "android.test.base", "android.test.mock"},
		"PCL[]{PCL[host_root/system/framework/android.test.base.jar]#PCL[host_root/system/framework/android.test.mock.jar]#PCL[host_root/system/framework/android.test.runner.jar]}",
		false)
}

func TestRun_ApexSharedLibraryPruning(t *testing.T) {
	tempDir := must2(os.MkdirTemp("", "generate_bucket_apex_pruning_test"))
	defer os.RemoveAll(tempDir)

	hostRoot := filepath.Join(tempDir, "host_root")
	must(os.MkdirAll(filepath.Join(hostRoot, "system/priv-app/StandardApp"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/etc/classpaths"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/framework/arm64"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/etc/permissions"), 0755))

	must(os.WriteFile(filepath.Join(hostRoot, "system/etc/permissions/libApexIgnored.xml"),
		[]byte(`<permissions><library name="libApexIgnored" file="/system/framework/libApexIgnored.jar" on-bootclasspath-since="34"/></permissions>`), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/libApexIgnored.jar"), []byte("jar content"), 0644))

	must(os.WriteFile(filepath.Join(hostRoot, "system/etc/permissions/libApexNotIgnored.xml"),
		[]byte(`<permissions><library name="libApexNotIgnored" file="/system/framework/libApexNotIgnored.jar" on-bootclasspath-since="35"/></permissions>`), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/libApexNotIgnored.jar"), []byte("jar content"), 0644))

	buildProp := `ro.product.cpu.abilist=arm64-v8a
ro.product.cpu.abilist64=arm64-v8a
ro.build.version.sdk=34
ro.build.version.codename=REL
ro.build.version.known_codenames=REL
ro.bionic.arch=arm64-v8a
`
	must(os.WriteFile(filepath.Join(hostRoot, "system/build.prop"), []byte(buildProp), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/etc/classpaths/bootclasspath.pb"), []byte("pb content"), 0644))
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/arm64/boot.art"), []byte("art content"), 0644))
	must(createApkWithDex(filepath.Join(hostRoot, "system/priv-app/StandardApp/StandardApp.apk")))

	derivePath := filepath.Join(tempDir, "derive_classpath")
	must(os.WriteFile(derivePath, []byte("#!/bin/bash\necho \"export DEX2OATBOOTCLASSPATH /system/framework/core-oj.jar\"\necho \"export BOOTCLASSPATH /system/framework/core-oj.jar\"\n"), 0755))

	aapt2Path := filepath.Join(tempDir, "aapt2")
	aapt2Out := `echo "targetSdkVersion:'33'"
echo "uses-library:'libApexIgnored'"
echo "uses-library:'libApexNotIgnored'"
`
	must(os.WriteFile(aapt2Path, []byte("#!/bin/bash\n"+aapt2Out), 0755))

	cfg := config{
		Partition:             "system",
		NumBuckets:            1,
		OutDir:                filepath.Join(tempDir, "out"),
		Threads:               1,
		DeriveClasspathPath:   derivePath,
		Aapt2Path:             aapt2Path,
		DefaultCompilerFilter: "speed",
	}

	fs := &mockFs{hostRoot: hostRoot}

	if err := run(fs, cfg, tempDir); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	outFiles := must2(os.ReadDir(cfg.OutDir))
	var foundManifest bool
	for _, f := range outFiles {
		if !strings.HasSuffix(f.Name(), ".zip") {
			continue
		}

		zipPath := filepath.Join(cfg.OutDir, f.Name())
		r, err := zip.OpenReader(zipPath)
		if err != nil {
			t.Fatalf("failed to open generated zip %s: %v", f.Name(), err)
		}

		for _, zf := range r.File {
			if zf.Name == "commands.json" {
				foundManifest = true
				rc := must2(zf.Open())
				data := must2(io.ReadAll(rc))
				rc.Close()

				var manifest manifest
				if err := json.Unmarshal(data, &manifest); err != nil {
					t.Fatalf("failed to parse commands.json: %v", err)
				}

				if len(manifest.Commands) == 0 {
					continue
				}

				cmd := manifest.Commands[0]
				var clcArg string
				for _, arg := range cmd.Args {
					if strings.HasPrefix(arg, "--class-loader-context=") {
						clcArg = arg
						break
					}
				}

				expectedClc := "PCL[]{PCL[host_root/system/framework/libApexNotIgnored.jar]}"
				expectedClcArg := "--class-loader-context=" + expectedClc
				if clcArg != expectedClcArg {
					t.Errorf("expected %q, got: %q", expectedClcArg, clcArg)
				}
			}
		}
		r.Close()
	}

	if !foundManifest {
		t.Errorf("failed to find any commands.json in generated buckets")
	}
}

func TestRun_MissingSharedLibrary(t *testing.T) {
	tempDir := must2(os.MkdirTemp("", "generate_bucket_test"))
	defer os.RemoveAll(tempDir)

	hostRoot := filepath.Join(tempDir, "host_root")
	must(os.MkdirAll(filepath.Join(hostRoot, "system/app/MyApp"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/etc/classpaths"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/framework/arm64"), 0755))

	// Mock build.prop
	buildProp := `ro.product.cpu.abilist=arm64-v8a
ro.product.cpu.abilist64=arm64-v8a
ro.build.version.sdk=34
ro.build.version.codename=REL
ro.build.version.known_codenames=REL
ro.bionic.arch=arm64-v8a
`
	must(os.WriteFile(filepath.Join(hostRoot, "system/build.prop"), []byte(buildProp), 0644))

	// Mock bootclasspath.pb
	must(os.WriteFile(filepath.Join(hostRoot, "system/etc/classpaths/bootclasspath.pb"), []byte("pb content"), 0644))

	// Mock boot.art
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/arm64/boot.art"), []byte("art content"), 0644))

	// Mock APK
	must(createApkWithDex(filepath.Join(hostRoot, "system/app/MyApp/MyApp.apk")))

	// Mock tools
	derivePath := filepath.Join(tempDir, "derive_classpath")
	must(os.WriteFile(derivePath, []byte("#!/bin/bash\necho \"export DEX2OATBOOTCLASSPATH /system/framework/core-oj.jar\"\necho \"export BOOTCLASSPATH /system/framework/core-oj.jar\"\n"), 0755))

	aapt2Path := filepath.Join(tempDir, "aapt2")
	// Mock aapt2 to return a required library "missing-lib"
	must(os.WriteFile(aapt2Path, []byte("#!/bin/bash\necho \"targetSdkVersion:'34'\"\necho \"uses-library:'missing-lib'\"\n"), 0755))

	cfg := config{
		Partition:           "system",
		NumBuckets:          4,
		OutDir:              filepath.Join(tempDir, "out"),
		Threads:             1,
		DeriveClasspathPath: derivePath,
		Aapt2Path:           aapt2Path,
	}

	fs := &mockFs{hostRoot: hostRoot}

	err := run(fs, cfg, tempDir)
	if err == nil {
		t.Fatalf("expected run to fail due to missing shared library, but it succeeded")
	}

	expectedErrSubstr := `failed to resolve shared library deps for /system/app/MyApp/MyApp.apk: required shared library "missing-lib" not found in context`
	if !strings.Contains(err.Error(), expectedErrSubstr) {
		t.Errorf("expected error to contain %q, but got: %v", expectedErrSubstr, err)
	}
}

func TestRun_AppIdCollision(t *testing.T) {
	tempDir := must2(os.MkdirTemp("", "generate_bucket_test_collision"))
	defer os.RemoveAll(tempDir)

	hostRoot := filepath.Join(tempDir, "host_root")
	must(os.MkdirAll(filepath.Join(hostRoot, "system/app/MyApp"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/priv-app/MyApp"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/etc/classpaths"), 0755))
	must(os.MkdirAll(filepath.Join(hostRoot, "system/framework/arm64"), 0755))

	// Mock build.prop
	buildProp := `ro.product.cpu.abilist=arm64-v8a
ro.product.cpu.abilist64=arm64-v8a
ro.build.version.sdk=34
ro.build.version.codename=REL
ro.build.version.known_codenames=REL
ro.bionic.arch=arm64-v8a
`
	must(os.WriteFile(filepath.Join(hostRoot, "system/build.prop"), []byte(buildProp), 0644))

	// Mock bootclasspath.pb
	must(os.WriteFile(filepath.Join(hostRoot, "system/etc/classpaths/bootclasspath.pb"), []byte("pb content"), 0644))

	// Mock boot.art
	must(os.WriteFile(filepath.Join(hostRoot, "system/framework/arm64/boot.art"), []byte("art content"), 0644))

	// Mock APKs
	must(createApkWithDex(filepath.Join(hostRoot, "system/app/MyApp/MyApp.apk")))
	must(createApkWithDex(filepath.Join(hostRoot, "system/priv-app/MyApp/MyApp.apk")))

	// Mock tools
	derivePath := filepath.Join(tempDir, "derive_classpath")
	must(os.WriteFile(derivePath, []byte("#!/bin/bash\necho \"export DEX2OATBOOTCLASSPATH /system/framework/core-oj.jar\"\necho \"export BOOTCLASSPATH /system/framework/core-oj.jar\"\n"), 0755))

	aapt2Path := filepath.Join(tempDir, "aapt2")
	must(os.WriteFile(aapt2Path, []byte("#!/bin/bash\necho \"targetSdkVersion:'34'\"\n"), 0755))

	cfg := config{
		Partition:           "system",
		NumBuckets:          4,
		OutDir:              filepath.Join(tempDir, "out"),
		Threads:             1,
		DeriveClasspathPath: derivePath,
		Aapt2Path:           aapt2Path,
	}

	fs := &mockFs{hostRoot: hostRoot}

	if err := run(fs, cfg, tempDir); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	// Verify output
	outFiles := must2(os.ReadDir(cfg.OutDir))

	// We want to verify that both APKs are in the zip files and they don't collide.
	// We can check if commands.json has both commands with correct paths.
	var foundApp, foundPrivApp bool
	for _, f := range outFiles {
		if !strings.HasSuffix(f.Name(), ".zip") {
			continue
		}

		zipPath := filepath.Join(cfg.OutDir, f.Name())
		r, err := zip.OpenReader(zipPath)
		if err != nil {
			t.Fatalf("failed to open generated zip %s: %v", f.Name(), err)
		}

		for _, zf := range r.File {
			if zf.Name == "commands.json" {
				rc := must2(zf.Open())
				data := must2(io.ReadAll(rc))
				rc.Close()

				var manifest manifest
				if err := json.Unmarshal(data, &manifest); err != nil {
					t.Fatalf("failed to parse commands.json: %v", err)
				}

				for _, cmd := range manifest.Commands {
					argsStr := strings.Join(cmd.Args, " ")
					if strings.Contains(argsStr, "--dex-file=apps/app/MyApp/MyApp.apk") {
						foundApp = true
					}
					if strings.Contains(argsStr, "--dex-file=apps/priv-app/MyApp/MyApp.apk") {
						foundPrivApp = true
					}
				}
			}
		}
		r.Close()
	}

	if !foundApp {
		t.Errorf("failed to find command for apps/app/MyApp/MyApp.apk")
	}
	if !foundPrivApp {
		t.Errorf("failed to find command for apps/priv-app/MyApp/MyApp.apk")
	}
}
