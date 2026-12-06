// Copyright 2021 The Android Open Source Project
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
	"path/filepath"
	"runtime"
	"testing"

	"android/soong/android"
	"android/soong/cc"
)

var prepForJavaFuzzTest = android.GroupFixturePreparers(
	PrepareForTestWithJavaDefaultModules,
	cc.PrepareForTestWithCcDefaultModules,
	android.FixtureRegisterWithContext(RegisterJavaFuzzBuildComponents),
	android.PrepareForTestWithHostTools("soong_zip"),
)

func TestJavaFuzz(t *testing.T) {
	t.Parallel()
	result := prepForJavaFuzzTest.RunTestWithBp(t, `
		java_fuzz {
			name: "foo",
			srcs: ["a.java"],
			host_supported: true,
			device_supported: false,
			libs: ["bar"],
			static_libs: ["baz"],
            jni_libs: [
                "libjni",
            ],
		}

		java_library_host {
			name: "bar",
			srcs: ["b.java"],
		}

		java_library_host {
			name: "baz",
			srcs: ["c.java"],
		}

		cc_library_shared {
			name: "libjni",
			host_supported: true,
			device_supported: false,
			stl: "none",
		}
		`)

	osCommonTarget := result.Config.BuildOSCommonTarget.String()

	javac := result.ModuleForTests(t, "foo", osCommonTarget).Rule("javac")
	combineJar := result.ModuleForTests(t, "foo", osCommonTarget).Description("for javac")

	if len(javac.Inputs) != 1 || javac.Inputs[0].String() != "a.java" {
		t.Errorf(`foo inputs %v != ["a.java"]`, javac.Inputs)
	}

	baz := result.ModuleForTests(t, "baz", osCommonTarget).Rule("javac").Output.String()
	barOut := filepath.Join("out", "soong", ".intermediates", "bar", osCommonTarget, "local-javac-header", "bar.jar")
	bazOut := filepath.Join("out", "soong", ".intermediates", "baz", osCommonTarget, "local-javac-header", "baz.jar")

	android.AssertStringDoesContain(t, "foo classpath", javac.Args["classpath"], barOut)
	android.AssertStringDoesContain(t, "foo classpath", javac.Args["classpath"], bazOut)

	if len(combineJar.Inputs) != 2 || combineJar.Inputs[1].String() != baz {
		t.Errorf("foo combineJar inputs %v does not contain %q", combineJar.Inputs, baz)
	}

	ctx := result.TestContext
	foo := ctx.ModuleForTests(t, "foo", osCommonTarget).Module().(*JavaFuzzTest)

	expected := "lib64/libjni.so"
	if runtime.GOOS == "darwin" {
		expected = "lib64/libjni.dylib"
	}

	fooJniFilePaths := foo.jniFilePaths
	if len(fooJniFilePaths) != 1 || fooJniFilePaths[0].Rel() != expected {
		t.Errorf(`expected foo test data relative path [%q], got %q`,
			expected, fooJniFilePaths.Strings())
	}
}

func TestJavaFuzzWithCorpusZip(t *testing.T) {
	t.Parallel()
	result := prepForJavaFuzzTest.RunTestWithBp(t, `
		java_fuzz {
			name: "foo",
			srcs: ["a.java"],
			host_supported: true,
			device_supported: false,
			corpus: ["standalone_corpus1.txt", "standalone_corpus2.txt"],
			corpus_zip: ["my_corpus1.zip", "my_corpus2.zip"],
		}
	`)

	osCommonTarget := result.Config.BuildOSCommonTarget.String()
	module := result.ModuleForTests(t, "foo", osCommonTarget)

	expectedZips := []string{"my_corpus1.zip", "my_corpus2.zip"}
	for _, zipName := range expectedZips {
		installRule := module.Description("install corpus_zip_unpacked_" + zipName)
		extraCmds := installRule.Args["extraCmds"]
		android.AssertStringDoesContain(t, "Command should use zipsync to unpack zip", extraCmds, "zipsync")
	}

	ctx := result.TestContext
	foo := ctx.ModuleForTests(t, "foo", osCommonTarget).Module().(*JavaFuzzTest)

	expectedFiles := []string{"standalone_corpus1.txt", "standalone_corpus2.txt"}
	for _, file := range expectedFiles {
		found := false
		for _, c := range foo.fuzzPackagedModule.Corpus {
			if c.Base() == file {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected corpus file %s not found in fuzzPackagedModule.Corpus", file)
		}
	}
}
