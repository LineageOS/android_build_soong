package dexopt_tools_lib

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// A simple mock for Context to test CLC encoding
func TestEncodeClc(t *testing.T) {
	hostRoot := t.TempDir()
	ctx := &Context{
		SharedLibraries: map[string]*SharedLibrary{
			"libA": {
				Name: "libA",
				Path: DevicePath("/system/framework/libA.jar"),
				Deps: []string{},
			},
			"libB": {
				Name: "libB",
				Path: DevicePath("/system/framework/libB.jar"),
				Deps: []string{"libA"},
			},
		},
		Fs: &mockFsForProps{
			hostRoot: hostRoot,
			files: map[string]string{
				"/system/framework/libA.jar": "mock jar A content",
				"/system/framework/libB.jar": "mock jar B content",
			},
		},
	}

	classpath := []DevicePath{DevicePath("/system/framework/foo.jar"), DevicePath("/system/framework/bar.jar")}

	// Test on device
	res, files, err := EncodeClc(ctx, classpath, []string{"libB"}, false)
	if err != nil {
		t.Fatal(err)
	}

	expected := "PCL[/system/framework/foo.jar:/system/framework/bar.jar]{PCL[/system/framework/libB.jar]{PCL[/system/framework/libA.jar]}}"
	if res != expected {
		t.Errorf("expected %q, got %q", expected, res)
	}

	expectedFiles := []string{
		filepath.Join(hostRoot, "system/framework/libB.jar"),
		filepath.Join(hostRoot, "system/framework/libA.jar"),
	}
	if len(files) != len(expectedFiles) {
		t.Errorf("expected %d files, got %d", len(expectedFiles), len(files))
	} else {
		for i, f := range files {
			if f != expectedFiles[i] {
				t.Errorf("expected file %d to be %q, got %q", i, expectedFiles[i], f)
			}
		}
	}

	// Test on host
	resHost, filesHost, err := EncodeClc(ctx, classpath, []string{"libB"}, true)
	if err != nil {
		t.Fatal(err)
	}

	expectedHost := fmt.Sprintf("PCL[/system/framework/foo.jar:/system/framework/bar.jar]{PCL[%s]{PCL[%s]}}",
		filepath.Join(hostRoot, "system/framework/libB.jar"),
		filepath.Join(hostRoot, "system/framework/libA.jar"),
	)
	if resHost != expectedHost {
		t.Errorf("expected %q, got %q", expectedHost, resHost)
	}

	if len(filesHost) != len(expectedFiles) {
		t.Errorf("expected %d files on host, got %d", len(expectedFiles), len(filesHost))
	} else {
		for i, f := range filesHost {
			if f != expectedFiles[i] {
				t.Errorf("expected file %d on host to be %q, got %q", i, expectedFiles[i], f)
			}
		}
	}
}

func TestEncodeSharedLibraries_MissingLib(t *testing.T) {
	ctx := &Context{
		SharedLibraries: map[string]*SharedLibrary{},
	}

	_, _, err := EncodeSharedLibraries(ctx, []string{"missingLib"}, false)
	if err == nil {
		t.Errorf("expected error for missing library")
	}
}

func TestEncodeSharedLibraries_PullFailure(t *testing.T) {
	hostRoot := t.TempDir()
	ctx := &Context{
		SharedLibraries: map[string]*SharedLibrary{
			"libA": {
				Name: "libA",
				Path: DevicePath("/system/framework/libA.jar"),
				Deps: []string{},
			},
		},
		Fs: &mockFsForProps{
			hostRoot: hostRoot,
			files:    map[string]string{}, // Empty, so pulling libA will fail
		},
	}

	_, _, err := EncodeSharedLibraries(ctx, []string{"libA"}, false)
	if err == nil {
		t.Errorf("expected error due to pull failure")
	}
}

func TestEncodeClc_WithMissingDependencyFails(t *testing.T) {
	hostRoot := t.TempDir()
	ctx := &Context{
		SharedLibraries: map[string]*SharedLibrary{
			"libA": {
				Name: "libA",
				Path: DevicePath("/system/framework/libA.jar"),
				Deps: []string{"libB"},
			},
		},
		Fs: &mockFsForProps{
			hostRoot: hostRoot,
			files: map[string]string{
				"/system/framework/libA.jar": "mock jar A content",
			},
		},
	}

	classpath := []DevicePath{DevicePath("/system/framework/foo.jar")}

	_, _, err := EncodeClc(ctx, classpath, []string{"libA"}, false)
	if err == nil {
		t.Fatal("expected error for missing dependency, got nil")
	}
	if !strings.Contains(err.Error(), `shared library "libB" not found in context`) {
		t.Errorf("expected error about missing library libB, got: %v", err)
	}
}
