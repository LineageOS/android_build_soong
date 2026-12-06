package main

import (
	"path/filepath"
)

// Tests of Soong functionality
func init() {
	registerTestCase("test_m_clean_works", testMCleanWorks)
	registerTestCase("test_cipd_only_mode_works", testCipdOnlyModeWorks)
}

func testMCleanWorks(t *TestContext) {
	t.setup()

	t.mkdir("out/some_directory")
	t.touch("out/some_directory/some_file")

	t.runSoong("clean")
}

func testCipdOnlyModeWorks(t *TestContext) {
	t.setup()

	t.mkdir("cipd_only_test")
	t.writeFile("cipd_only_test/Android.bp", `
python_binary_host {
  name: "test_python_binary",
  srcs: ["main.py"],
}

cipd_package {
  name: "cipd_package1",
  package_prefix: "android/prebuilts/package1",
  package_suffix: "foo",
  version: "version1",
  files: [
    "package1_file1",
    "package1_file2",
  ],
  resolved_versions_file: "cipd.versions",
}
`)

	t.writeFile("cipd_only_test/cipd.versions", "\n")
	t.writeFile("cipd_only_test/main.py", "\n")

	t.runNinjaWithEnv(map[string]string{"SOONG_CIPD_ONLY_MODE": "true"}, "cipd_manifest")

	t.assertFileContains("out/soong/cipd_manifest/cipd_packages.json", "android/prebuilts/package1")

	files, err := filepath.Glob("out/soong/*.ninja")
	if err != nil {
		t.fail("Glob out/soong/*.ninja failed: %v", err)
	}
	for _, f := range files {
		t.assertFileNotContains(f, "test_python_binary")
	}
}
