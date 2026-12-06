package java

import (
	"strings"
	"testing"

	"android/soong/android"
	"android/soong/tradefed"
)

func TestPccVariant(t *testing.T) {
	t.Parallel()

	result := android.GroupFixturePreparers(
		PrepareForTestWithJavaDefaultModules,
		android.FixtureAddFile("res/values/strings.xml", nil),
	).RunTestWithBp(t, `
		android_test {
			name: "foo",
			srcs: ["a.java"],
			resource_dirs: ["res"],
			create_pcc_variant: true,
		}
	`)

	// 1. Verify standard APK exists
	foo := result.ModuleForTests(t, "foo", "android_common")
	foo.Output("foo.apk")

	// 2. Verify PCC variant APK exists
	foo.Output("foo-pcc.apk")

	// 3. Verify PCC manifest fixer logic
	pccManifest := foo.Output("manifest_fixer/AndroidManifest-pcc.xml")
	if !strings.Contains(pccManifest.Args["args"], "--pcc") {
		t.Errorf("expected --pcc flag in manifest fixer args, got %q", pccManifest.Args["args"])
	}

	// 4. Verify AAPT2 link for PCC variant uses the transformed manifest
	pccRes := foo.Output("package-res-pcc.apk")
	if !strings.Contains(pccRes.Args["flags"], pccManifest.Output.String()) {
		t.Errorf("expected PCC manifest %q in AAPT2 link flags, got %q",
			pccManifest.Output.String(), pccRes.Args["flags"])
	}

	// 5. Verify unique resource list naming for PCC variant to avoid Ninja collisions
	foo.Output("aapt2/package-res-pcc.apk_res.list")
}

func TestPccTransitiveData(t *testing.T) {
	t.Parallel()

	result := android.GroupFixturePreparers(
		PrepareForTestWithJavaDefaultModules,
	).RunTestWithBp(t, `
		android_test {
			name: "runner",
			srcs: ["runner.java"],
			data: [":helper"],
			create_pcc_variant: true,
		}

		android_test_helper_app {
			name: "helper",
			srcs: ["helper.java"],
			create_pcc_variant: true,
		}
	`)

	// 1. Verify runner and helper both have PCC variants
	runner := result.ModuleForTests(t, "runner", "android_common")
	runner.Output("runner-pcc.apk")

	helper := result.ModuleForTests(t, "helper", "android_common")
	helper.Output("helper-pcc.apk")

	// 2. Verify that runner has helper-pcc.apk in its data dependencies.
	// We check the "TestcaseRelDataFiles" in the BaseTestProvider which
	// Tradefed/atest use to find data files.
	info, _ := android.OtherModuleProvider(result.TestContext, runner.Module(),
		tradefed.BaseTestProviderKey)

	hasHelperPcc := false
	for _, relPath := range info.TestcaseRelDataFiles {
		if strings.Contains(relPath, "helper-pcc.apk") {
			hasHelperPcc = true
			break
		}
	}

	if !hasHelperPcc {
		t.Errorf("expected helper-pcc.apk in runner data "+
			"(transitive PCC discovery), but not found in %v",
			info.TestcaseRelDataFiles)
	}
}
