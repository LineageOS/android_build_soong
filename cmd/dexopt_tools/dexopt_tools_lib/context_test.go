package dexopt_tools_lib

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
)

type mockFsForContext struct {
	files    map[string]string
	hostRoot string
	dirs     map[string][]string
}

func (m *mockFsForContext) PullFiles(devicePaths []DevicePath) ([]HostPath, error) {
	var res []HostPath
	for _, p := range devicePaths {
		hostPath := m.GetFileOnHost(p)
		if content, ok := m.files[p.String()]; ok {
			if err := os.MkdirAll(hostPath.Dir().String(), 0755); err != nil {
				panic(fmt.Sprintf("MkdirAll failed for %s: %v", hostPath.Dir(), err))
			}
			if err := os.WriteFile(hostPath.String(), []byte(content), 0644); err != nil {
				panic(fmt.Sprintf("WriteFile failed for %s: %v", hostPath, err))
			}
		} else {
			return nil, os.ErrNotExist
		}
		res = append(res, hostPath)
	}
	return res, nil
}

func (m *mockFsForContext) GetFileOnHost(devicePath DevicePath) HostPath {
	return HostPath(filepath.Join(m.hostRoot, devicePath.String()))
}

func (m *mockFsForContext) ListDir(devicePath DevicePath, dirsOnly bool) ([]DevicePath, error) {
	if entries, ok := m.dirs[devicePath.String()]; ok {
		var res []DevicePath
		for _, e := range entries {
			res = append(res, DevicePath(filepath.Join(devicePath.String(), e)))
		}
		return res, nil
	}
	return nil, nil
}

func (m *mockFsForContext) Exists(devicePath DevicePath) (bool, error) {
	_, ok := m.files[devicePath.String()]
	if !ok {
		_, ok = m.dirs[devicePath.String()]
	}
	return ok, nil
}

func TestGetInstructionSet(t *testing.T) {
	ctx := Context{
		Properties: map[string]string{
			"ro.product.cpu.abilist": "arm64-v8a,armeabi-v7a",
		},
	}
	if isa := ctx.GetInstructionSet(); isa != "arm64" {
		t.Errorf("expected arm64, got %v", isa)
	}

	ctx.Properties["ro.product.cpu.abilist"] = "x86_64,x86"
	if isa := ctx.GetInstructionSet(); isa != "x86_64" {
		t.Errorf("expected x86_64, got %v", isa)
	}
}

func TestInitSharedLibraries(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "context_test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	fs := &mockFsForContext{
		hostRoot: tempDir,
		dirs: map[string][]string{
			"/apex":                   {},
			"/system/etc/permissions": {"platform.xml"},
			"/vendor/etc/permissions": {"vendor.xml"},
		},
		files: map[string]string{
			"/system/etc/permissions/platform.xml": `
<permissions>
    <library name="android.test.base" file="/system/framework/android.test.base.jar" />
</permissions>`,
			"/vendor/etc/permissions/vendor.xml": `
<permissions>
    <library name="vendor.lib" file="/vendor/framework/vendor.lib.jar" dependency="android.test.base" />
</permissions>`,
			"/system/framework/android.test.base.jar": "jar_content",
			"/vendor/framework/vendor.lib.jar":        "jar_content",
		},
	}

	ctx := Context{
		Fs:         fs,
		Properties: map[string]string{},
	}

	libs, err := ctx.InitSharedLibraries()
	if err != nil {
		t.Fatalf("InitSharedLibraries failed: %v", err)
	}

	if len(libs) != 2 {
		t.Errorf("expected 2 libraries, got %v", len(libs))
	}

	lib1 := libs["android.test.base"]
	if lib1 == nil || lib1.Path != "/system/framework/android.test.base.jar" {
		t.Errorf("unexpected lib1: %v", lib1)
	}

	lib2 := libs["vendor.lib"]
	if lib2 == nil || lib2.Path != "/vendor/framework/vendor.lib.jar" || !reflect.DeepEqual(lib2.Deps, []string{"android.test.base"}) {
		t.Errorf("unexpected lib2: %v", lib2)
	}
}

func TestInitSharedLibraries_PruningAndApexLibrary(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "context_test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	fs := &mockFsForContext{
		hostRoot: tempDir,
		dirs: map[string][]string{
			"/apex":                   {},
			"/system/etc/permissions": {"platform.xml"},
			"/vendor/etc/permissions": {"vendor.xml"},
		},
		files: map[string]string{
			"/system/etc/permissions/platform.xml": `
<permissions>
    <library name="android.test.base" file="/system/framework/android.test.base.jar" />
    <apex-library name="apex.lib" file="/apex/com.android.apex/javalib/apex.lib.jar" dependency="android.test.base" />
</permissions>`,
			"/vendor/etc/permissions/vendor.xml": `
<permissions>
    <library name="vendor.lib" file="/vendor/framework/vendor.lib.jar" dependency="apex.lib" />
</permissions>`,
			"/system/framework/android.test.base.jar":     "jar_content",
			"/apex/com.android.apex/javalib/apex.lib.jar": "jar_content",
			"/vendor/framework/vendor.lib.jar":            "jar_content",
		},
	}

	ctx := Context{
		Fs:         fs,
		Properties: map[string]string{},
		Classpaths: map[string][]DevicePath{
			"BOOTCLASSPATH": {"/system/framework/android.test.base.jar"},
		},
	}

	libs, err := ctx.InitSharedLibraries()
	if err != nil {
		t.Fatalf("InitSharedLibraries failed: %v", err)
	}

	// We expect 3 libraries registered (including the BCP one)
	if len(libs) != 3 {
		t.Errorf("expected 3 libraries, got %v", len(libs))
	}

	// android.test.base is in BCP, so it is registered
	bcpLib := libs["android.test.base"]
	if bcpLib == nil {
		t.Errorf("expected android.test.base to be registered")
	}

	// apex.lib is parsed from <apex-library>
	apexLib := libs["apex.lib"]
	if apexLib == nil || apexLib.Path != "/apex/com.android.apex/javalib/apex.lib.jar" {
		t.Errorf("unexpected apexLib: %v", apexLib)
	}

	// apex.lib depends on android.test.base (which is in BCP), so it should be pruned!
	if len(apexLib.Deps) != 0 {
		t.Errorf("expected apex.lib deps to be pruned, got %v", apexLib.Deps)
	}

	// vendor.lib depends on apex.lib (which is NOT in BCP), so it should NOT be pruned!
	vendorLib := libs["vendor.lib"]
	if vendorLib == nil || !reflect.DeepEqual(vendorLib.Deps, []string{"apex.lib"}) {
		t.Errorf("unexpected vendorLib: %v", vendorLib)
	}
}

func TestInitClasspaths(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "context_test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	derivePath := filepath.Join(tempDir, "derive_classpath")
	deriveContent := `#!/bin/bash
echo "export DEX2OATBOOTCLASSPATH /system/framework/core-oj.jar"
echo "export BOOTCLASSPATH /system/framework/core-oj.jar:/system/framework/core-libart.jar"
`
	os.WriteFile(derivePath, []byte(deriveContent), 0755)

	fs := &mockFsForContext{
		hostRoot: tempDir,
		dirs: map[string][]string{
			"/apex": {},
		},
		files: map[string]string{
			"/system/etc/classpaths/bootclasspath.pb": "pb content",
			"/system/framework/core-oj.jar":           "jar",
			"/system/framework/core-libart.jar":       "jar",
		},
	}

	ctx := Context{
		Fs: fs,
		ToolPaths: map[string]ToolPath{
			"derive_classpath": ToolPath(derivePath),
		},
		Properties: map[string]string{
			"ro.build.version.sdk": "34",
		},
	}

	classpaths, err := ctx.InitClasspaths()
	if err != nil {
		t.Fatalf("InitClasspaths failed: %v", err)
	}

	if !reflect.DeepEqual(classpaths["DEX2OATBOOTCLASSPATH"], []DevicePath{"/system/framework/core-oj.jar"}) {
		t.Errorf("unexpected DEX2OATBOOTCLASSPATH: %v", classpaths["DEX2OATBOOTCLASSPATH"])
	}

	if !reflect.DeepEqual(classpaths["BOOTCLASSPATH"], []DevicePath{"/system/framework/core-oj.jar", "/system/framework/core-libart.jar"}) {
		t.Errorf("unexpected BOOTCLASSPATH: %v", classpaths["BOOTCLASSPATH"])
	}
}

func TestInitSharedLibraries_MissingJar(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "context_test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	fs := &mockFsForContext{
		hostRoot: tempDir,
		dirs: map[string][]string{
			"/apex":                   {},
			"/system/etc/permissions": {"platform.xml"},
			"/vendor/etc/permissions": {"vendor.xml"},
		},
		files: map[string]string{
			"/system/etc/permissions/platform.xml": `
<permissions>
    <library name="android.test.base" file="/system/framework/android.test.base.jar" />
</permissions>`,
			"/vendor/etc/permissions/vendor.xml": `
<permissions>
    <library name="vendor.lib" file="/vendor/framework/vendor.lib.jar" dependency="android.test.base" />
</permissions>`,
			"/system/framework/android.test.base.jar": "jar_content",
			// "/vendor/framework/vendor.lib.jar" is missing!
		},
	}

	ctx := Context{
		Fs:         fs,
		Properties: map[string]string{},
	}

	libs, err := ctx.InitSharedLibraries()
	if err != nil {
		t.Fatalf("InitSharedLibraries failed: %v", err)
	}

	if len(libs) != 1 {
		t.Errorf("expected 1 library (vendor.lib should be filtered out), got %v", len(libs))
	}

	if libs["android.test.base"] == nil {
		t.Errorf("expected android.test.base to be present")
	}

	if libs["vendor.lib"] != nil {
		t.Errorf("expected vendor.lib to be absent")
	}
}

func TestIsAtLeastSdkLevel(t *testing.T) {
	tests := []struct {
		deviceSdk      int
		deviceCodename string
		targetLevel    string
		expected       bool
	}{
		{33, "REL", "33", true},
		{34, "REL", "33", true},
		{33, "REL", "34", false},
		{33, "Tiramisu", "Tiramisu", true},
		{33, "UpsideDownCake", "UpsideDownCake", true},
		{33, "UpsideDownCake", "34", true},
		{33, "UpsideDownCake", "Tiramisu", true},
		{33, "UpsideDownCake", "VanillaIceCream", true},
		{33, "REL", "UnknownLevel", false},
		{35, "FutureCodename", "FutureCodename", true},
	}

	for _, tc := range tests {
		ctx := Context{
			Properties: map[string]string{
				"ro.build.version.sdk":      strconv.Itoa(tc.deviceSdk),
				"ro.build.version.codename": tc.deviceCodename,
			},
		}
		res := ctx.IsAtLeastSdkLevel(tc.targetLevel)
		if res != tc.expected {
			t.Errorf("device(sdk=%d, codename=%q) IsAtLeastSdkLevel(%q) = %v; expected %v",
				tc.deviceSdk, tc.deviceCodename, tc.targetLevel, res, tc.expected)
		}
	}
}
