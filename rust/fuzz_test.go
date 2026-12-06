// Copyright 2020 The Android Open Source Project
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

package rust

import (
	"strings"
	"testing"

	"github.com/google/blueprint/proptools"

	"android/soong/android"
	"android/soong/cc"
)

func TestRustFuzz(t *testing.T) {
	ctx := testRust(t, `
			rust_library {
				name: "libtest_fuzzing",
				crate_name: "test_fuzzing",
				srcs: ["foo.rs"],
			}
			rust_fuzz {
				name: "fuzz_libtest",
				srcs: ["foo.rs"],
				rustlibs: ["libtest_fuzzing"],
			}
			rust_fuzz_host {
				name: "host_fuzzer",
				srcs: ["foo.rs"],
			}
			rust_fuzz {
				name: "fuzz_hwasan",
				srcs: ["foo.rs"],
				sanitize: {
					hwaddress: true,
				},
			}
			rust_fuzz {
				name: "fuzz_mte",
				srcs: ["foo.rs"],
				sanitize: {
					memtag_heap: true,
				},
			}
	`)

	// Check that appropriate dependencies are added and that the rustlib linkage is correct.
	fuzz_libtest_mod := ctx.ModuleForTests(t, "fuzz_libtest", "android_arm64_armv8-a_asan_fuzzer").Module().(*Module)
	if !android.InList("liblibfuzzer_sys.rlib-std", fuzz_libtest_mod.Properties.AndroidMkRlibs) {
		t.Errorf("liblibfuzzer_sys rlib library dependency missing for rust_fuzz module. %#v", fuzz_libtest_mod.Properties.AndroidMkRlibs)
	}
	if !android.InList("libtest_fuzzing.rlib-std", fuzz_libtest_mod.Properties.AndroidMkRlibs) {
		t.Errorf("rustlibs not linked as rlib for rust_fuzz module.")
	}
	if !android.InList("libclang_rt.asan", fuzz_libtest_mod.transitiveAndroidMkSharedLibs.ToList()) {
		t.Errorf("libclang_rt.asan shared library dependency missing for fuzz_libtest module. Shared libs: %#v", fuzz_libtest_mod.transitiveAndroidMkSharedLibs.ToList())
	}

	// Check that compiler flags are set appropriately .
	fuzz_libtest := ctx.ModuleForTests(t, "fuzz_libtest", "android_arm64_armv8-a_asan_fuzzer").Rule("rustc")
	if !strings.Contains(fuzz_libtest.Args["rustcFlags"], "-C passes='sancov-module'") ||
		!strings.Contains(fuzz_libtest.Args["rustcFlags"], "--cfg fuzzing") {
		t.Errorf("rust_fuzz module does not contain the expected flags (sancov-module, cfg fuzzing).")
	}

	// Check that host modules support fuzzing.
	host_fuzzer := ctx.ModuleForTests(t, "host_fuzzer", "linux_glibc_x86_64_asan_fuzzer").Rule("rustc")
	if !strings.Contains(host_fuzzer.Args["rustcFlags"], "-C passes='sancov-module'") ||
		!strings.Contains(host_fuzzer.Args["rustcFlags"], "--cfg fuzzing") {
		t.Errorf("rust_fuzz_host module does not contain the expected flags (sancov-module, cfg fuzzing).")
	}
	host_fuzzer_mod := ctx.ModuleForTests(t, "host_fuzzer", "linux_glibc_x86_64_asan_fuzzer").Module().(*Module)
	if android.InList("libclang_rt.ubsan_standalone", host_fuzzer_mod.transitiveAndroidMkSharedLibs.ToList()) {
		t.Errorf("libclang_rt.ubsan_standalone shared library dependency present for host fuzzer module. Shared libs: %#v", host_fuzzer_mod.transitiveAndroidMkSharedLibs.ToList())
	}

	// Check that dependencies have 'fuzzer' variants produced for them as well.
	libtest_fuzzer := ctx.ModuleForTests(t, "libtest_fuzzing", "android_arm64_armv8-a_rlib_rlib-std_asan_fuzzer").Output("libtest_fuzzing.rlib")
	if !strings.Contains(libtest_fuzzer.Args["rustcFlags"], "-C passes='sancov-module'") ||
		!strings.Contains(libtest_fuzzer.Args["rustcFlags"], "--cfg fuzzing") {
		t.Errorf("rust_fuzz dependent library does not contain the expected flags (sancov-module, cfg fuzzing).")
	}

	// Check that fuzzer libraries that request hwasan or MTE don't have a default asan sanitizer.
	fuzz_hwasan_mod := ctx.ModuleForTests(t, "fuzz_hwasan", "android_arm64_armv8-a_hwasan_fuzzer").Module().(*Module)
	if !android.InList("liblibfuzzer_sys.rlib-std", fuzz_hwasan_mod.Properties.AndroidMkRlibs) {
		t.Errorf("liblibfuzzer_sys rlib library dependency missing for rust_fuzz module. %#v", fuzz_hwasan_mod.Properties.AndroidMkRlibs)
	}
	if !android.InList("libclang_rt.hwasan", fuzz_hwasan_mod.transitiveAndroidMkSharedLibs.ToList()) {
		t.Errorf("libclang_rt.hwasan shared library dependency missing for fuzz_hwasan module. Shared libs: %#v", fuzz_hwasan_mod.transitiveAndroidMkSharedLibs.ToList())
	}
	fuzz_mte_mod := ctx.ModuleForTests(t, "fuzz_mte", "android_arm64_armv8-a_fuzzer").Module().(*Module)
	if !android.InList("liblibfuzzer_sys.rlib-std", fuzz_mte_mod.Properties.AndroidMkRlibs) {
		t.Errorf("liblibfuzzer_sys rlib library dependency missing for rust_fuzz module. %#v", fuzz_mte_mod.Properties.AndroidMkRlibs)
	}
	if !android.InList("libclang_rt.ubsan_standalone", fuzz_mte_mod.transitiveAndroidMkSharedLibs.ToList()) {
		t.Errorf("libclang_rt.ubsan_standalone shared library dependency missing for rust_mte module. Shared libs: %#v", fuzz_mte_mod.transitiveAndroidMkSharedLibs.ToList())
	}

}

func TestRustFuzzDepBundling(t *testing.T) {
	ctx := testRust(t, `
			cc_library {
				name: "libcc_transitive_dep",
			}
			cc_library {
				name: "libcc_direct_dep",
			}
			rust_library {
				name: "libtest_fuzzing",
				crate_name: "test_fuzzing",
				srcs: ["foo.rs"],
				shared_libs: ["libcc_transitive_dep"],
			}
			rust_fuzz {
				name: "fuzz_libtest",
				srcs: ["foo.rs"],
				rustlibs: ["libtest_fuzzing"],
				shared_libs: ["libcc_direct_dep"],
			}
	`)

	fuzz_libtest := ctx.ModuleForTests(t, "fuzz_libtest", "android_arm64_armv8-a_asan_fuzzer").Module().(*Module)

	var fuzzLibInstalls []string
	for _, install := range fuzz_libtest.FuzzSharedLibraries() {
		fuzzLibInstalls = append(fuzzLibInstalls, install.Dst.Base())
	}
	if !android.InList("libcc_direct_dep.so", fuzzLibInstalls) {
		t.Errorf("rust_fuzz does not contain the expected bundled direct shared libs ('libcc_direct_dep'): %#v", fuzzLibInstalls)
	}
	if !android.InList("libcc_transitive_dep.so", fuzzLibInstalls) {
		t.Errorf("rust_fuzz does not contain the expected bundled transitive shared libs ('libcc_transitive_dep'): %#v", fuzzLibInstalls)
	}
}

func TestCCFuzzDepBundling(t *testing.T) {
	ctx := testRust(t, `
			cc_library {
				name: "libcc_transitive_dep",
			}
			rust_ffi {
				name: "libtest_fuzzing",
				crate_name: "test_fuzzing",
				srcs: ["foo.rs"],
				shared_libs: ["libcc_transitive_dep"],
			}
			rust_ffi_static {
				name: "libtest_fuzzing_static",
				crate_name: "test_fuzzing",
				srcs: ["foo.rs"],
				shared_libs: ["libcc_transitive_dep"],
			}
			cc_fuzz {
				name: "fuzz_shared_libtest",
				shared_libs: ["libtest_fuzzing"],
			}
			cc_fuzz {
				name: "fuzz_static_libtest",
				static_libs: ["libtest_fuzzing"],
			}
			cc_fuzz {
				name: "fuzz_staticffi_libtest",
				static_libs: ["libtest_fuzzing_static"],
			}
	`)

	fuzz_shared_libtest := ctx.ModuleForTests(t, "fuzz_shared_libtest", "android_arm64_armv8-a_asan_fuzzer").Module()
	fuzz_static_libtest := ctx.ModuleForTests(t, "fuzz_static_libtest", "android_arm64_armv8-a_asan_fuzzer").Module()
	fuzz_staticffi_libtest := ctx.ModuleForTests(t, "fuzz_staticffi_libtest", "android_arm64_armv8-a_asan_fuzzer").Module()

	fuzzSharedLibraries := func(module android.Module) []string {
		var allLibs []string
		if info, ok := android.OtherModuleProvider(ctx, module, cc.LinkableInfoProvider); ok {
			for _, install := range info.FuzzSharedLibraries {
				allLibs = append(allLibs, install.Dst.String())
			}
		}
		return allLibs
	}

	if libs := fuzzSharedLibraries(fuzz_shared_libtest); !android.SubstringInList(libs, "libcc_transitive_dep.so") {
		t.Errorf("cc_fuzz does not contain the expected bundled transitive shared libs from rust_ffi_shared ('libcc_transitive_dep'): %#v", libs)
	}
	if libs := fuzzSharedLibraries(fuzz_static_libtest); !android.SubstringInList(libs, "libcc_transitive_dep.so") {
		t.Errorf("cc_fuzz does not contain the expected bundled transitive shared libs from rust_ffi_static ('libcc_transitive_dep'): %#v", libs)
	}
	if libs := fuzzSharedLibraries(fuzz_staticffi_libtest); !android.SubstringInList(libs, "libcc_transitive_dep.so") {
		t.Errorf("cc_fuzz does not contain the expected bundled transitive shared libs from rust_ffi_static ('libcc_transitive_dep'): %#v", libs)
	}
}

func TestRustFuzzWithClangCoverage(t *testing.T) {
	ctx := testRust(t, `
			rust_library {
				name: "libtest_fuzzing",
				crate_name: "test_fuzzing",
				srcs: ["foo.rs"],
			}
			rust_fuzz {
				name: "fuzz_libtest",
				srcs: ["foo.rs"],
				rustlibs: ["libtest_fuzzing"],
			}
	`, android.FixtureModifyProductVariables(func(variables android.FixtureProductVariables) {
		variables.ClangCoverage = proptools.BoolPtr(true)
	}))

	// Check that appropriate dependencies are added and that the rustlib linkage is correct.
	fuzz_libtest_mod := ctx.ModuleForTests(t, "fuzz_libtest", "android_arm64_armv8-a_fuzzer").Module().(*Module)
	if !android.InList("liblibfuzzer_sys.rlib-std", fuzz_libtest_mod.Properties.AndroidMkRlibs) {
		t.Errorf("liblibfuzzer_sys rlib library dependency missing for rust_fuzz module. %#v", fuzz_libtest_mod.Properties.AndroidMkRlibs)
	}

	// Check that compiler flags are set appropriately .
	fuzz_libtest := ctx.ModuleForTests(t, "fuzz_libtest", "android_arm64_armv8-a_fuzzer").Rule("rustc")
	if !strings.Contains(fuzz_libtest.Args["rustcFlags"], "-C passes='sancov-module'") ||
		!strings.Contains(fuzz_libtest.Args["rustcFlags"], "--cfg fuzzing") {
		t.Errorf("rust_fuzz module does not contain the expected flags (sancov-module, cfg fuzzing).")
	}

	// Check that host modules support fuzzing.
	host_fuzzer := ctx.ModuleForTests(t, "fuzz_libtest", "android_arm64_armv8-a_fuzzer").Rule("rustc")
	if !strings.Contains(host_fuzzer.Args["rustcFlags"], "-C passes='sancov-module'") ||
		!strings.Contains(host_fuzzer.Args["rustcFlags"], "--cfg fuzzing") {
		t.Errorf("rust_fuzz_host module does not contain the expected flags (sancov-module, cfg fuzzing).")
	}

	// Check that dependencies have 'fuzzer' variants produced for them as well.
	libtest_fuzzer := ctx.ModuleForTests(t, "libtest_fuzzing", "android_arm64_armv8-a_rlib_rlib-std_fuzzer").Output("libtest_fuzzing.rlib")
	if !strings.Contains(libtest_fuzzer.Args["rustcFlags"], "-C passes='sancov-module'") ||
		!strings.Contains(libtest_fuzzer.Args["rustcFlags"], "--cfg fuzzing") {
		t.Errorf("rust_fuzz dependent library does not contain the expected flags (sancov-module, cfg fuzzing).")
	}
}

func TestRustFuzzWithCorpusZip(t *testing.T) {
	ctx := testRust(t, `
			rust_fuzz {
				name: "fuzz_with_corpus_zip",
				srcs: ["foo.rs"],
				corpus: ["standalone_corpus1.txt", "standalone_corpus2.txt"],
				corpus_zip: ["my_corpus.zip"],
			}
			cc_binary_host {
				name: "zipsync",
			}
	`)

	variant := "android_arm64_armv8-a_asan_fuzzer"
	module := ctx.ModuleForTests(t, "fuzz_with_corpus_zip", variant)

	installRule := module.Description("install corpus_zip_unpacked_my_corpus.zip")
	extraCmds := installRule.Args["extraCmds"]
	android.AssertStringDoesContain(t, "Command should use zipsync to unpack zip", extraCmds, "zipsync")

	expectedFiles := []string{"corpus/standalone_corpus1.txt", "corpus/standalone_corpus2.txt"}
	for _, file := range expectedFiles {
		module.Output(file)
	}
}
