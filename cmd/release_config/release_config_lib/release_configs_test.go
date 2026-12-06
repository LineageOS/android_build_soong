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

package release_config_lib

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	rc_proto "android/soong/cmd/release_config/release_config_proto"
	"google.golang.org/protobuf/proto"
)

func TestConflictingAliases(t *testing.T) {
	tempDir := t.TempDir()

	// Create first release_config_map.textproto
	map1Path := filepath.Join(tempDir, "map1", "release_config_map.textproto")
	if err := os.MkdirAll(filepath.Dir(map1Path), 0755); err != nil {
		t.Fatal(err)
	}
	map1 := &rc_proto.ReleaseConfigMap{
		Aliases: []*rc_proto.ReleaseAlias{
			{
				Name:   proto.String("alias1"),
				Target: proto.String("target1"),
			},
		},
		DefaultContainers: []string{"system"},
	}
	if err := WriteMessage(map1Path, map1); err != nil {
		t.Fatal(err)
	}

	// Create second release_config_map.textproto with conflicting alias
	map2Path := filepath.Join(tempDir, "map2", "release_config_map.textproto")
	if err := os.MkdirAll(filepath.Dir(map2Path), 0755); err != nil {
		t.Fatal(err)
	}
	map2 := &rc_proto.ReleaseConfigMap{
		Aliases: []*rc_proto.ReleaseAlias{
			{
				Name:   proto.String("alias1"),
				Target: proto.String("target2"),
			},
		},
		DefaultContainers: []string{"system"},
	}
	if err := WriteMessage(map2Path, map2); err != nil {
		t.Fatal(err)
	}

	configs := ReleaseConfigsFactory(false, "variant")
	ctx := createLoadContext(configs, false)

	// Load the first map
	_, err := configs.LoadReleaseConfigMap(ctx, map1Path, 0, false)
	if err != nil {
		t.Fatal(err)
	}

	// Load the second map (should generate error in ctx.errorsChan)
	_, err = configs.LoadReleaseConfigMap(ctx, map2Path, 1, false)
	if err != nil {
		t.Fatal(err)
	}

	// Check for errors
	select {
	case err := <-ctx.errorsChan:
		expectedMsg := fmt.Sprintf("Conflicting alias declarations for alias1:\n  target1 (in %s)\n  target2 (in %s)", map1Path, map2Path)
		if !strings.Contains(err.Error(), "Conflicting alias declarations for alias1") {
			t.Errorf("error: got %v, want to contain %q", err, "Conflicting alias declarations for alias1")
		}
		if err.Error() != expectedMsg {
			t.Errorf("error message: got:\n%s\nwant:\n%s", err.Error(), expectedMsg)
		}
	default:
		t.Errorf("Expected an error for conflicting aliases, but none was found")
	}
}

func TestAliasMissingTarget(t *testing.T) {
	tempDir := t.TempDir()

	mapPath := filepath.Join(tempDir, "release_config_map.textproto")
	mapProto := &rc_proto.ReleaseConfigMap{
		Aliases: []*rc_proto.ReleaseAlias{
			{
				Name: proto.String("alias1"),
				// Target is missing
			},
		},
		DefaultContainers: []string{"system"},
	}
	if err := WriteMessage(mapPath, mapProto); err != nil {
		t.Fatal(err)
	}

	configs := ReleaseConfigsFactory(false, "variant")
	ctx := createLoadContext(configs, false)

	_, err := configs.LoadReleaseConfigMap(ctx, mapPath, 0, false)
	if err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-ctx.errorsChan:
		expectedMsg := fmt.Sprintf("Alias alias1 does not specify a target in %s", mapPath)
		if err.Error() != expectedMsg {
			t.Errorf("error message: got:\n%s\nwant:\n%s", err.Error(), expectedMsg)
		}
	default:
		t.Errorf("Expected an error for alias missing target, but none was found")
	}
}

func TestAconfigValueSetValidation(t *testing.T) {
	tempDir := t.TempDir()
	mapPath := filepath.Join(tempDir, "release_config_map.textproto")
	if err := os.MkdirAll(filepath.Dir(mapPath), 0755); err != nil {
		t.Fatal(err)
	}
	mapProto := &rc_proto.ReleaseConfigMap{
		DefaultContainers: []string{"system"},
	}
	if err := WriteMessage(mapPath, mapProto); err != nil {
		t.Fatal(err)
	}

	rcDir := filepath.Join(tempDir, "release_configs")
	if err := os.MkdirAll(rcDir, 0755); err != nil {
		t.Fatal(err)
	}
	myRelease := &rc_proto.ReleaseConfig{
		Name:             proto.String("my_release"),
		AconfigValueSets: []string{"my_value_set"},
	}
	if err := WriteMessage(filepath.Join(rcDir, "my_release.textproto"), myRelease); err != nil {
		t.Fatal(err)
	}

	// Case 1: Validation disabled, no Android.bp exists. Should not error.
	configs, err := ReadReleaseConfigMaps(StringList{mapPath}, "my_release", "variant", false, false, false, false)
	if err != nil {
		t.Errorf("got error %v, want no error when validation is disabled and Android.bp is missing", err)
	}

	// Case 2: Validation enabled, no Android.bp exists. Should error "missing".
	_, err = ReadReleaseConfigMaps(StringList{mapPath}, "my_release", "variant", false, false, false, true)
	expectedBpPath := filepath.Join(tempDir, "aconfig", "my_release", "Android.bp")
	expectedErrorMsg := fmt.Sprintf("is missing in %s", expectedBpPath)
	if err == nil {
		t.Errorf("got no error, want error when validation is enabled and Android.bp is missing")
	} else if !strings.Contains(err.Error(), expectedErrorMsg) {
		t.Errorf("error: got %v, want to contain %q", err, expectedErrorMsg)
	}

	// Create Android.bp with mismatched module name
	aconfigDir := filepath.Join(tempDir, "aconfig", "my_release")
	if err := os.MkdirAll(aconfigDir, 0755); err != nil {
		t.Fatal(err)
	}
	mismatchedBpContent := `
aconfig_value_set {
    name: "wrong_value_set",
}
`
	bpPath := filepath.Join(aconfigDir, "Android.bp")
	if err := os.WriteFile(bpPath, []byte(mismatchedBpContent), 0644); err != nil {
		t.Fatal(err)
	}

	// Case 3: Validation enabled, Android.bp exists but has mismatched name. Should error "mismatch".
	_, err = ReadReleaseConfigMaps(StringList{mapPath}, "my_release", "variant", false, false, false, true)
	if err == nil {
		t.Errorf("got no error, want error when validation is enabled and Android.bp has mismatched name")
	} else if !strings.Contains(err.Error(), "aconfig_value_set module name mismatch") {
		t.Errorf("error: got %v, want to contain %q", err, "aconfig_value_set module name mismatch")
	}

	// Update Android.bp to have matching name
	matchingBpContent := `
aconfig_value_set {
    name: "my_value_set",
}
`
	if err := os.WriteFile(bpPath, []byte(matchingBpContent), 0644); err != nil {
		t.Fatal(err)
	}

	// Case 4: Validation enabled, matching Android.bp. Should not error.
	configs, err = ReadReleaseConfigMaps(StringList{mapPath}, "my_release", "variant", false, false, false, true)
	if err != nil {
		t.Errorf("got error %v, want no error when validation is enabled and Android.bp matches", err)
	}

	// Verify it remembered the module name
	rcc := configs.ReleaseConfigMaps[0].ReleaseConfigContributions["my_release"]
	if rcc == nil {
		t.Fatal("Expected contribution 'my_release' to be found")
	}
	if rcc.AconfigValueSetName != "my_value_set" {
		t.Errorf("AconfigValueSetName: got %q, want %q", rcc.AconfigValueSetName, "my_value_set")
	}
}

func TestDepsFile(t *testing.T) {
	tempDir := t.TempDir()
	mapPath := filepath.Join(tempDir, "release_config_map.textproto")
	if err := os.MkdirAll(filepath.Dir(mapPath), 0755); err != nil {
		t.Fatal(err)
	}
	mapProto := &rc_proto.ReleaseConfigMap{
		DefaultContainers: []string{"system"},
	}
	if err := WriteMessage(mapPath, mapProto); err != nil {
		t.Fatal(err)
	}

	tempDir2 := t.TempDir()
	mapPath2 := filepath.Join(tempDir2, "release_config_map.textproto")
	if err := WriteMessage(mapPath2, mapProto); err != nil {
		t.Fatal(err)
	}

	rcDir := filepath.Join(tempDir, "release_configs")
	if err := os.MkdirAll(rcDir, 0755); err != nil {
		t.Fatal(err)
	}
	myRelease := &rc_proto.ReleaseConfig{
		Name: proto.String("my_release"),
	}
	rcPath := filepath.Join(rcDir, "my_release.textproto")
	if err := WriteMessage(rcPath, myRelease); err != nil {
		t.Fatal(err)
	}

	configs, err := ReadReleaseConfigMaps(StringList{mapPath, mapPath2}, "my_release", "variant", false, false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	config, err := configs.GetReleaseConfig("my_release")
	if err != nil {
		t.Fatal(err)
	}

	depsFile := filepath.Join(tempDir, "deps_file.mk")
	if err := config.WriteDepsFile(depsFile, configs); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(depsFile)
	if err != nil {
		t.Fatal(err)
	}

	expectedDeps := []string{
		fmt.Sprintf("$(wildcard %s)", filepath.Join(tempDir, "flag_declarations", "*.textproto")),
		fmt.Sprintf("$(wildcard %s)", filepath.Join(tempDir, "flag_values", "my_release", "*.textproto")),
		mapPath,
		rcPath,
		fmt.Sprintf("$(wildcard %s)", filepath.Join(tempDir2, "flag_declarations", "*.textproto")),
		fmt.Sprintf("$(wildcard %s)", filepath.Join(tempDir2, "flag_values", "my_release", "*.textproto")),
		mapPath2,
		fmt.Sprintf("$(wildcard %s)", filepath.Join(tempDir2, "release_configs", "my_release.textproto")),
	}
	slices.SortFunc(expectedDeps, func(a, b string) int {
		cleanA := strings.TrimSuffix(strings.TrimPrefix(a, "$(wildcard "), ")")
		cleanB := strings.TrimSuffix(strings.TrimPrefix(b, "$(wildcard "), ")")
		return strings.Compare(cleanA, cleanB)
	})
	expectedStr := fmt.Sprintf("$(KATI_extra_file_deps \\\n  %s \\\n)\n", strings.Join(expectedDeps, " \\\n  "))
	if string(data) != expectedStr {
		t.Errorf("WriteDepsFile output:\ngot:\n%s\nwant:\n%s", string(data), expectedStr)
	}
}

func TestAliasToAlias(t *testing.T) {
	tempDir := t.TempDir()

	mapPath := filepath.Join(tempDir, "release_config_map.textproto")
	mapProto := &rc_proto.ReleaseConfigMap{
		Aliases: []*rc_proto.ReleaseAlias{
			{
				Name:   proto.String("alias1"),
				Target: proto.String("alias2"),
			},
			{
				Name:   proto.String("alias2"),
				Target: proto.String("target1"),
			},
		},
		DefaultContainers: []string{"system"},
	}
	if err := WriteMessage(mapPath, mapProto); err != nil {
		t.Fatal(err)
	}

	rcDir := filepath.Join(tempDir, "release_configs")
	if err := os.MkdirAll(rcDir, 0755); err != nil {
		t.Fatal(err)
	}
	target1 := &rc_proto.ReleaseConfig{
		Name: proto.String("target1"),
	}
	if err := WriteMessage(filepath.Join(rcDir, "target1.textproto"), target1); err != nil {
		t.Fatal(err)
	}

	configs, err := ReadReleaseConfigMaps(StringList{mapPath}, "target1", "variant", false, false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	config, err := configs.GetReleaseConfig("target1")
	if err != nil {
		t.Fatal(err)
	}
	expectedOtherNames := []string{"alias1", "alias2"}
	if !slices.Equal(config.OtherNames, expectedOtherNames) {
		t.Errorf("OtherNames: got %v, want %v", config.OtherNames, expectedOtherNames)
	}
}
