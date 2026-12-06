package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type TestContext struct {
	realTop                  string
	mockTop                  string
	defaultWarmedUpMockTop   string
	warmedUpMockTop          string
	warmedUpMockTopCache     map[string]string
	mockTopToCleanUp         []string
	warmedUpMockTopToCleanUp []string
	defaultEnv               map[string]string
}

type testHarnessFail struct{}

func newTestHarness(top string, defaultEnv map[string]string) *TestContext {
	t := &TestContext{
		realTop:              top,
		warmedUpMockTopCache: make(map[string]string),
		defaultEnv:           defaultEnv,
	}

	if mock := os.Getenv("HARDWIRED_MOCK_TOP"); mock != "" {
		t.mockTop = mock
	} else if mock := os.Getenv("MOCK_TOP"); mock != "" {
		t.mockTop = mock
	} else {
		dir, err := os.MkdirTemp("", "st.*")
		if err != nil {
			panic(fmt.Sprintf("Failed to create MOCK_TOP tempdir: %v", err))
		}
		t.mockTop = dir
		t.mockTopToCleanUp = append(t.mockTopToCleanUp, t.mockTop)
	}

	if warmed := os.Getenv("WARMED_UP_MOCK_TOP"); warmed != "" {
		t.defaultWarmedUpMockTop = warmed
	} else {
		f, err := os.CreateTemp("", "soong_integration_tests_warmup.*.tar")
		if err != nil {
			panic(fmt.Sprintf("Failed to create WARMED_UP_MOCK_TOP tempfile: %v", err))
		}
		f.Close()
		t.defaultWarmedUpMockTop = f.Name()
		t.warmedUpMockTopToCleanUp = append(t.warmedUpMockTopToCleanUp, t.defaultWarmedUpMockTop)
		t.warmupMockTop()
	}
	t.warmedUpMockTop = t.defaultWarmedUpMockTop
	return t
}

func (t *TestContext) info(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	fmt.Printf("\x1b[92;1m[TEST HARNESS INFO]\x1b[0m %s\n", msg)
}

func (t *TestContext) fail(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	fmt.Printf("\x1b[91;1mFAILED:\x1b[0m %s\n", msg)
	panic(testHarnessFail{})
}

func (t *TestContext) runTest(tc TestCase) (success bool) {
	t.warmedUpMockTop = t.defaultWarmedUpMockTop
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(testHarnessFail); ok {
				success = false
			} else {
				fmt.Printf("\x1b[91;1mPANIC:\x1b[0m %v\n", r)
				success = false
			}
		}
	}()

	os.Clearenv()
	for k, v := range t.defaultEnv {
		os.Setenv(k, v)
	}

	tc.Func(t)
	return true
}

func (t *TestContext) setup() {
	t.cleanupMockTop()
	t.mkdir(t.mockTop)
	t.chdir(t.mockTop)

	cmd := exec.Command("tar", "xf", t.warmedUpMockTop)
	cmd.Dir = t.mockTop
	if out, err := cmd.CombinedOutput(); err != nil {
		t.fail("Failed to untar archive %s: %v\nOutput: %s", t.warmedUpMockTop, err, string(out))
	}
}

func (t *TestContext) cleanupMockTop() {
	t.chdir("/")
	if t.mockTop != "" {
		_ = os.RemoveAll(t.mockTop)
	}
}

func (t *TestContext) cleanupAll() {
	t.chdir("/")
	for _, m := range t.mockTopToCleanUp {
		_ = os.RemoveAll(m)
	}
	for _, m := range t.warmedUpMockTopToCleanUp {
		_ = os.Remove(m)
	}
}

func (t *TestContext) archiveDirectory(dir, archivePath, exclude string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.fail("Failed to read dir %s: %v", dir, err)
	}
	args := []string{"cf", archivePath}
	if exclude != "" {
		args = append(args, "--exclude", exclude)
	}
	for _, entry := range entries {
		args = append(args, entry.Name())
	}
	cmd := exec.Command("tar", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.fail("Failed to tar directory %s: %v\nOutput: %s", dir, err, string(out))
	}
}

func (t *TestContext) warmupMockTop() {
	t.info("Warming up mock top ...")
	t.info("Mock top warmup archive: %s", t.defaultWarmedUpMockTop)
	t.cleanupMockTop()
	t.mkdir(t.mockTop)
	t.chdir(t.mockTop)

	t.createMockSoong()
	t.runSoong()

	t.archiveDirectory(t.mockTop, t.defaultWarmedUpMockTop, "out/.path_interposer_log")
}

func (t *TestContext) requireExtendedMockTop(name string, fn func(t *TestContext)) {
	if name == "" {
		t.warmedUpMockTop = t.defaultWarmedUpMockTop
		return
	}
	if cached, ok := t.warmedUpMockTopCache[name]; ok {
		t.warmedUpMockTop = cached
		return
	}

	oldMockTop := t.defaultWarmedUpMockTop
	f, err := os.CreateTemp("", "soong_integration_tests_warmup.*.tar")
	if err != nil {
		t.fail("Failed to create warmup tar tempfile: %v", err)
	}
	f.Close()
	newArchive := f.Name()
	t.warmedUpMockTopToCleanUp = append(t.warmedUpMockTopToCleanUp, newArchive)

	t.info("Extending mock top with %s ...", name)
	t.info("New mock top archive: %s", newArchive)

	t.cleanupMockTop()
	t.mkdir(t.mockTop)
	t.chdir(t.mockTop)

	cmd := exec.Command("tar", "xf", oldMockTop)
	cmd.Dir = t.mockTop
	if out, err := cmd.CombinedOutput(); err != nil {
		t.fail("Failed to untar old archive %s: %v\nOutput: %s", oldMockTop, err, string(out))
	}

	fn(t)

	t.archiveDirectory(t.mockTop, newArchive, "out/.path_interposer_log")
	t.warmedUpMockTopCache[name] = newArchive
	t.warmedUpMockTop = newArchive
}

func (t *TestContext) copyDirectory(dir string) {
	parent := filepath.Dir(dir)
	t.mkdir(filepath.Join(t.mockTop, parent))
	cmd := exec.Command("cp", "-R", filepath.Join(t.realTop, dir), filepath.Join(t.mockTop, parent))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.fail("Failed to copy directory %s: %v\nOutput: %s", dir, err, string(out))
	}
}

func (t *TestContext) deleteDirectory(dir string) {
	t.rm(filepath.Join(t.mockTop, dir))
}

func (t *TestContext) symlinkFile(file string) {
	t.mkdir(filepath.Join(t.mockTop, filepath.Dir(file)))
	if err := os.Symlink(filepath.Join(t.realTop, file), filepath.Join(t.mockTop, file)); err != nil && !os.IsExist(err) {
		t.fail("Failed to symlink file %s: %v", file, err)
	}
}

func (t *TestContext) symlinkDirectory(dir string) {
	t.mkdir(filepath.Join(t.mockTop, dir))
	entries, err := os.ReadDir(filepath.Join(t.realTop, dir))
	if err != nil {
		t.fail("Failed to read dir %s: %v", dir, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		target := filepath.Join(t.mockTop, dir, name)
		source := filepath.Join(t.realTop, dir, name)
		if _, err := os.Lstat(target); err == nil {
			if !isDir(source) || !isDir(target) {
				t.fail("Trying to symlink %s twice", dir)
			}
		} else {
			if err := os.Symlink(source, target); err != nil {
				t.fail("Failed to symlink %s: %v", target, err)
			}
		}
	}
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func (t *TestContext) createMockSoong() {
	t.copyDirectory("build/blueprint")
	t.copyDirectory("build/soong")
	t.copyDirectory("build/make")

	t.symlinkDirectory("external/compiler-rt")
	t.symlinkDirectory("external/go-cmp")
	t.symlinkDirectory("external/golang-protobuf")
	t.symlinkDirectory("external/licenseclassifier")
	t.symlinkDirectory("external/pogreb")
	t.symlinkDirectory("external/protobuf")
	t.symlinkDirectory("external/python")
	t.symlinkDirectory("external/spdx-tools")
	t.symlinkDirectory("external/sqlite")
	t.symlinkDirectory("external/starlark-go")
	t.symlinkDirectory("prebuilts/build-tools")
	t.symlinkDirectory("prebuilts/siso")
	t.symlinkDirectory("prebuilts/clang/host")
	t.symlinkDirectory("prebuilts/go")
	t.symlinkDirectory("prebuilts/sdk")

	t.touch("Android.bp")

	writeSoongApiJson(t, "test_arm64/config-1.json")
	writeSoongApiJson(t, "aosp_arm-eng/config-1.json")
}

func (t *TestContext) runCommand(cmdPath string, args []string, env map[string]string) (string, error) {
	cmd := exec.Command(cmdPath, args...)
	cmd.Dir = t.mockTop

	envMap := make(map[string]string)
	for _, e := range os.Environ() {
		if idx := strings.IndexByte(e, '='); idx >= 0 {
			envMap[e[:idx]] = e[idx+1:]
		}
	}
	defaults := map[string]string{
		"OUT_DIR":              "out",
		"USE_RBE":              "false",
		"TARGET_PRODUCT":       "test_arm64",
		"TARGET_RELEASE":       "trunk_staging",
		"TARGET_BUILD_VARIANT": "eng",
	}
	for k, v := range defaults {
		envMap[k] = v
	}
	for k, v := range env {
		envMap[k] = v
	}

	cmd.Env = make([]string, 0, len(envMap))
	for k, v := range envMap {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	sort.Strings(cmd.Env)

	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (t *TestContext) runSoong(args ...string) {
	t.runSoongWithEnv(nil, args...)
}

func (t *TestContext) runSoongWithEnv(env map[string]string, args ...string) {
	cmdArgs := append([]string{"--make-mode", "--skip-ninja", "--skip-config", "--soong-only", "--skip-soong-tests"}, args...)
	out, err := t.runCommand("build/soong/soong_ui.bash", cmdArgs, env)
	if err != nil {
		t.fail("runSoong failed: %v\nOutput:\n%s", err, out)
	}
}

func (t *TestContext) runSoongFails(args ...string) string {
	return t.runSoongFailsWithEnv(nil, args...)
}

func (t *TestContext) runSoongFailsWithEnv(env map[string]string, args ...string) string {
	cmdArgs := append([]string{"--make-mode", "--skip-ninja", "--skip-config", "--soong-only", "--skip-soong-tests"}, args...)
	out, err := t.runCommand("build/soong/soong_ui.bash", cmdArgs, env)
	if err == nil {
		t.fail("runSoong expected to fail but succeeded.\nOutput:\n%s", out)
	}
	return out
}

func (t *TestContext) runNinja(args ...string) {
	t.runNinjaWithEnv(nil, args...)
}

func (t *TestContext) runNinjaWithEnv(env map[string]string, args ...string) {
	cmdArgs := append([]string{"--make-mode", "--skip-config", "--soong-only", "--skip-soong-tests"}, args...)
	out, err := t.runCommand("build/soong/soong_ui.bash", cmdArgs, env)
	if err != nil {
		t.fail("runNinja failed: %v\nOutput:\n%s", err, out)
	}
}

func (t *TestContext) runNinjaFails(args ...string) string {
	return t.runNinjaFailsWithEnv(nil, args...)
}

func (t *TestContext) runNinjaFailsWithEnv(env map[string]string, args ...string) string {
	cmdArgs := append([]string{"--make-mode", "--skip-config", "--soong-only", "--skip-soong-tests"}, args...)
	out, err := t.runCommand("build/soong/soong_ui.bash", cmdArgs, env)
	if err == nil {
		t.fail("runNinja expected to fail but succeeded.\nOutput:\n%s", out)
	}
	return out
}

func (t *TestContext) assertFilesEqual(file1, file2 string) {
	b1, err := os.ReadFile(file1)
	if err != nil {
		t.fail("Failed to read file1 (%s): %v", file1, err)
	}
	b2, err := os.ReadFile(file2)
	if err != nil {
		t.fail("Failed to read file2 (%s): %v", file2, err)
	}
	if !bytes.Equal(b1, b2) {
		cmd := exec.Command("diff", "-u", file1, file2)
		cmd.Dir = t.mockTop
		out, _ := cmd.CombinedOutput()
		t.fail("Files are different: %s %s\n%s", file1, file2, string(out))
	}
}

func (t *TestContext) sortedLines(file string) []string {
	content, err := os.ReadFile(file)
	if err != nil {
		t.fail("Failed to read file %s: %v", file, err)
	}
	lines := strings.Split(string(content), "\n")
	var nonEol []string
	for _, l := range lines {
		if l != "" {
			nonEol = append(nonEol, l)
		}
	}
	sort.Strings(nonEol)
	return nonEol
}

func (t *TestContext) compareIncrementalFiles(dirFull, dirIncremental string) {
	files, err := filepath.Glob(filepath.Join(dirFull, "*.ninja*"))
	if err != nil {
		t.fail("Glob failed: %v", err)
	}
	count := 0
	for _, fileBefore := range files {
		basename := filepath.Base(fileBefore)
		fileAfter := filepath.Join(dirIncremental, basename)
		if basename == "build.test_arm64.ninja" {
			fmt.Printf("Performing superset check for %s...\n", basename)
			beforeLines := t.sortedLines(fileBefore)
			afterLines := t.sortedLines(fileAfter)
			afterSet := make(map[string]bool, len(afterLines))
			for _, l := range afterLines {
				afterSet[l] = true
			}
			var extraLines []string
			for _, l := range beforeLines {
				if !afterSet[l] {
					extraLines = append(extraLines, l)
				}
			}
			if len(extraLines) > 0 {
				t.fail("ERROR: %s is NOT a superset of %s.\nThe following lines were in the 'before' file but not the 'after' file:\n%s",
					fileAfter, fileBefore, strings.Join(extraLines, "\n"))
			}
		} else if basename == "build.test_arm64.ninja.globs_time" || basename == "build.test_arm64.ninja.glob_results" {
			// skip timestamp file
		} else {
			t.assertFilesEqual(fileBefore, fileAfter)
		}
		count++
	}
	fmt.Printf("Compared %d ninja files\n", count)
}

func (t *TestContext) compareFilesParity(dirBefore, dirAfter string) {
	files, err := filepath.Glob(filepath.Join(dirBefore, "*.*"))
	if err != nil {
		t.fail("Glob failed: %v", err)
	}
	count := 0
	for _, fileBefore := range files {
		basename := filepath.Base(fileBefore)
		fileAfter := filepath.Join(dirAfter, basename)
		if basename == "build.test_arm64.ninja.globs_time" || basename == "build.test_arm64.ninja.glob_results" {
			// skip timestamp file
		} else {
			t.assertFilesEqual(fileBefore, fileAfter)
			count++
		}
	}
	fmt.Printf("Compared %d ninja files\n", count)
}

func (t *TestContext) compareIncrementalAndFullAnalysis(args ...string) {
	t.compareIncrementalAndFullAnalysisWithEnv(nil, args...)
}

func (t *TestContext) compareIncrementalAndFullAnalysisWithEnv(env map[string]string, args ...string) {
	incEnv := map[string]string{"SOONG_INCREMENTAL_ANALYSIS": "true"}
	for k, v := range env {
		incEnv[k] = v
	}
	t.runSoongWithEnv(incEnv, args...)
	t.mkdir("incremental")
	t.copyGlob("out/soong/build.test_arm64*.ninja*", "incremental")

	t.touch("Android.bp")
	fullEnv := map[string]string{"SOONG_INCREMENTAL_ANALYSIS": "false"}
	for k, v := range env {
		fullEnv[k] = v
	}
	t.runSoongWithEnv(fullEnv, args...)
	t.mkdir("full")
	t.copyGlob("out/soong/build.test_arm64*.ninja*", "full")

	t.compareIncrementalFiles("full", "incremental")
}

func (t *TestContext) assertJarsEqual(jar1Path, jar2Path string) {
	m1 := t.generateJarManifest(jar1Path)
	m2 := t.generateJarManifest(jar2Path)

	for path, crc1 := range m1 {
		if crc2, ok := m2[path]; ok {
			if crc1 != crc2 {
				t.fail("DIFFERENCE (Modified): %s", path)
			}
			delete(m2, path)
		} else {
			t.fail("DIFFERENCE (Removed): %s", path)
		}
	}
	for path := range m2 {
		t.fail("DIFFERENCE (Added): %s", path)
	}
}

func (t *TestContext) generateJarManifest(jarPath string) map[string]uint32 {
	r, err := zip.OpenReader(jarPath)
	if err != nil {
		t.fail("Not a valid JAR/ZIP file: %s (%v)", jarPath, err)
	}
	defer r.Close()

	manifest := make(map[string]uint32)
	for _, f := range r.File {
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		manifest[f.Name] = f.CRC32
	}
	return manifest
}

func (t *TestContext) assertJarContains(jarPath, filename string) {
	manifest := t.generateJarManifest(jarPath)
	if _, ok := manifest[filename]; !ok {
		t.fail("Expected JAR %s to contain %s", jarPath, filename)
	}
}

func (t *TestContext) assertJarNotContains(jarPath, filename string) {
	manifest := t.generateJarManifest(jarPath)
	if _, ok := manifest[filename]; ok {
		t.fail("Expected JAR %s not to contain %s", jarPath, filename)
	}
}

func (t *TestContext) runAndroidmkTest(mkFile, expectedBpFile string) {
	files, err := filepath.Glob("*/host/*/bin/androidmk")
	if err != nil || len(files) != 1 {
		t.fail("Expected exactly one androidmk binary, found %v (err=%v)", files, err)
	}
	cmd := exec.Command(files[0], mkFile)
	cmd.Dir = t.mockTop
	cmd.Env = append(os.Environ(), "ANDROID_BUILD_TOP="+t.mockTop)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.fail("androidmk command failed: %v\nOutput: %s", err, string(out))
	}
	expected := t.readFile(expectedBpFile)
	if string(out) != expected {
		t.fail("The output is not the same as the expected.\nExpected:\n%s\nGot:\n%s", expected, string(out))
	}
	fmt.Println("Succeeded")
}

func (t *TestContext) setPartialCompileFlags() map[string]string {
	must(os.Setenv("SOONG_PARTIAL_COMPILE", "true"))
	must(os.Setenv("SOONG_USE_PARTIAL_COMPILE", "true"))
	return map[string]string{
		"SOONG_PARTIAL_COMPILE":     "true",
		"SOONG_USE_PARTIAL_COMPILE": "true",
	}
}

func (t *TestContext) unsetPartialCompileFlags() map[string]string {
	must(os.Setenv("SOONG_PARTIAL_COMPILE", "false"))
	must(os.Setenv("SOONG_USE_PARTIAL_COMPILE", "true"))
	return map[string]string{
		"SOONG_PARTIAL_COMPILE":     "false",
		"SOONG_USE_PARTIAL_COMPILE": "true",
	}
}

func (t *TestContext) mkdir(path string) {
	if err := os.MkdirAll(path, 0755); err != nil {
		t.fail("mkdir failed (%s): %v", path, err)
	}
}

func (t *TestContext) touch(path string) {
	if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
		now := time.Now()
		_ = os.Chtimes(path, now, now)
	} else {
		t.mkdir(filepath.Dir(path))
		if err := os.WriteFile(path, nil, 0644); err != nil {
			t.fail("touch failed (%s): %v", path, err)
		}
	}
}

func (t *TestContext) writeFile(path string, content string) {
	t.mkdir(filepath.Dir(path))
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.fail("writeFile failed (%s): %v", path, err)
	}
}

func (t *TestContext) appendFile(path string, content string) {
	t.mkdir(filepath.Dir(path))
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		t.fail("appendFile failed (%s): %v", path, err)
	}
	defer f.Close()
	if _, err := f.WriteString(content); err != nil {
		t.fail("appendFile write failed (%s): %v", path, err)
	}
}

func (t *TestContext) readFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		t.fail("readFile failed (%s): %v", path, err)
	}
	return string(b)
}

func (t *TestContext) rm(path string) {
	if err := os.RemoveAll(path); err != nil {
		t.fail("rm failed (%s): %v", path, err)
	}
}

func (t *TestContext) copyFile(src, dst string) {
	b, err := os.ReadFile(src)
	if err != nil {
		t.fail("copyFile read failed (%s): %v", src, err)
	}
	t.mkdir(filepath.Dir(dst))
	if err := os.WriteFile(dst, b, 0644); err != nil {
		t.fail("copyFile write failed (%s): %v", dst, err)
	}
}

func (t *TestContext) copyGlob(pattern, dstDir string) {
	files, err := filepath.Glob(filepath.Join(t.mockTop, pattern))
	if err != nil {
		t.fail("copyGlob failed for pattern %s: %v", pattern, err)
	}
	t.mkdir(dstDir)
	for _, f := range files {
		dst := filepath.Join(t.mockTop, dstDir, filepath.Base(f))
		info, err := os.Stat(f)
		if err != nil {
			t.fail("Stat failed for %s: %v", f, err)
		}
		if info.IsDir() {
			cmd := exec.Command("cp", "-pr", f, dst)
			cmd.Dir = t.mockTop
			if out, err := cmd.CombinedOutput(); err != nil {
				t.fail("cp -pr failed: %v\nOutput: %s", err, string(out))
			}
		} else {
			cmd := exec.Command("cp", "-p", f, dst)
			cmd.Dir = t.mockTop
			if out, err := cmd.CombinedOutput(); err != nil {
				t.fail("cp -p failed: %v\nOutput: %s", err, string(out))
			}
		}
	}
}

func (t *TestContext) renameFile(src, dst string) {
	t.mkdir(filepath.Dir(dst))
	if err := os.Rename(src, dst); err != nil {
		t.fail("renameFile failed (%s -> %s): %v", src, dst, err)
	}
}

func (t *TestContext) mtimeString(path string) string {
	fi, err := os.Stat(path)
	if err != nil {
		t.fail("mtimeString Stat failed (%s): %v", path, err)
	}
	return fi.ModTime().String()
}

func (t *TestContext) fileContains(path, substr string) bool {
	content := t.readFile(path)
	return strings.Contains(content, substr)
}

func (t *TestContext) assertFileContains(path, substr string) {
	if !t.fileContains(path, substr) {
		t.fail("Expected file %s to contain %q", path, substr)
	}
}

func (t *TestContext) assertFileNotContains(path, substr string) {
	if t.fileContains(path, substr) {
		t.fail("Expected file %s not to contain %q", path, substr)
	}
}

func (t *TestContext) assertFileExists(path string) {
	if _, err := os.Stat(path); err != nil {
		t.fail("Expected file %s to exist: %v", path, err)
	}
}

func (t *TestContext) assertFileNotExists(path string) {
	if _, err := os.Stat(path); err == nil {
		t.fail("Expected file %s not to exist", path)
	}
}

func (t *TestContext) removeLineMatching(path, pattern string) {
	content := t.readFile(path)
	lines := strings.Split(content, "\n")
	var newLines []string
	for _, l := range lines {
		if !strings.Contains(l, pattern) {
			newLines = append(newLines, l)
		}
	}
	t.writeFile(path, strings.Join(newLines, "\n"))
}

func (t *TestContext) replaceInFile(path, old, new string) {
	content := t.readFile(path)
	newContent := strings.ReplaceAll(content, old, new)
	t.writeFile(path, newContent)
}

func (t *TestContext) chdir(path string) {
	if err := os.Chdir(path); err != nil {
		t.fail("chdir failed (%s): %v", path, err)
	}
}

func (t *TestContext) globContains(globPattern, substr string) bool {
	files, err := filepath.Glob(globPattern)
	if err != nil {
		t.fail("globContains glob failed (%s): %v", globPattern, err)
	}
	for _, f := range files {
		content, err := os.ReadFile(f)
		if err == nil && strings.Contains(string(content), substr) {
			return true
		}
	}
	return false
}

func (t *TestContext) assertGlobContains(globPattern, substr string) {
	if !t.globContains(globPattern, substr) {
		t.fail("Expected files matching glob %s to contain %q", globPattern, substr)
	}
}

func (t *TestContext) assertGlobNotContains(globPattern, substr string) {
	if t.globContains(globPattern, substr) {
		t.fail("Expected files matching glob %s not to contain %q", globPattern, substr)
	}
}

func (t *TestContext) globContainsRegex(globPattern, regexPattern string) bool {
	files, err := filepath.Glob(globPattern)
	if err != nil {
		t.fail("globContainsRegex glob failed (%s): %v", globPattern, err)
	}
	if len(files) == 0 {
		cwd, _ := os.Getwd()
		fmt.Printf("No files matched %q. cwd: %s\n", globPattern, cwd)
	}
	re := regexp.MustCompile(regexPattern)
	for _, f := range files {
		content, err := os.ReadFile(f)
		if err == nil && re.Match(content) {
			return true
		}
	}
	return false
}

func (t *TestContext) assertGlobContainsRegex(globPattern, regexPattern string) {
	if !t.globContainsRegex(globPattern, regexPattern) {
		t.fail("Expected files matching glob %s to match regex %q", globPattern, regexPattern)
	}
}

func (t *TestContext) assertGlobNotContainsRegex(globPattern, regexPattern string) {
	if t.globContainsRegex(globPattern, regexPattern) {
		t.fail("Expected files matching glob %s not to match regex %q", globPattern, regexPattern)
	}
}

func writeSoongApiJson(t *TestContext, filename string) {
	dir := "out/soong/soong_api"
	t.mkdir(dir)
	content := `{
    "product": {
    }
}
`
	t.writeFile(filepath.Join(dir, filename), content)
}
