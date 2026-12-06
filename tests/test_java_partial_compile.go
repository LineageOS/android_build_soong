package main

import (
	"path/filepath"
)

// This test checks partial_compile features
func init() {
	registerTestCase("test_add_new_file", func(t *TestContext) {
		t.requireExtendedMockTop("extendMockTopForJavaPartialCompileTest", extendMockTopForJavaPartialCompileTest)
		testAddNewFile(t)
	})
	registerTestCase("test_move_file", func(t *TestContext) {
		t.requireExtendedMockTop("extendMockTopForJavaPartialCompileTest", extendMockTopForJavaPartialCompileTest)
		testMoveFile(t)
	})
	registerTestCase("test_remove_file", func(t *TestContext) {
		t.requireExtendedMockTop("extendMockTopForJavaPartialCompileTest", extendMockTopForJavaPartialCompileTest)
		testRemoveFile(t)
	})
	registerTestCase("test_bp_modification", func(t *TestContext) {
		t.requireExtendedMockTop("extendMockTopForJavaPartialCompileTest", extendMockTopForJavaPartialCompileTest)
		testBpModification(t)
	})
	registerTestCase("test_incorrect_file_modification", func(t *TestContext) {
		t.requireExtendedMockTop("extendMockTopForJavaPartialCompileTest", extendMockTopForJavaPartialCompileTest)
		testIncorrectFileModification(t)
	})
	registerTestCase("test_incorrect_cross_module_file_modification", func(t *TestContext) {
		t.requireExtendedMockTop("extendMockTopForJavaPartialCompileTest", extendMockTopForJavaPartialCompileTest)
		testIncorrectCrossModuleFileModification(t)
	})
	registerTestCase("test_incorrect_api_generating_ap_modification", func(t *TestContext) {
		t.requireExtendedMockTop("extendMockTopForJavaPartialCompileTest", extendMockTopForJavaPartialCompileTest)
		testIncorrectApiGeneratingApModification(t)
	})
	registerTestCase("test_remove_inner_class", func(t *TestContext) {
		t.requireExtendedMockTop("extendMockTopForJavaPartialCompileTest", extendMockTopForJavaPartialCompileTest)
		testRemoveInnerClass(t)
	})
}

func testAddNewFile(t *TestContext) {
	t.setup()
	env := t.setPartialCompileFlags()

	// add a new file
	createExampleImpl3File(t)
	t.runNinjaWithEnv(env, implLibraryJar)
	// copy out jar
	t.mkdir("out/test_add_new_file/partial_compile")
	t.copyFile(implLibraryJar, "out/test_add_new_file/partial_compile/impl-library.jar")

	// Now run with full_compile setup
	env = t.unsetPartialCompileFlags()
	t.runSoongWithEnv(env)
	t.runNinjaWithEnv(env, implLibraryJar)

	// copy out jar
	t.mkdir("out/test_add_new_file/full_compile")
	t.copyFile(implLibraryJar, "out/test_add_new_file/full_compile/impl-library.jar")

	// compare the two jar's for equality
	t.assertJarsEqual("out/test_add_new_file/full_compile/impl-library.jar",
		"out/test_add_new_file/partial_compile/impl-library.jar")

	removeBaseDir(t)
}

func testMoveFile(t *TestContext) {
	t.setup()
	env := t.setPartialCompileFlags()
	t.runNinjaWithEnv(env, implLibraryJar)

	// create a new directory
	t.mkdir("soong-test/java/integration/impllib/newimpl")
	// rename soong-test/java/integration/impllib/ExampleImpl1.java to soong-test/java/integration/impllib/newimpl/ExampleImpl1.java
	t.renameFile("soong-test/java/integration/impllib/ExampleImpl1.java",
		"soong-test/java/integration/impllib/newimpl/ExampleImpl1.java")
	t.runNinjaWithEnv(env, implLibraryJar)
	// copy out jar
	t.mkdir("out/test_move_file/partial_compile")
	t.copyFile(implLibraryJar, "out/test_move_file/partial_compile/impl-library.jar")

	// Now run with full_compile setup
	env = t.unsetPartialCompileFlags()
	t.runSoongWithEnv(env)
	t.runNinjaWithEnv(env, implLibraryJar)
	// copy out jar
	t.mkdir("out/test_move_file/full_compile")
	t.copyFile(implLibraryJar, "out/test_move_file/full_compile/impl-library.jar")

	// compare the two jar's for equality
	t.assertJarsEqual("out/test_move_file/full_compile/impl-library.jar",
		"out/test_move_file/partial_compile/impl-library.jar")

	removeBaseDir(t)
}

func testRemoveFile(t *TestContext) {
	t.setup()
	env := t.setPartialCompileFlags()

	// remove soong-test/java/integration/impllib/ExampleImpl3.java
	t.rm("soong-test/java/integration/impllib/ExampleImpl3.java")
	t.runNinjaWithEnv(env, implLibraryJar)
	// copy out jar
	t.mkdir("out/test_remove_file/partial_compile")
	t.copyFile(implLibraryJar, "out/test_remove_file/partial_compile/impl-library.jar")

	// Now run with full_compile setup
	env = t.unsetPartialCompileFlags()
	t.runSoongWithEnv(env)
	t.runNinjaWithEnv(env, implLibraryJar)

	// copy out jar
	t.mkdir("out/test_remove_file/full_compile")
	t.copyFile(implLibraryJar, "out/test_remove_file/full_compile/impl-library.jar")

	// compare the two jar's for equality
	t.assertJarsEqual("out/test_remove_file/full_compile/impl-library.jar",
		"out/test_remove_file/partial_compile/impl-library.jar")

	removeBaseDir(t)
}

func testBpModification(t *TestContext) {
	t.setup()
	env := t.setPartialCompileFlags()

	// modify the bp file
	t.writeFile("soong-test/java/integration/Android.bp", `java_library {
    name: "impl-library",
    srcs: [
        "impllib/**/*.java",
    ],
    libs: ["provider-library-new"],
    sdk_version: "35",
}

java_library {
    name: "provider-library-new",
    srcs: ["provider/**/*.java"],
    sdk_version: "35",
}
`)

	t.runNinjaWithEnv(env, implLibraryJar)
	// copy out jar
	t.mkdir("out/test_bp_modification/partial_compile")
	t.copyFile(implLibraryJar, "out/test_bp_modification/partial_compile/impl-library.jar")

	// Now run with full_compile setup
	env = t.unsetPartialCompileFlags()
	t.runSoongWithEnv(env)
	t.runNinjaWithEnv(env, implLibraryJar)

	// copy out jar
	t.mkdir("out/test_bp_modification/full_compile")
	t.copyFile(implLibraryJar, "out/test_bp_modification/full_compile/impl-library.jar")

	// compare the two jar's for equality
	t.assertJarsEqual("out/test_bp_modification/full_compile/impl-library.jar",
		"out/test_bp_modification/partial_compile/impl-library.jar")

	removeBaseDir(t)
}

func testIncorrectFileModification(t *TestContext) {
	t.setup()
	env := t.setPartialCompileFlags()
	createExampleImpl3File(t)
	t.runNinjaWithEnv(env, implLibraryJar)

	errorLog := filepath.Join(t.mockTop, "out/error.log")
	errorRule := "FAILED: //soong-test/java/integration:impl-library javac-inc"
	errorMessage := "soong-test/java/integration/impllib/ExampleImpl3.java:15"

	// modify a java file incorrectly, inc-javac should fail
	modifyExampleImpl1File(t)

	t.runNinjaFailsWithEnv(env, implLibraryJar)

	t.assertFileContains(errorLog, errorRule)
	t.assertFileContains(errorLog, errorMessage)

	removeBaseDir(t)
}

func testIncorrectCrossModuleFileModification(t *TestContext) {
	t.setup()
	env := t.setPartialCompileFlags()
	createExampleImpl3File(t)
	t.runNinjaWithEnv(env, implLibraryJar)

	errorLog := filepath.Join(t.mockTop, "out/error.log")
	errorRule := "FAILED: //soong-test/java/integration:impl-library javac-inc"
	errorMessage := "soong-test/java/integration/impllib/ExampleImpl1.java:19"

	// modify a cross-module java file incorrectly, inc-javac should fail
	modifyProviderFile(t)

	t.runNinjaFailsWithEnv(env, implLibraryJar)

	t.assertFileContains(errorLog, errorRule)
	t.assertFileContains(errorLog, errorMessage)

	removeBaseDir(t)
}

func testIncorrectApiGeneratingApModification(t *TestContext) {
	t.setup()
	partialCompileSetupWithAp(t)
	t.runSoong()
	t.runNinja(implLibraryJar)

	errorLog := filepath.Join(t.mockTop, "out/error.log")
	errorRule := "FAILED: //soong-test/java/integration:impl-library javac-inc"
	errorMessage := "soong-test/java/integration/impllib/ExampleImpl4.java:9"

	// modify the API surface generated by AP, which is being used in impl-library
	modifyAnnotationApi(t)

	t.runNinjaFails(implLibraryJar)

	t.assertFileContains(errorLog, errorRule)
	t.assertFileContains(errorLog, errorMessage)

	removeBaseDir(t)
}

func testRemoveInnerClass(t *TestContext) {
	t.setup()
	env := t.setPartialCompileFlags()
	createApFiles(t)

	t.writeFile("soong-test/java/integration/impllib/ExampleInnerClass.java", `package soong.java.integration.impllib;

public class ExampleInnerClass {
  public static class InnerClass {
  }
}
`)

	t.runSoong()
	t.runNinjaWithEnv(env, implLibraryJar)

	t.assertJarContains(implLibraryJar, "soong/java/integration/impllib/ExampleInnerClass$InnerClass.class")

	t.writeFile("soong-test/java/integration/impllib/ExampleInnerClass.java", `package soong.java.integration.impllib;

public class ExampleInnerClass {
}
`)

	t.runNinjaWithEnv(env, implLibraryJar)

	t.assertJarNotContains(implLibraryJar, "soong/java/integration/impllib/ExampleInnerClass$InnerClass.class")

	removeBaseDir(t)
}
