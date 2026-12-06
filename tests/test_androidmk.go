package main

// Tests of converting license functionality of the androidmk tool
func init() {
	registerTestCase("test_rewrite_license_property_inside_current_directory", func(t *TestContext) {
		t.requireExtendedMockTop("extendMockTopForAndroidmkTest", extendMockTopForAndroidmkTest)
		testRewriteLicensePropertyInsideCurrentDirectory(t)
	})
	registerTestCase("test_rewrite_license_property_outside_current_directory", func(t *TestContext) {
		t.requireExtendedMockTop("extendMockTopForAndroidmkTest", extendMockTopForAndroidmkTest)
		testRewriteLicensePropertyOutsideCurrentDirectory(t)
	})
}

func extendMockTopForAndroidmkTest(t *TestContext) {
	// Precompile androidmk for the tests in androidmk_test.sh.
	t.runNinja("androidmk")
}

// Expect to create a new license module
func testRewriteLicensePropertyInsideCurrentDirectory(t *TestContext) {
	t.setup()

	// Create an Android.mk file
	t.mkdir("a/b")
	t.writeFile("a/b/Android.mk", `include $(CLEAR_VARS)
LOCAL_MODULE := foo
LOCAL_LICENSE_KINDS := license_kind1 license_kind2
LOCAL_LICENSE_CONDITIONS := license_condition
LOCAL_NOTICE_FILE := $(LOCAL_PATH)/license_notice1 $(LOCAL_PATH)/license_notice2
include $(BUILD_PACKAGE)
`)

	// Create an expected Android.bp file for the module "foo"
	t.writeFile("a/b/Android.bp", `package {
    // See: http://go/android-license-faq
    default_applicable_licenses: [
        "a_b_license",
    ],
}

license {
    name: "a_b_license",
    visibility: [":__subpackages__"],
    license_kinds: [
        "license_kind1",
        "license_kind2",
    ],
    license_text: [
        "license_notice1",
        "license_notice2",
    ],
}

android_app {
    name: "foo",
}
`)

	t.runAndroidmkTest("a/b/Android.mk", "a/b/Android.bp")
}

// Expect to reference to an existing license module
func testRewriteLicensePropertyOutsideCurrentDirectory(t *TestContext) {
	t.setup()

	// Create an Android.mk file
	t.mkdir("a/b/c/d")
	t.writeFile("a/b/c/d/Android.mk", `include $(CLEAR_VARS)
LOCAL_MODULE := foo
LOCAL_LICENSE_KINDS := license_kind1 license_kind2
LOCAL_LICENSE_CONDITIONS := license_condition
LOCAL_NOTICE_FILE := $(LOCAL_PATH)/../../license_notice1 $(LOCAL_PATH)/../../license_notice2
include $(BUILD_PACKAGE)
`)

	// Create an expected (input) Android.bp file at a/b/
	t.writeFile("a/b/Android.bp", `package {
    // See: http://go/android-license-faq
    default_applicable_licenses: [
        "a_b_license",
    ],
}

license {
    name: "a_b_license",
    visibility: [":__subpackages__"],
    license_kinds: [
        "license_kind1",
        "license_kind2",
    ],
    license_text: [
        "license_notice1",
        "license_notice2",
    ],
}

android_app {
    name: "bar",
}
`)

	// Create an expected (output) Android.bp file for the module "foo"
	t.writeFile("a/b/c/d/Android.bp", `package {
    // See: http://go/android-license-faq
    default_applicable_licenses: [
        "a_b_license",
    ],
}

android_app {
    name: "foo",
}
`)

	t.runAndroidmkTest("a/b/c/d/Android.mk", "a/b/c/d/Android.bp")
}
