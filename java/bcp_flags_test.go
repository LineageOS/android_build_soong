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

func TestBcpFlagsRepackaging(t *testing.T) {
	t.Parallel()

	prepareForBcpFlagsTest := android.GroupFixturePreparers(
		PrepareForTestWithJavaDefaultModules,
		android.FixtureModifyMockFS(func(fs android.MockFS) {
			bpPath := defaultJavaDir + "/Android.bp"
			bpContent := string(fs[bpPath])

			oldFramework := `name: "framework",`
			newFramework := `name: "framework",
			jarjar_prefix: "repackaged",
			jarjar_rename: ["com.example.Foo"],`

			if !strings.Contains(bpContent, oldFramework) {
				panic("framework module not found in default Android.bp")
			}
			bpContent = strings.Replace(bpContent, oldFramework, newFramework, 1)
			fs[bpPath] = []byte(bpContent)
		}),
	)

	result := android.GroupFixturePreparers(
		prepareForBcpFlagsTest,
	).RunTestWithBp(t, `
		java_library {
			name: "bar",
			srcs: ["b.java"],
			// No sdk_version set, so it defaults to private,
			// which should depend on "framework" via sdkLibTag.
		}
	`)

	// Let's verify "bar" first. It is NOT allowlisted, so it should use repackaged jar.
	bar := result.ModuleForTests(t, "bar", "android_common")
	javac := bar.Rule("javac")
	classpath := javac.Args["classpath"]

	// It should NOT contain the regular header jar of framework.
	if strings.Contains(classpath, "default/java/framework/android_common/turbine/framework.jar") {
		t.Errorf("classpath for bar contains regular jar: %s", classpath)
	}
}
