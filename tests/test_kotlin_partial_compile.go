package main

// This test checks partial_compile features
func init() {
	registerTestCase("test_kt_remove_referenced_method", func(t *TestContext) {
		t.requireExtendedMockTop("extendMockTopForKotlinPartialCompileTest", extendMockTopForKotlinPartialCompileTest)
		testKtRemoveReferencedMethod(t)
	})
}

func testKtRemoveReferencedMethod(t *TestContext) {
	t.setup()
	env := t.setPartialCompileFlags()

	t.runSoongWithEnv(env)
	t.runNinjaWithEnv(env, implLibraryJar)

	t.removeLineMatching("soong-test/java/integration/impllib/KtClass.kt", "fun foo()")

	t.runNinjaFailsWithEnv(env, implLibraryJar)
}
