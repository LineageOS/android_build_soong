package dexopt_tools_lib

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type mockFsForProps struct {
	files    map[string]string
	hostRoot string
}

func (m *mockFsForProps) PullFiles(devicePaths []DevicePath) ([]HostPath, error) {
	var res []HostPath
	for _, p := range devicePaths {
		hostPath := m.GetFileOnHost(p)
		if content, ok := m.files[p.String()]; ok {
			os.MkdirAll(hostPath.Dir().String(), 0755)
			os.WriteFile(hostPath.String(), []byte(content), 0644)
		} else {
			return nil, os.ErrNotExist
		}
		res = append(res, hostPath)
	}
	return res, nil
}

func (m *mockFsForProps) GetFileOnHost(devicePath DevicePath) HostPath {
	return HostPath(filepath.Join(m.hostRoot, devicePath.String()))
}

func (m *mockFsForProps) ListDir(devicePath DevicePath, dirsOnly bool) ([]DevicePath, error) {
	return nil, nil
}

func (m *mockFsForProps) Exists(devicePath DevicePath) (bool, error) {
	_, ok := m.files[devicePath.String()]
	return ok, nil
}

func TestLoadProperties(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "prop_test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	fs := &mockFsForProps{
		hostRoot: tempDir,
		files: map[string]string{
			"/system/build.prop": `
ro.product.cpu.abilist=arm64-v8a,armeabi-v7a
ro.build.version.sdk=34
import /vendor/build.prop
import /product/build.prop? *
`,
			"/vendor/build.prop": `
ro.vendor.build.version.sdk=34
`,
			"/product/build.prop": `
ro.product.build.version.sdk=34
`,
		},
	}

	props, err := loadProperties(fs, "")
	if err != nil {
		t.Fatalf("loadProperties failed: %v", err)
	}

	if props["ro.product.cpu.abilist"] != "arm64-v8a,armeabi-v7a" {
		t.Errorf("expected arm64-v8a,armeabi-v7a, got %v", props["ro.product.cpu.abilist"])
	}
	if props["ro.build.version.sdk"] != "34" {
		t.Errorf("expected 34, got %v", props["ro.build.version.sdk"])
	}
	if props["ro.vendor.build.version.sdk"] != "34" {
		t.Errorf("expected 34, got %v", props["ro.vendor.build.version.sdk"])
	}
}

func TestLoadPropertiesWithBootconfig(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "prop_test_bootconfig")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	fs := &mockFsForProps{
		hostRoot: tempDir,
		files: map[string]string{
			"/system/build.prop": `
import /product/build_${ro.boot.hardware}.prop
`,
			"/product/build_generic_hardware.prop": `
ro.product.device=generic_device
`,
		},
	}

	// Test successful resolution with bootconfig
	props, err := loadProperties(fs, `androidboot.hardware="generic_hardware" androidboot.console=ttyS0`)
	if err != nil {
		t.Fatalf("loadProperties failed: %v", err)
	}

	if props["ro.boot.hardware"] != "generic_hardware" {
		t.Errorf("expected generic_hardware, got %v", props["ro.boot.hardware"])
	}
	if props["ro.boot.console"] != "ttyS0" {
		t.Errorf("expected ttyS0, got %v", props["ro.boot.console"])
	}
	if props["ro.product.device"] != "generic_device" {
		t.Errorf("expected generic_device, got %v", props["ro.product.device"])
	}

	// Test loading bootconfig from file (simulated on test caller side)
	bootconfigFile := filepath.Join(tempDir, "bootconfig.txt")
	err = os.WriteFile(bootconfigFile, []byte(`androidboot.hardware="generic_hardware" androidboot.console=ttyS0`), 0644)
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(bootconfigFile)
	if err != nil {
		t.Fatal(err)
	}
	propsFromFile, err := loadProperties(fs, string(content))
	if err != nil {
		t.Fatalf("loadProperties failed: %v", err)
	}
	if propsFromFile["ro.boot.hardware"] != "generic_hardware" {
		t.Errorf("expected generic_hardware, got %v", propsFromFile["ro.boot.hardware"])
	}

	// Test skipped import on resolution failure and check warnings
	var warnings []string
	oldLogger := logger
	logger = func(format string, v ...interface{}) {
		warnings = append(warnings, fmt.Sprintf(format, v...))
	}
	defer func() { logger = oldLogger }()

	fs2 := &mockFsForProps{
		hostRoot: tempDir,
		files: map[string]string{
			"/system/build.prop": `
import /product/build_${ro.boot.hardware}.prop
ro.system.status=ready
`,
		},
	}
	props2, err := loadProperties(fs2, "") // No bootconfig, so ro.boot.hardware is missing
	if err != nil {
		t.Fatalf("loadProperties failed: %v", err)
	}
	if props2["ro.system.status"] != "ready" {
		t.Errorf("expected ready, got %v", props2["ro.system.status"])
	}

	expectedWarnings := []string{
		`Warning: missing property "ro.boot.hardware" required to resolve import path "/product/build_${ro.boot.hardware}.prop"`,
		`Warning: skipping import "/product/build_${ro.boot.hardware}.prop" due to resolution failure`,
	}

	if len(warnings) != len(expectedWarnings) {
		t.Fatalf("expected %d warnings, got %d", len(expectedWarnings), len(warnings))
	}
	for i, w := range warnings {
		if w != expectedWarnings[i] {
			t.Errorf("expected warning %q, got %q", expectedWarnings[i], w)
		}
	}
}

func TestCheckFilter(t *testing.T) {
	if !checkFilter("ro.build.version.sdk", "") {
		t.Errorf("expected true for empty filter")
	}
	if !checkFilter("ro.build.version.sdk", "ro.build.version.sdk") {
		t.Errorf("expected true for exact match")
	}
	if !checkFilter("ro.build.version.sdk", "ro.build.version.*") {
		t.Errorf("expected true for prefix match")
	}
	if checkFilter("ro.build.version.sdk", "ro.product.*") {
		t.Errorf("expected false for mismatch prefix")
	}
}

func TestResolveImportPath(t *testing.T) {
	props := map[string]string{
		"ro.build.version.sdk": "34",
	}
	path, success := resolveImportPath("/vendor/etc/build_${ro.build.version.sdk}.prop", props)
	if !success {
		t.Fatal("expected success")
	}
	if path != "/vendor/etc/build_34.prop" {
		t.Errorf("expected /vendor/etc/build_34.prop, got %v", path)
	}

	// Test resolution failure and check warnings
	var warnings []string
	oldLogger := logger
	logger = func(format string, v ...interface{}) {
		warnings = append(warnings, fmt.Sprintf(format, v...))
	}
	defer func() { logger = oldLogger }()

	_, success2 := resolveImportPath("/vendor/etc/build_${ro.boot.hardware}.prop", props)
	if success2 {
		t.Fatal("expected failure")
	}

	expectedWarning := `Warning: missing property "ro.boot.hardware" required to resolve import path "/vendor/etc/build_${ro.boot.hardware}.prop"`
	if len(warnings) != 1 {
		t.Fatalf("expected 1 warning, got %d", len(warnings))
	}
	if warnings[0] != expectedWarning {
		t.Errorf("expected warning %q, got %q", expectedWarning, warnings[0])
	}
}

func TestInitRoCpuAbilist(t *testing.T) {
	props := map[string]string{
		"ro.vendor.product.cpu.abilist32": "armeabi-v7a",
		"ro.vendor.product.cpu.abilist64": "arm64-v8a",
	}
	initRoCpuAbilist(props)

	if props["ro.product.cpu.abilist"] != "arm64-v8a,armeabi-v7a" {
		t.Errorf("expected arm64-v8a,armeabi-v7a, got %v", props["ro.product.cpu.abilist"])
	}
}

func TestLoadProperties_MalformedLine(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "prop_test_malformed")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	var warnings []string
	oldLogger := logger
	logger = func(format string, v ...interface{}) {
		warnings = append(warnings, fmt.Sprintf(format, v...))
	}
	defer func() { logger = oldLogger }()

	fs := &mockFsForProps{
		hostRoot: tempDir,
		files: map[string]string{
			"/system/build.prop": `
valid.property=true
malformed line without equals sign
another.valid.property=123
`,
		},
	}

	props, err := loadProperties(fs, "")
	if err != nil {
		t.Fatalf("loadProperties should not fail on malformed line, but got: %v", err)
	}

	if props["valid.property"] != "true" {
		t.Errorf("expected true, got %v", props["valid.property"])
	}
	if props["another.valid.property"] != "123" {
		t.Errorf("expected 123, got %v", props["another.valid.property"])
	}

	foundWarning := false
	for _, w := range warnings {
		if strings.Contains(w, "malformed system property line") {
			foundWarning = true
			break
		}
	}
	if !foundWarning {
		t.Errorf("expected warning about malformed property line, got warnings: %v", warnings)
	}
}
