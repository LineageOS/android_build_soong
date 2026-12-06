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

package soong_api

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"android/soong/aconfig/codegen"
	"android/soong/android"
	"android/soong/apex"
	"android/soong/cc"
	"android/soong/etc"
	"android/soong/java"
	"android/soong/kernel"
	"android/soong/rust"
)

func TestSoongApiModuleRecordDirectSourcesAndModuleDepsSerialization(t *testing.T) {
	tests := []struct {
		name               string
		record             SoongApiModuleRecord
		expectedSrcFiles   string // substring to check in serialized output for src_files
		expectedModuleDeps string // substring to check in serialized output for src_module_deps
		mustOmitSrcFiles   bool   // if true, "src_files" must not be present in JSON
		mustOmitModuleDeps bool   // if true, "src_module_deps" must not be present in JSON
	}{
		{
			name: "empty_fields_omitted",
			record: SoongApiModuleRecord{
				Name: "my-lib",
				Type: "java_library",
			},
			mustOmitSrcFiles:   true,
			mustOmitModuleDeps: true,
		},
		{
			name: "nil_fields_omitted",
			record: SoongApiModuleRecord{
				Name:          "my-lib",
				Type:          "java_library",
				SrcFiles:      nil,
				SrcModuleDeps: nil,
			},
			mustOmitSrcFiles:   true,
			mustOmitModuleDeps: true,
		},
		{
			name: "with_populated_fields_serialized",
			record: SoongApiModuleRecord{
				Name:          "my-lib",
				Type:          "java_library",
				SrcFiles:      []string{"src/a.java", "src/b.java"},
				SrcModuleDeps: []string{"my-filegroup", "my-genrule"},
			},
			expectedSrcFiles:   `"src_files":["src/a.java","src/b.java"]`,
			expectedModuleDeps: `"src_module_deps":["my-filegroup","my-genrule"]`,
			mustOmitSrcFiles:   false,
			mustOmitModuleDeps: false,
		},
		{
			name: "python_module_with_populated_fields_serialized",
			record: SoongApiModuleRecord{
				Name:          "my_py_lib",
				Type:          "python_library",
				SrcFiles:      []string{"a/b/c.py", "a/b/d.py"},
				SrcModuleDeps: []string{"py_filegroup", "py_genrule"},
			},
			expectedSrcFiles:   `"src_files":["a/b/c.py","a/b/d.py"]`,
			expectedModuleDeps: `"src_module_deps":["py_filegroup","py_genrule"]`,
			mustOmitSrcFiles:   false,
			mustOmitModuleDeps: false,
		},
		{
			name: "cc_module_with_populated_fields_serialized",
			record: SoongApiModuleRecord{
				Name:          "libc",
				Type:          "cc_library",
				SrcFiles:      []string{"bionic/libc/a.cpp", "bionic/libc/b.cpp"},
				SrcModuleDeps: []string{"libc_sources", "libc_genrule"},
			},
			expectedSrcFiles:   `"src_files":["bionic/libc/a.cpp","bionic/libc/b.cpp"]`,
			expectedModuleDeps: `"src_module_deps":["libc_sources","libc_genrule"]`,
			mustOmitSrcFiles:   false,
			mustOmitModuleDeps: false,
		},
		{
			name: "prebuilt_firmware_module_with_populated_fields_serialized",
			record: SoongApiModuleRecord{
				Name:          "edgetpu-rio.fw",
				Type:          "prebuilt_firmware",
				SrcModuleDeps: []string{"edgetpu_firmware_rio_src"},
			},
			expectedModuleDeps: `"src_module_deps":["edgetpu_firmware_rio_src"]`,
			mustOmitSrcFiles:   true,
			mustOmitModuleDeps: false,
		},
		{
			name: "filegroup_module_with_populated_fields_serialized",
			record: SoongApiModuleRecord{
				Name:     "my-filegroup",
				Type:     "filegroup",
				SrcFiles: []string{"src/Bar.java", "src/Baz.java"},
			},
			expectedSrcFiles:   `"src_files":["src/Bar.java","src/Baz.java"]`,
			mustOmitSrcFiles:   false,
			mustOmitModuleDeps: true,
		},
		{
			name: "genrule_module_with_populated_fields_serialized",
			record: SoongApiModuleRecord{
				Name:     "my-genrule",
				Type:     "genrule",
				SrcFiles: []string{"src/Input.java"},
			},
			expectedSrcFiles:   `"src_files":["src/Input.java"]`,
			mustOmitSrcFiles:   false,
			mustOmitModuleDeps: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(tc.record)
			if err != nil {
				t.Fatalf("failed to marshal record: %v", err)
			}

			jsonStr := string(data)

			if tc.mustOmitSrcFiles {
				if strings.Contains(jsonStr, "src_files") {
					t.Errorf("expected 'src_files' to be omitted, but got: %s", jsonStr)
				}
			} else {
				if !strings.Contains(jsonStr, tc.expectedSrcFiles) {
					t.Errorf("expected JSON to contain %q, but got: %s", tc.expectedSrcFiles, jsonStr)
				}
			}

			if tc.mustOmitModuleDeps {
				if strings.Contains(jsonStr, "src_module_deps") {
					t.Errorf("expected 'src_module_deps' to be omitted, but got: %s", jsonStr)
				}
			} else {
				if !strings.Contains(jsonStr, tc.expectedModuleDeps) {
					t.Errorf("expected JSON to contain %q, but got: %s", tc.expectedModuleDeps, jsonStr)
				}
			}

			// Test deserialization round-trip if any of them are populated
			if !tc.mustOmitSrcFiles || !tc.mustOmitModuleDeps {
				var decoded SoongApiModuleRecord
				if err := json.Unmarshal(data, &decoded); err != nil {
					t.Fatalf("failed to unmarshal record: %v", err)
				}

				if !reflect.DeepEqual(tc.record.SrcFiles, decoded.SrcFiles) {
					t.Errorf("SrcFiles round-trip failed: expected %v, got %v", tc.record.SrcFiles, decoded.SrcFiles)
				}
				if !reflect.DeepEqual(tc.record.SrcModuleDeps, decoded.SrcModuleDeps) {
					t.Errorf("SrcModuleDeps round-trip failed: expected %v, got %v", tc.record.SrcModuleDeps, decoded.SrcModuleDeps)
				}
			}
		})
	}
}

func TestSoongApiPhysicalFqnDependencyResolution(t *testing.T) {
	// 1. Verify physicalFQN helper logic directly
	t.Run("physicalFQN helper", func(t *testing.T) {
		if got := physicalFQN("foo/bar", "baz"); got != "foo/bar:baz" {
			t.Errorf("expected foo/bar:baz, got %q", got)
		}
		if got := physicalFQN("", "baz"); got != "baz" {
			t.Errorf("expected baz, got %q", got)
		}
		if got := physicalFQN(".", "baz"); got != "baz" {
			t.Errorf("expected baz, got %q", got)
		}
	})

	// 2. Functional test verifying Java/CC/Rust dependencies resolve to physical FQNs
	t.Run("dependency FQN resolution", func(t *testing.T) {
		t.Cleanup(func() {
			testCollectedRecords = nil
		})

		_ = android.GroupFixturePreparers(
			android.PrepareForTestWithArchMutator,
			cc.PrepareForTestWithCcDefaultModules,
			java.PrepareForTestWithJavaDefaultModules,
			android.FixtureRegisterWithContext(func(ctx android.RegistrationContext) {
				ctx.RegisterParallelSingletonType("soong_api_db", soongApiSingletonFactory)
			}),
			android.FixtureMergeMockFs(android.MockFS{
				"foo/bar/Android.bp": []byte(`
					java_library {
						name: "my_java_dep",
						srcs: ["a.java"],
					}
					cc_library {
						name: "my_cc_dep",
						srcs: ["a.cc"],
					}
					filegroup {
						name: "my_filegroup_dep",
						srcs: ["a.cc"],
					}
				`),
				"foo/bar/a.java": nil,
				"foo/bar/a.cc":   nil,
			}),
			android.FixtureModifyConfig(func(config android.Config) {
				config.TestProductVariables.DeviceProduct = nil
			}),
		).RunTestWithBp(t, `
			java_library {
				name: "my_java_lib",
				srcs: ["b.java"],
				static_libs: ["my_java_dep"],
			}

			cc_library {
				name: "my_cc_lib",
				srcs: ["b.cc", ":my_filegroup_dep"],
				static_libs: ["my_cc_dep"],
			}
		`)

		// Find my_java_lib and my_cc_lib in testCollectedRecords
		var javaLib, ccLib *SoongApiModuleRecord
		for i := range testCollectedRecords {
			if testCollectedRecords[i].Name == "my_java_lib" {
				javaLib = &testCollectedRecords[i]
			}
			if testCollectedRecords[i].Name == "my_cc_lib" {
				ccLib = &testCollectedRecords[i]
			}
		}

		if javaLib == nil {
			t.Fatalf("failed to find my_java_lib in collected records")
		}
		if ccLib == nil {
			t.Fatalf("failed to find my_cc_lib in collected records")
		}

		// Verify my_java_lib dependencies use Physical FQNs
		expectedJavaStaticLibs := []string{"foo/bar:my_java_dep"}
		if !reflect.DeepEqual(expectedJavaStaticLibs, javaLib.StaticLibs) {
			t.Errorf("java_library: expected static libs %v, got %v", expectedJavaStaticLibs, javaLib.StaticLibs)
		}

		// Verify my_cc_lib dependencies use Physical FQNs
		if !android.InList("foo/bar:my_cc_dep", ccLib.StaticLibs) {
			t.Errorf("cc_library: expected static libs to contain 'foo/bar:my_cc_dep', got %v", ccLib.StaticLibs)
		}

		// Verify my_cc_lib source module dependencies (filegroup) use Physical FQNs
		if !android.InList("foo/bar:my_filegroup_dep", ccLib.SrcModuleDeps) {
			t.Errorf("cc_library: expected source deps to contain 'foo/bar:my_filegroup_dep', got %v", ccLib.SrcModuleDeps)
		}
	})
}

func TestSoongApiModuleRecordOverrideFieldsSerialization(t *testing.T) {
	tests := []struct {
		name                    string
		record                  SoongApiModuleRecord
		expectedOverridesModule string // substring to check in serialized output for overrides_module
		expectedOverriddenBy    string // substring to check in serialized output for overridden_by
		mustOmitOverridesModule bool   // if true, "overrides_module" must not be present in JSON
		mustOmitOverriddenBy    bool   // if true, "overridden_by" must not be present in JSON
	}{
		{
			name: "empty_fields_omitted",
			record: SoongApiModuleRecord{
				Name: "my-lib",
				Type: "java_library",
			},
			mustOmitOverridesModule: true,
			mustOmitOverriddenBy:    true,
		},
		{
			name: "with_populated_fields_serialized",
			record: SoongApiModuleRecord{
				Name:            "BrowserGoogle",
				Type:            "override_android_app",
				OverridesModule: "Browser2",
			},
			expectedOverridesModule: `"overrides_module":"Browser2"`,
			mustOmitOverridesModule: false,
			mustOmitOverriddenBy:    true,
		},
		{
			name: "with_overridden_by_populated_fields_serialized",
			record: SoongApiModuleRecord{
				Name:         "Browser2",
				Type:         "android_app",
				OverriddenBy: "BrowserGoogle",
			},
			expectedOverriddenBy:    `"overridden_by":"BrowserGoogle"`,
			mustOmitOverridesModule: true,
			mustOmitOverriddenBy:    false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(tc.record)
			if err != nil {
				t.Fatalf("failed to marshal record: %v", err)
			}

			jsonStr := string(data)

			if tc.mustOmitOverridesModule {
				if strings.Contains(jsonStr, "overrides_module") {
					t.Errorf("expected 'overrides_module' to be omitted, but got: %s", jsonStr)
				}
			} else {
				if !strings.Contains(jsonStr, tc.expectedOverridesModule) {
					t.Errorf("expected JSON to contain %q, but got: %s", tc.expectedOverridesModule, jsonStr)
				}
			}

			if tc.mustOmitOverriddenBy {
				if strings.Contains(jsonStr, "overridden_by") {
					t.Errorf("expected 'overridden_by' to be omitted, but got: %s", jsonStr)
				}
			} else {
				if !strings.Contains(jsonStr, tc.expectedOverriddenBy) {
					t.Errorf("expected JSON to contain %q, but got: %s", tc.expectedOverriddenBy, jsonStr)
				}
			}

			// Test deserialization round-trip
			var decoded SoongApiModuleRecord
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("failed to unmarshal record: %v", err)
			}

			if tc.record.OverridesModule != decoded.OverridesModule {
				t.Errorf("OverridesModule round-trip failed: expected %q, got %q", tc.record.OverridesModule, decoded.OverridesModule)
			}
			if tc.record.OverriddenBy != decoded.OverriddenBy {
				t.Errorf("OverriddenBy round-trip failed: expected %q, got %q", tc.record.OverriddenBy, decoded.OverriddenBy)
			}
		})
	}
}

type mockPrebuiltModuleProperties struct {
	Srcs []string `android:"path"`
}

type mockPrebuiltModule struct {
	android.ModuleBase
	properties mockPrebuiltModuleProperties
}

func (m *mockPrebuiltModule) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	android.SetProvider(ctx, android.PrebuiltSourceInfoProvider, android.PrebuiltSourceInfo{
		Srcs: android.PathsForModuleSrc(ctx, m.properties.Srcs),
	})
}

func mockPrebuiltModuleFactory() android.Module {
	m := &mockPrebuiltModule{}
	m.AddProperties(&m.properties)
	android.InitAndroidModule(m)
	return m
}

func TestSoongApiPrebuiltMetadataCollection(t *testing.T) {
	result := android.GroupFixturePreparers(
		android.PrepareForTestWithArchMutator,
		android.PrepareForTestWithPrebuilts,
		etc.PrepareForTestWithPrebuiltEtc,
		apex.PrepareForTestWithApexBuildComponents,
		kernel.PrepareForTestWithPrebuiltKernelModules,
		java.PrepareForTestWithJavaDefaultModules,
		cc.PrepareForTestWithCcDefaultModules,
		rust.PrepareForTestWithRustDefaultModules,
		android.FixtureRegisterWithContext(func(ctx android.RegistrationContext) {
			ctx.RegisterModuleType("rust_prebuilt_proc_macro", rust.PrebuiltProcMacroFactory)
		}),
		android.FixtureMergeMockFs(android.MockFS{
			"foo.conf":     nil,
			"my_apex.apex": nil,
			"module.ko":    nil,
			"tool.sh":      nil,
			"a.jar":        nil,
			"b.jar":        nil,
			"aary.aar":     nil,
			"a.apk":        nil,
			"a.srcjar":     nil,
			"libfoo.so":    nil,
			"my_bin":       nil,
			"libfoo.rlib":  nil,
		}),
	).RunTestWithBp(t, `
		prebuilt_etc {
			name: "foo.conf",
			src: "foo.conf",
		}
		prebuilt_apex {
			name: "my_apex",
			src: "my_apex.apex",
		}
		prebuilt_kernel_modules {
			name: "my_kernel_modules",
			srcs: ["module.ko"],
		}
		prebuilt_build_tool {
			name: "my_build_tool",
			src: "tool.sh",
		}
		prebuilt_build_tool {
			name: "kernel_modules_builder",
			src: "tool.sh",
		}
		prebuilt_build_tool {
			name: "merge_zips",
			src: "tool.sh",
		}
		prebuilt_build_tool {
			name: "depmod",
			src: "tool.sh",
		}
		java_import {
			name: "my_java_import",
			jars: ["a.jar", "b.jar"],
		}
		android_library_import {
			name: "my_aar_import",
			aars: ["aary.aar"],
			sdk_version: "current",
		}
		android_app_import {
			name: "my_app_import",
			apk: "a.apk",
			presigned: true,
		}
		prebuilt_stubs_sources {
			name: "my_stubs_sources",
			srcs: ["a.srcjar"],
		}
		cc_prebuilt_library_shared {
			name: "libfoo",
			srcs: ["libfoo.so"],
		}
		cc_prebuilt_binary {
			name: "my_bin",
			srcs: ["my_bin"],
		}
		rust_prebuilt_library {
			name: "libfoo_rust",
			srcs: ["libfoo.rlib"],
			crate_name: "foo_rust",
		}
		rust_prebuilt_proc_macro {
			name: "libfoo_macro",
			srcs: ["libfoo.so"],
			crate_name: "foo_macro",
		}
	`)

	// 1. Verify prebuilt_etc
	etcMod := result.ModuleForTests(t, "foo.conf", "android_arm64_armv8-a").Module()
	etcInfo, ok := android.OtherModuleProvider(result.TestContext, etcMod, android.PrebuiltSourceInfoProvider)
	if !ok {
		t.Errorf("expected PrebuiltSourceInfoProvider to be set on foo.conf")
	} else {
		expected := []string{"foo.conf"}
		var actual []string
		for _, path := range etcInfo.Srcs {
			actual = append(actual, path.String())
		}
		if !reflect.DeepEqual(expected, actual) {
			t.Errorf("etc: expected srcs %v, got %v", expected, actual)
		}
	}

	// 2. Verify prebuilt_apex
	apexMod := result.ModuleForTests(t, "my_apex", "android_common_prebuilt_my_apex").Module()
	apexInfo, ok := android.OtherModuleProvider(result.TestContext, apexMod, android.PrebuiltSourceInfoProvider)
	if !ok {
		t.Errorf("expected PrebuiltSourceInfoProvider to be set on my_apex")
	} else {
		expected := []string{"my_apex.apex"}
		var actual []string
		for _, path := range apexInfo.Srcs {
			actual = append(actual, path.String())
		}
		if !reflect.DeepEqual(expected, actual) {
			t.Errorf("apex: expected srcs %v, got %v", expected, actual)
		}
	}

	// 3. Verify prebuilt_kernel_modules
	kernelMod := result.ModuleForTests(t, "my_kernel_modules", "android_arm64_armv8-a").Module()
	kernelInfo, ok := android.OtherModuleProvider(result.TestContext, kernelMod, android.PrebuiltSourceInfoProvider)
	if !ok {
		t.Errorf("expected PrebuiltSourceInfoProvider to be set on my_kernel_modules")
	} else {
		expected := []string{"module.ko"}
		var actual []string
		for _, path := range kernelInfo.Srcs {
			actual = append(actual, path.String())
		}
		if !reflect.DeepEqual(expected, actual) {
			t.Errorf("kernel: expected srcs %v, got %v", expected, actual)
		}
	}

	// 4. Verify prebuilt_build_tool
	toolMod := result.ModuleForTests(t, "my_build_tool", result.Config.BuildOSTarget.String()).Module()
	toolInfo, ok := android.OtherModuleProvider(result.TestContext, toolMod, android.PrebuiltSourceInfoProvider)
	if !ok {
		t.Errorf("expected PrebuiltSourceInfoProvider to be set on my_build_tool")
	} else {
		expected := []string{"tool.sh"}
		var actual []string
		for _, path := range toolInfo.Srcs {
			actual = append(actual, path.String())
		}
		if !reflect.DeepEqual(expected, actual) {
			t.Errorf("tool: expected srcs %v, got %v", expected, actual)
		}
	}

	// 5. Verify java_import
	javaImportMod := result.ModuleForTests(t, "my_java_import", "android_common").Module()
	javaImportInfo, ok := android.OtherModuleProvider(result.TestContext, javaImportMod, android.PrebuiltSourceInfoProvider)
	if !ok {
		t.Errorf("expected PrebuiltSourceInfoProvider to be set on my_java_import")
	} else {
		expected := []string{"a.jar", "b.jar"}
		var actual []string
		for _, path := range javaImportInfo.Srcs {
			actual = append(actual, path.String())
		}
		if !reflect.DeepEqual(expected, actual) {
			t.Errorf("java_import: expected srcs %v, got %v", expected, actual)
		}
	}

	// 6. Verify android_library_import
	aarImportMod := result.ModuleForTests(t, "my_aar_import", "android_common").Module()
	aarImportInfo, ok := android.OtherModuleProvider(result.TestContext, aarImportMod, android.PrebuiltSourceInfoProvider)
	if !ok {
		t.Errorf("expected PrebuiltSourceInfoProvider to be set on my_aar_import")
	} else {
		expected := []string{"aary.aar"}
		var actual []string
		for _, path := range aarImportInfo.Srcs {
			actual = append(actual, path.String())
		}
		if !reflect.DeepEqual(expected, actual) {
			t.Errorf("android_library_import: expected srcs %v, got %v", expected, actual)
		}
	}

	// 7. Verify android_app_import
	appImportMod := result.ModuleForTests(t, "my_app_import", "android_common").Module()
	appImportInfo, ok := android.OtherModuleProvider(result.TestContext, appImportMod, android.PrebuiltSourceInfoProvider)
	if !ok {
		t.Errorf("expected PrebuiltSourceInfoProvider to be set on my_app_import")
	} else {
		expected := []string{"a.apk"}
		var actual []string
		for _, path := range appImportInfo.Srcs {
			actual = append(actual, path.String())
		}
		if !reflect.DeepEqual(expected, actual) {
			t.Errorf("android_app_import: expected srcs %v, got %v", expected, actual)
		}
	}

	// 8. Verify prebuilt_stubs_sources
	stubsMod := result.ModuleForTests(t, "my_stubs_sources", "android_common").Module()
	stubsInfo, ok := android.OtherModuleProvider(result.TestContext, stubsMod, android.PrebuiltSourceInfoProvider)
	if !ok {
		t.Errorf("expected PrebuiltSourceInfoProvider to be set on my_stubs_sources")
	} else {
		expected := []string{"a.srcjar"}
		var actual []string
		for _, path := range stubsInfo.Srcs {
			actual = append(actual, path.String())
		}
		if !reflect.DeepEqual(expected, actual) {
			t.Errorf("prebuilt_stubs_sources: expected srcs %v, got %v", expected, actual)
		}
	}

	// 9. Verify cc_prebuilt_library_shared
	ccLibMod := result.ModuleForTests(t, "libfoo", "android_arm64_armv8-a_shared").Module()
	ccLibInfo, ok := android.OtherModuleProvider(result.TestContext, ccLibMod, android.PrebuiltSourceInfoProvider)
	if !ok {
		t.Errorf("expected PrebuiltSourceInfoProvider to be set on libfoo")
	} else {
		expected := []string{"libfoo.so"}
		var actual []string
		for _, path := range ccLibInfo.Srcs {
			actual = append(actual, path.String())
		}
		if !reflect.DeepEqual(expected, actual) {
			t.Errorf("cc_prebuilt_library_shared: expected srcs %v, got %v", expected, actual)
		}
	}

	// 10. Verify cc_prebuilt_binary
	ccBinMod := result.ModuleForTests(t, "my_bin", "android_arm64_armv8-a").Module()
	ccBinInfo, ok := android.OtherModuleProvider(result.TestContext, ccBinMod, android.PrebuiltSourceInfoProvider)
	if !ok {
		t.Errorf("expected PrebuiltSourceInfoProvider to be set on my_bin")
	} else {
		expected := []string{"my_bin"}
		var actual []string
		for _, path := range ccBinInfo.Srcs {
			actual = append(actual, path.String())
		}
		if !reflect.DeepEqual(expected, actual) {
			t.Errorf("cc_prebuilt_binary: expected srcs %v, got %v", expected, actual)
		}
	}

	// 11. Verify rust_prebuilt_library
	rustLibMod := result.ModuleForTests(t, "libfoo_rust", "android_arm64_armv8-a_rlib").Module()
	rustLibInfo, ok := android.OtherModuleProvider(result.TestContext, rustLibMod, android.PrebuiltSourceInfoProvider)
	if !ok {
		t.Errorf("expected PrebuiltSourceInfoProvider to be set on libfoo_rust")
	} else {
		expected := []string{"libfoo.rlib"}
		var actual []string
		for _, path := range rustLibInfo.Srcs {
			actual = append(actual, path.String())
		}
		if !reflect.DeepEqual(expected, actual) {
			t.Errorf("rust_prebuilt_library: expected srcs %v, got %v", expected, actual)
		}
	}

	// 12. Verify rust_prebuilt_proc_macro
	rustMacroMod := result.ModuleForTests(t, "libfoo_macro", result.Config.BuildOSTarget.String()).Module()
	rustMacroInfo, ok := android.OtherModuleProvider(result.TestContext, rustMacroMod, android.PrebuiltSourceInfoProvider)
	if !ok {
		t.Errorf("expected PrebuiltSourceInfoProvider to be set on libfoo_macro")
	} else {
		expected := []string{"libfoo.so"}
		var actual []string
		for _, path := range rustMacroInfo.Srcs {
			actual = append(actual, path.String())
		}
		if !reflect.DeepEqual(expected, actual) {
			t.Errorf("rust_prebuilt_proc_macro: expected srcs %v, got %v", expected, actual)
		}
	}
}

func TestSoongApiTestOwnershipMetadataCollection(t *testing.T) {
	result := android.GroupFixturePreparers(
		android.PrepareForTestWithArchMutator,
		android.PrepareForTestWithTeamBuildComponents,
		android.FixtureRegisterWithContext(func(ctx android.RegistrationContext) {
			android.RegisterTestOwnershipBuildComponents(ctx)
		}),
	).RunTestWithBp(t, `
		team {
			name: "my_trendy_team",
			trendy_team_id: "987654",
		}

		test_ownership {
			name: "my_test_ownership",
			test_module: "MyTestModule",
			component_id: 12345,
			class_owners: [
				{
					class_pattern: "com.example.TestClass",
					team: "my_trendy_team",
					component_id: 67890,
				}
			]
		}
	`)

	mod := result.ModuleForTests(t, "my_test_ownership", "").Module()
	info, ok := android.OtherModuleProvider(result.TestContext, mod, android.TestOwnershipInfoProvider)
	if !ok {
		t.Fatalf("expected TestOwnershipInfoProvider to be set on my_test_ownership")
	}

	// Verify the provider's properties directly
	if info.Properties.Test_module == nil || *info.Properties.Test_module != "MyTestModule" {
		t.Errorf("expected test_module 'MyTestModule', got %v", info.Properties.Test_module)
	}
	if info.Properties.Component_id == nil || *info.Properties.Component_id != 12345 {
		t.Errorf("expected component_id 12345, got %v", info.Properties.Component_id)
	}
	if len(info.Properties.Class_owners) != 1 {
		t.Fatalf("expected 1 class owner, got %d", len(info.Properties.Class_owners))
	}
	co := info.Properties.Class_owners[0]
	if co.Class_pattern == nil || *co.Class_pattern != "com.example.TestClass" {
		t.Errorf("expected class_pattern 'com.example.TestClass', got %v", co.Class_pattern)
	}
	if co.Team == nil || *co.Team != "my_trendy_team" {
		t.Errorf("expected team 'my_trendy_team', got %v", co.Team)
	}
	if co.Component_id == nil || *co.Component_id != 67890 {
		t.Errorf("expected component_id 67890, got %v", co.Component_id)
	}
}

func TestSoongApiModuleRecordTestOwnershipSerialization(t *testing.T) {
	record := SoongApiModuleRecord{
		Name: "my_test_ownership",
		Type: "test_ownership",
		TestOwnership: &TestOwnershipInfoRecord{
			TestModule:  "MyTestModule",
			ComponentId: 12345,
			Team:        "my_team",
			ClassOwners: []ClassOwnerRecord{
				{
					ClassPattern: "com.example.TestClass",
					Team:         "class_team",
					ComponentId:  67890,
				},
			},
		},
	}

	data, err := json.Marshal(record)
	if err != nil {
		t.Fatalf("failed to marshal record: %v", err)
	}

	jsonStr := string(data)
	expectedSubstrings := []string{
		`"test_ownership"`,
		`"test_module":"MyTestModule"`,
		`"component_id":12345`,
		`"team":"my_team"`,
		`"class_pattern":"com.example.TestClass"`,
		`"team":"class_team"`,
		`"component_id":67890`,
	}

	for _, expected := range expectedSubstrings {
		if !strings.Contains(jsonStr, expected) {
			t.Errorf("expected JSON to contain %q, but got: %s", expected, jsonStr)
		}
	}

	// Test deserialization round-trip
	var decoded SoongApiModuleRecord
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("failed to unmarshal record: %v", err)
	}

	if !reflect.DeepEqual(record.TestOwnership, decoded.TestOwnership) {
		t.Errorf("TestOwnership round-trip failed: expected %+v, got %+v", record.TestOwnership, decoded.TestOwnership)
	}
}

func TestSoongApiAconfigMetadataCollection(t *testing.T) {
	result := android.GroupFixturePreparers(
		android.PrepareForTestWithArchMutator,
		java.PrepareForTestWithJavaDefaultModules,
		cc.PrepareForTestWithCcDefaultModules,
		rust.PrepareForIntegrationTestWithRust,
		codegen.PrepareForTestWithAconfigBuildComponents,
		android.FixtureMergeMockFs(android.MockFS{
			"foo.aconfig":                       nil,
			"libaconfig_storage_read_api_cc.cc": nil,
			"libbase.cc":                        nil,
			"liblog.cc":                         nil,
			"lib.rs":                            nil,
		}),
	).RunTestWithBp(t, `
		aconfig_declarations {
			name: "my_aconfig_declarations",
			package: "com.example.package",
			container: "system",
			srcs: ["foo.aconfig"],
		}

		java_aconfig_library {
			name: "my_java_aconfig_library",
			aconfig_declarations: "my_aconfig_declarations",
		}

		cc_aconfig_library {
			name: "my_cc_aconfig_library",
			aconfig_declarations: "my_aconfig_declarations",
		}

		cc_library {
			name: "libaconfig_storage_read_api_cc",
			srcs: ["libaconfig_storage_read_api_cc.cc"],
		}

		cc_library {
			name: "libbase",
			srcs: ["libbase.cc"],
		}

		rust_aconfig_library {
			name: "libmy_rust_aconfig_library",
			crate_name: "my_rust_aconfig_library",
			aconfig_declarations: "my_aconfig_declarations",
		}

		rust_library {
			name: "libaconfig_storage_read_api",
			crate_name: "aconfig_storage_read_api",
			srcs: ["lib.rs"],
		}
		rust_library {
			name: "liblazy_static",
			crate_name: "lazy_static",
			srcs: ["lib.rs"],
		}
		rust_library {
			name: "liblogger",
			crate_name: "logger",
			srcs: ["lib.rs"],
		}
		rust_library {
			name: "liblog_rust",
			crate_name: "log_rust",
			srcs: ["lib.rs"],
		}
	`)

	// 1. Verify aconfig_declarations provider
	declMod := result.ModuleForTests(t, "my_aconfig_declarations", "").Module()
	declInfo, ok := android.OtherModuleProvider(result.TestContext, declMod, android.AconfigDeclarationsProviderKey)
	if !ok {
		t.Errorf("expected AconfigDeclarationsProviderKey to be set on my_aconfig_declarations")
	} else {
		if declInfo.Package != "com.example.package" {
			t.Errorf("expected package 'com.example.package', got %q", declInfo.Package)
		}
		if declInfo.Container != "system" {
			t.Errorf("expected container 'system', got %q", declInfo.Container)
		}
		expectedSrcs := []string{"foo.aconfig"}
		var actualSrcs []string
		for _, path := range declInfo.Srcs {
			actualSrcs = append(actualSrcs, path.String())
		}
		if !reflect.DeepEqual(expectedSrcs, actualSrcs) {
			t.Errorf("expected srcs %v, got %v", expectedSrcs, actualSrcs)
		}
	}

	// 2. Verify java_aconfig_library codegen info provider
	javaLibMod := result.ModuleForTests(t, "my_java_aconfig_library", "android_common").Module()
	javaLibInfo, ok := android.OtherModuleProvider(result.TestContext, javaLibMod, android.CodegenInfoProvider)
	if !ok {
		t.Errorf("expected CodegenInfoProvider to be set on my_java_aconfig_library")
	} else {
		expected := []string{"my_aconfig_declarations"}
		if !reflect.DeepEqual(expected, javaLibInfo.AconfigDeclarations) {
			t.Errorf("java_library: expected declarations %v, got %v", expected, javaLibInfo.AconfigDeclarations)
		}
	}

	// 3. Verify cc_aconfig_library codegen info provider
	ccLibMod := result.ModuleForTests(t, "my_cc_aconfig_library", "android_arm64_armv8-a_static").Module()
	ccLibInfo, ok := android.OtherModuleProvider(result.TestContext, ccLibMod, android.CodegenInfoProvider)
	if !ok {
		t.Errorf("expected CodegenInfoProvider to be set on my_cc_aconfig_library")
	} else {
		expected := []string{"my_aconfig_declarations"}
		if !reflect.DeepEqual(expected, ccLibInfo.AconfigDeclarations) {
			t.Errorf("cc_library: expected declarations %v, got %v", expected, ccLibInfo.AconfigDeclarations)
		}
	}

	// 4. Verify rust_aconfig_library codegen info provider
	rustLibMod := result.ModuleForTests(t, "libmy_rust_aconfig_library", "android_arm64_armv8-a_source").Module()
	rustLibInfo, ok := android.OtherModuleProvider(result.TestContext, rustLibMod, android.CodegenInfoProvider)
	if !ok {
		t.Errorf("expected CodegenInfoProvider to be set on my_rust_aconfig_library")
	} else {
		expected := []string{"my_aconfig_declarations"}
		if !reflect.DeepEqual(expected, rustLibInfo.AconfigDeclarations) {
			t.Errorf("rust_library: expected declarations %v, got %v", expected, rustLibInfo.AconfigDeclarations)
		}
	}
}

func TestSoongApiModuleRecordAconfigFieldsSerialization(t *testing.T) {
	tests := []struct {
		name                                string
		record                              SoongApiModuleRecord
		expectedAconfigDeclarationPackage   string
		expectedAconfigDeclarationContainer string
		expectedDeclarations                string
		expectedSrcFiles                    string
		mustOmitFields                      bool
	}{
		{
			name: "empty_fields_omitted",
			record: SoongApiModuleRecord{
				Name: "my-lib",
				Type: "java_library",
			},
			mustOmitFields: true,
		},
		{
			name: "declarations_record_serialized",
			record: SoongApiModuleRecord{
				Name:                        "my_decl",
				Type:                        "aconfig_declarations",
				AconfigDeclarationPackage:   "com.example.package",
				AconfigDeclarationContainer: "system",
				SrcFiles:                    []string{"foo.aconfig"},
			},
			expectedAconfigDeclarationPackage:   `"aconfig_declaration_package":"com.example.package"`,
			expectedAconfigDeclarationContainer: `"aconfig_declaration_container":"system"`,
			expectedSrcFiles:                    `"src_files":["foo.aconfig"]`,
			mustOmitFields:                      false,
		},
		{
			name: "codegen_library_record_serialized",
			record: SoongApiModuleRecord{
				Name:                "my_codegen_lib",
				Type:                "java_aconfig_library",
				AconfigDeclarations: "my_decl",
			},
			expectedDeclarations: `"aconfig_declarations":"my_decl"`,
			mustOmitFields:       false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(tc.record)
			if err != nil {
				t.Fatalf("failed to marshal record: %v", err)
			}

			jsonStr := string(data)

			if tc.mustOmitFields {
				if strings.Contains(jsonStr, "aconfig_declaration_package") ||
					strings.Contains(jsonStr, "aconfig_declaration_container") ||
					strings.Contains(jsonStr, "aconfig_declarations") {
					t.Errorf("expected aconfig fields to be omitted, but got: %s", jsonStr)
				}
			} else {
				if tc.expectedAconfigDeclarationPackage != "" && !strings.Contains(jsonStr, tc.expectedAconfigDeclarationPackage) {
					t.Errorf("expected JSON to contain %q, but got: %s", tc.expectedAconfigDeclarationPackage, jsonStr)
				}
				if tc.expectedAconfigDeclarationContainer != "" && !strings.Contains(jsonStr, tc.expectedAconfigDeclarationContainer) {
					t.Errorf("expected JSON to contain %q, but got: %s", tc.expectedAconfigDeclarationContainer, jsonStr)
				}
				if tc.expectedDeclarations != "" && !strings.Contains(jsonStr, tc.expectedDeclarations) {
					t.Errorf("expected JSON to contain %q, but got: %s", tc.expectedDeclarations, jsonStr)
				}
				if tc.expectedSrcFiles != "" && !strings.Contains(jsonStr, tc.expectedSrcFiles) {
					t.Errorf("expected JSON to contain %q, but got: %s", tc.expectedSrcFiles, jsonStr)
				}
			}

			// Test deserialization round-trip
			var decoded SoongApiModuleRecord
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("failed to unmarshal record: %v", err)
			}

			if tc.record.AconfigDeclarationPackage != decoded.AconfigDeclarationPackage {
				t.Errorf("AconfigDeclarationPackage round-trip failed: expected %q, got %q", tc.record.AconfigDeclarationPackage, decoded.AconfigDeclarationPackage)
			}
			if tc.record.AconfigDeclarationContainer != decoded.AconfigDeclarationContainer {
				t.Errorf("AconfigDeclarationContainer round-trip failed: expected %q, got %q", tc.record.AconfigDeclarationContainer, decoded.AconfigDeclarationContainer)
			}
			if tc.record.AconfigDeclarations != decoded.AconfigDeclarations {
				t.Errorf("AconfigDeclarations round-trip failed: expected %q, got %q", tc.record.AconfigDeclarations, decoded.AconfigDeclarations)
			}
			if !reflect.DeepEqual(tc.record.SrcFiles, decoded.SrcFiles) {
				t.Errorf("SrcFiles round-trip failed: expected %v, got %v", tc.record.SrcFiles, decoded.SrcFiles)
			}
		})
	}
}
