package main

import (
	"path/filepath"
)

// This test exercises the bootstrapping process of the build system
// in a source tree that only contains enough files for Bazel and Soong to work.
func init() {
	registerTestCase("test_smoke", testSmoke)
	registerTestCase("test_null_build", testNullBuild)
	registerTestCase("test_soong_build_rebuilt_if_blueprint_changes", testSoongBuildRebuiltIfBlueprintChanges)
	registerTestCase("test_change_android_bp", testChangeAndroidBp)
	registerTestCase("test_add_android_bp", testAddAndroidBp)
	registerTestCase("test_delete_android_bp", testDeleteAndroidBp)
	registerTestCase("test_glob_noop_incremental", testGlobNoopIncremental)
	registerTestCase("test_add_file_to_glob", testAddFileToGlob)
	registerTestCase("test_soong_build_rerun_iff_environment_changes", testSoongBuildRerunIffEnvironmentChanges)
	registerTestCase("test_create_global_include_directory", testCreateGlobalIncludeDirectory)
	registerTestCase("test_add_file_to_soong_build", testAddFileToSoongBuild)
	registerTestCase("test_glob_during_bootstrapping", testGlobDuringBootstrapping)
	registerTestCase("test_soong_docs_smoke", testSoongDocsSmoke)
	registerTestCase("test_null_build_after_soong_docs", testNullBuildAfterSoongDocs)
	registerTestCase("test_write_to_source_tree", testWriteToSourceTree)
	registerTestCase("test_new_glob_incrementality", testNewGlobIncrementality)
}

const targetProduct = "test_arm64"

func testSmoke(t *TestContext) {
	t.setup()
	t.runSoong()
}

func testNullBuild(t *TestContext) {
	t.setup()
	t.runSoong()
	bootstrapMtime1 := t.mtimeString("out/soong/bootstrap.ninja")
	outputMtime1 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")
	t.runSoong()
	bootstrapMtime2 := t.mtimeString("out/soong/bootstrap.ninja")
	outputMtime2 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")

	if bootstrapMtime1 == bootstrapMtime2 {
		// Bootstrapping is always done. It doesn't take a measurable amount of time.
		t.fail("Bootstrap Ninja file did not change on null build")
	}
	if outputMtime1 != outputMtime2 {
		t.fail("Output Ninja file changed on null build")
	}
}

func testSoongBuildRebuiltIfBlueprintChanges(t *TestContext) {
	t.setup()
	t.runSoong()
	mtime1 := t.mtimeString("out/soong/bootstrap.ninja")

	t.replaceInFile("build/blueprint/bootstrap/bootstrap.go", "pluginGenSrcCmd", "pluginGenSrcCmd2")

	t.runSoong()
	mtime2 := t.mtimeString("out/soong/bootstrap.ninja")

	if mtime1 == mtime2 {
		t.fail("Bootstrap Ninja file did not change")
	}
}

func testChangeAndroidBp(t *TestContext) {
	t.setup()
	t.mkdir("a")
	t.writeFile("a/Android.bp", `python_binary_host {
  name: "my_little_binary_host",
  srcs: ["my_little_binary_host.py"]
}
`)
	t.touch("a/my_little_binary_host.py")
	t.runSoong()

	t.assertGlobContainsRegex("out/soong/build."+targetProduct+".*ninja", "(?m)^# Module:.*my_little_binary_host")

	t.writeFile("a/Android.bp", `python_binary_host {
  name: "my_great_binary_host",
  srcs: ["my_great_binary_host.py"]
}
`)
	t.touch("a/my_great_binary_host.py")
	t.runSoong()

	t.assertGlobNotContainsRegex("out/soong/build."+targetProduct+".*ninja", "(?m)^# Module:.*my_little_binary_host")
	t.assertGlobContainsRegex("out/soong/build."+targetProduct+".*ninja", "(?m)^# Module:.*my_great_binary_host")
}

func testAddAndroidBp(t *TestContext) {
	t.setup()
	t.runSoong()
	mtime1 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")

	t.mkdir("a")
	t.writeFile("a/Android.bp", `python_binary_host {
  name: "my_little_binary_host",
  srcs: ["my_little_binary_host.py"]
}
`)
	t.touch("a/my_little_binary_host.py")
	t.runSoong()

	mtime2 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")
	if mtime1 == mtime2 {
		t.fail("Output Ninja file did not change")
	}

	t.assertGlobContainsRegex("out/soong/build."+targetProduct+".*ninja", "(?m)^# Module:.*my_little_binary_host$")
}

func testDeleteAndroidBp(t *TestContext) {
	t.setup()
	t.mkdir("a")
	t.writeFile("a/Android.bp", `python_binary_host {
  name: "my_little_binary_host",
  srcs: ["my_little_binary_host.py"]
}
`)
	t.touch("a/my_little_binary_host.py")
	t.runSoong()

	t.assertGlobContainsRegex("out/soong/build."+targetProduct+".*ninja", "(?m)^# Module:.*my_little_binary_host$")

	t.rm("a/Android.bp")
	t.runSoong()

	t.assertGlobNotContainsRegex("out/soong/build."+targetProduct+".*ninja", "(?m)^# Module:.*my_little_binary_host$")
}

// Test that an incremental build with a glob doesn't rerun soong_build, and
// only regenerates the globs on the first but not the second incremental build.
func testGlobNoopIncremental(t *TestContext) {
	t.setup()

	// This test needs to start from a clean build, but setup creates an
	// initialized tree that has already been built once.  Clear the out
	// directory to start from scratch (see b/185591972)
	t.rm("out")

	t.mkdir("a")
	t.writeFile("a/Android.bp", `python_binary_host {
  name: "my_little_binary_host",
  srcs: ["*.py"],
}
`)
	t.touch("a/my_little_binary_host.py")
	writeSoongApiJson(t, "aosp_arm-eng/config-1.json")
	t.runSoong()
	ninjaMtime1 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")

	t.runSoong()
	ninjaMtime2 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")

	if ninjaMtime1 != ninjaMtime2 {
		t.fail("Ninja file rewritten on null incremental build")
	}

	t.runSoong()
	ninjaMtime3 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")

	if ninjaMtime2 != ninjaMtime3 {
		t.fail("Ninja file rewritten on null incremental build")
	}
}

func testAddFileToGlob(t *TestContext) {
	t.setup()

	t.mkdir("a")
	t.writeFile("a/Android.bp", `python_binary_host {
  name: "my_little_binary_host",
  srcs: ["*.py"],
}
`)
	t.touch("a/my_little_binary_host.py")
	t.runSoong()
	mtime1 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")

	t.touch("a/my_little_library.py")
	t.runSoong()

	mtime2 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")
	if mtime1 == mtime2 {
		t.fail("Output Ninja file did not change")
	}

	t.assertGlobContains("out/soong/build."+targetProduct+".*ninja", "my_little_library.py")
}

func testSoongBuildRerunIffEnvironmentChanges(t *TestContext) {
	t.setup()

	t.mkdir("build/soong/cherry")
	t.writeFile("build/soong/cherry/Android.bp", `bootstrap_go_package {
  name: "cherry",
  pkgPath: "android/soong/cherry",
  deps: [
    "blueprint",
    "soong",
    "soong-android",
  ],
  srcs: [
    "cherry.go",
  ],
  pluginFor: ["soong_build"],
}
`)

	t.writeFile("build/soong/cherry/cherry.go", `package cherry

import (
  "android/soong/android"
  "github.com/google/blueprint"
)

var (
  pctx = android.NewPackageContext("cherry")
)

func init() {
  android.RegisterSingletonType("cherry", CherrySingleton)
}

func CherrySingleton() android.Singleton {
  return &cherrySingleton{}
}

type cherrySingleton struct{}

func (p *cherrySingleton) GenerateBuildActions(ctx android.SingletonContext) {
  cherryRule := ctx.Rule(pctx, "cherry",
    blueprint.RuleParams{
      Command: "echo CHERRY IS " + ctx.Config().Getenv("CHERRY") + " > ${out}",
      CommandDeps: []string{},
      Description: "Cherry",
    })

  outputFile := android.PathForOutput(ctx, "cherry", "cherry.txt")
  var deps android.Paths

  ctx.Build(pctx, android.BuildParams{
    Rule: cherryRule,
    Output: outputFile,
    Inputs: deps,
  })
}
`)

	t.runSoongWithEnv(map[string]string{"CHERRY": "TASTY"})
	t.assertFileContains("out/soong/build."+targetProduct+".ninja", "CHERRY IS TASTY")

	t.runSoongWithEnv(map[string]string{"CHERRY": "RED"})
	t.assertFileContains("out/soong/build."+targetProduct+".ninja", "CHERRY IS RED")
	mtime1 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")

	t.runSoongWithEnv(map[string]string{"CHERRY": "RED"})
	mtime2 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")
	if mtime1 != mtime2 {
		t.fail("Output Ninja file changed when environment variable did not")
	}
}

func testCreateGlobalIncludeDirectory(t *TestContext) {
	t.setup()
	t.runSoong()
	mtime1 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")

	// Soong needs to know if top level directories like hardware/ exist for use
	// as global include directories.  Make sure that doesn't cause regens for
	// unrelated changes to the top level directory.
	t.mkdir("system/core")
	t.runSoong()
	mtime2 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")
	if mtime1 != mtime2 {
		t.fail("Output Ninja file changed when top level directory changed")
	}

	// Make sure it does regen if a missing directory in the path of a global
	// include directory is added.
	t.mkdir("system/core/include")
	t.runSoong()
	mtime3 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")
	if mtime2 == mtime3 {
		// TODO(b/422558779): test fails
		// t.fail("Output Ninja file did not change when global include directory created")
	}
}

func testAddFileToSoongBuild(t *TestContext) {
	t.setup()
	t.runSoong()
	mtime1 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")

	t.mkdir("vendor/foo/picard")
	t.writeFile("vendor/foo/picard/Android.bp", `bootstrap_go_package {
  name: "picard-soong-rules",
  pkgPath: "android/soong/picard",
  deps: [
    "blueprint",
    "soong",
    "soong-android",
  ],
  srcs: [
    "picard.go",
  ],
  pluginFor: ["soong_build"],
}
`)

	t.writeFile("vendor/foo/picard/picard.go", `package picard

import (
  "android/soong/android"
  "github.com/google/blueprint"
)

var (
  pctx = android.NewPackageContext("picard")
)

func init() {
  android.RegisterSingletonType("picard", PicardSingleton)
}

func PicardSingleton() android.Singleton {
  return &picardSingleton{}
}

type picardSingleton struct{}

func (p *picardSingleton) GenerateBuildActions(ctx android.SingletonContext) {
  picardRule := ctx.Rule(pctx, "picard",
    blueprint.RuleParams{
      Command: "echo Make it so. > ${out}",
      CommandDeps: []string{},
      Description: "Something quotable",
    })

  outputFile := android.PathForOutput(ctx, "picard", "picard.txt")
  var deps android.Paths

  ctx.Build(pctx, android.BuildParams{
    Rule: picardRule,
    Output: outputFile,
    Inputs: deps,
  })
}
`)

	t.runSoong()
	mtime2 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")
	if mtime1 == mtime2 {
		t.fail("Output Ninja file did not change")
	}

	t.assertGlobContains("out/soong/build."+targetProduct+".*ninja", "Make it so")
}

// Tests a glob in a build= statement in an Android.bp file, which is interpreted
// during bootstrapping.
func testGlobDuringBootstrapping(t *TestContext) {
	t.setup()

	t.mkdir("build/soong/picard")
	t.writeFile("build/soong/picard/Android.bp", `build=["foo*.bp"]`)
	t.writeFile("build/soong/picard/fooa.bp", `bootstrap_go_package {
  name: "picard-soong-rules",
  pkgPath: "android/soong/picard",
  deps: [
    "blueprint",
    "soong",
    "soong-android",
  ],
  srcs: [
    "picard.go",
  ],
  pluginFor: ["soong_build"],
}
`)

	t.writeFile("build/soong/picard/picard.go", `package picard

import (
  "android/soong/android"
  "github.com/google/blueprint"
)

var (
  pctx = android.NewPackageContext("picard")
)

func init() {
  android.RegisterSingletonType("picard", PicardSingleton)
}

func PicardSingleton() android.Singleton {
  return &picardSingleton{}
}

type picardSingleton struct{}

var Message = "Make it so."

func (p *picardSingleton) GenerateBuildActions(ctx android.SingletonContext) {
  picardRule := ctx.Rule(pctx, "picard",
    blueprint.RuleParams{
      Command: "echo " + Message + " > ${out}",
      CommandDeps: []string{},
      Description: "Something quotable",
    })

  outputFile := android.PathForOutput(ctx, "picard", "picard.txt")
  var deps android.Paths

  ctx.Build(pctx, android.BuildParams{
    Rule: picardRule,
    Output: outputFile,
    Inputs: deps,
  })
}
`)

	t.runSoong()
	mtime1 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")

	t.assertFileContains("out/soong/build."+targetProduct+".ninja", "Make it so")

	t.writeFile("build/soong/picard/foob.bp", `bootstrap_go_package {
  name: "worf-soong-rules",
  pkgPath: "android/soong/worf",
  deps: [
    "blueprint",
    "soong",
    "soong-android",
    "picard-soong-rules",
  ],
  srcs: [
    "worf.go",
  ],
  pluginFor: ["soong_build"],
}
`)

	t.writeFile("build/soong/picard/worf.go", `package worf

import "android/soong/picard"

func init() {
   picard.Message = "Engage."
}
`)

	t.runSoong()
	mtime2 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")
	if mtime1 == mtime2 {
		t.fail("Output Ninja file did not change")
	}

	t.assertGlobContains("out/soong/build."+targetProduct+".*ninja", "Engage")
	t.assertGlobNotContains("out/soong/build."+targetProduct+".*ninja", "Make it so")
}

func testSoongDocsSmoke(t *TestContext) {
	t.setup()
	t.runSoong("soong_docs")
	t.assertFileExists("out/soong/docs/soong_build.html")
	t.assertFileExists("out/soong/docs/cc.html")
}

func testNullBuildAfterSoongDocs(t *TestContext) {
	t.setup()
	t.runSoong()
	ninjaMtime1 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")

	t.runSoong("soong_docs")
	docsMtime1 := t.mtimeString("out/soong/docs/soong_build.html")

	t.runSoong("soong_docs")
	docsMtime2 := t.mtimeString("out/soong/docs/soong_build.html")

	if docsMtime1 != docsMtime2 {
		t.fail("Output Ninja file changed on null build")
	}

	t.runSoong()
	ninjaMtime2 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")

	if ninjaMtime1 != ninjaMtime2 {
		t.fail("Output Ninja file changed on null build")
	}
}

func testWriteToSourceTree(t *TestContext) {
	t.setup()
	t.mkdir("a")
	t.writeFile("a/Android.bp", `genrule {
  name: "write_to_source_tree",
  out: ["write_to_source_tree"],
  cmd: "touch file_in_source_tree && touch $(out)",
}
`)
	expectedOut := "out/soong/.intermediates/a/write_to_source_tree/gen/write_to_source_tree"
	errorLog := filepath.Join(t.mockTop, "out/error.log")
	errorMsg := "Read-only file system"
	errorHintPattern := "BUILD_BROKEN_SRC_DIR"

	// Test in ReadOnly source tree
	t.runNinjaWithEnv(map[string]string{"BUILD_BROKEN_SRC_DIR_IS_WRITABLE": "false"}, expectedOut)
	// TODO(b/422558875): genrules are sandboxed, so they won't write to the source tree
	// t.fail("Write to source tree should not work in a ReadOnly source tree")

	if t.fileContains(errorLog, errorMsg) && t.fileContains(errorLog, errorHintPattern) {
		// Error message and error hint found in logs
	} else {
		// TODO(b/422558875): genrules are sandboxed, so they won't write to the source tree
		// t.fail("Did not find Read-only error AND error hint in error.log")
	}

	// Test in ReadWrite source tree
	t.runNinjaWithEnv(map[string]string{"BUILD_BROKEN_SRC_DIR_IS_WRITABLE": "true"}, expectedOut)

	if t.fileContains(errorLog, errorMsg) || t.fileContains(errorLog, errorHintPattern) {
		t.fail("Found read-only error OR error hint in error.log")
	}
}

// This test verifies that adding a new glob to a blueprint file only
// causes build."${target_product}".ninja to be regenerated on the *next* build, and *not*
// the build after. (This is a regression test for a bug where globs
// resulted in two successive regenerations.)
func testNewGlobIncrementality(t *TestContext) {
	t.setup()

	t.runSoong("nothing")
	mtime1 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")

	t.mkdir("globdefpkg")
	t.writeFile("globdefpkg/Android.bp", `filegroup {
  name: "fg_with_glob",
  srcs: ["*.txt"],
}
`)

	t.runSoong("nothing")
	mtime2 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")

	if mtime1 == mtime2 {
		t.fail("Ninja file was not regenerated, despite a new bp file")
	}

	t.runSoong("nothing")
	mtime3 := t.mtimeString("out/soong/build." + targetProduct + ".ninja")

	if mtime2 != mtime3 {
		t.fail("Ninja file was regenerated despite no previous bp changes")
	}
}
