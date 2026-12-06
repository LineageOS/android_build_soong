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

package java

import (
	"strings"
	"testing"

	"android/soong/android"
)

// TestJavaStatsLogLibrary verifies that the java_stats_log_library module type
// correctly spawns its child genrule (to generate code) and java_library (to compile it)
// with the correct parameters, source outputs, and SDK versions.
func TestJavaStatsLogLibrary(t *testing.T) {
	t.Parallel()

	// Run standard Soong integration tests with a custom mock BP definition.
	ctx := android.GroupFixturePreparers(
		PrepareForIntegrationTestWithJava,
	).RunTestWithBp(t, `
		java_library {
			name: "androidx.annotation_annotation",
			sdk_version: "core_current",
		}

		java_library {
			name: "hide-annotation-lib",
			sdk_version: "core_current",
		}

		java_library {
			name: "framework-statsd.stubs.system",
			sdk_version: "core_current",
		}

		cc_binary_host {
			name: "stats-log-api-gen",
		}

		java_stats_log_library {
			name: "statslog-test",
			module_name: "test_module",
			package_name: "com.android.test",
			class_name: "TestStatsLog",
			min_sdk_version: "30",
			sdk_version: "system_current",
			apex_available: [
				"com.android.foo",
				"com.android.bar",
			],
		}
	`)

	// 1. Verify the genrule output and sbox command line wrapper.
	genrule := ctx.ModuleForTests(t, "statslog-test-java-gen", "")
	expectedOutput := "com/android/test/TestStatsLog.java"
	genOutput := genrule.Output(expectedOutput)
	cmd := genOutput.RuleParams.Command

	if cmd == "" || !strings.Contains(cmd, "genrule.sbox.textproto") {
		t.Errorf("expected command to run inside sbox with manifest, but got %q", cmd)
	}

	// 2. Verify that the dynamic java_library compiles the genrule output.
	javaLib := ctx.ModuleForTests(t, "statslog-test", "android_common")
	javac := javaLib.Rule("javac")
	foundSrc := false
	for _, input := range javac.Inputs {
		if strings.HasSuffix(input.String(), expectedOutput) {
			foundSrc = true
			break
		}
	}
	if !foundSrc {
		t.Errorf("expected javac inputs to contain generated source %q, but got %v", expectedOutput, javac.Inputs)
	}

	// 3. Verify apex_available propagation.
	apexModule := javaLib.Module().(android.ApexModule)
	apexAvailable := apexModule.ApexAvailableFor()
	if len(apexAvailable) != 2 || apexAvailable[0] != "com.android.foo" || apexAvailable[1] != "com.android.bar" {
		t.Errorf("expected apex_available to be [com.android.foo com.android.bar], but got %v", apexAvailable)
	}
}
