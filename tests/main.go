package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/google/blueprint/prebuiltos"
)

type TestCase struct {
	Name string
	Func func(t *TestContext)
}

var allTests []TestCase

func registerTestCase(name string, fn func(t *TestContext)) {
	allTests = append(allTests, TestCase{Name: name, Func: fn})
}

func getTop() string {
	top := os.Getenv("TOP")
	if top == "" {
		top = os.Getenv("ANDROID_BUILD_TOP")
	}
	if !filepath.IsAbs(top) {
		return ""
	}
	return top
}

func main() {
	fromFlag := flag.String("from", "", "run this test and all following tests, in case a prior run failed and you want to resume.")
	flag.Parse()

	top := getTop()
	if top == "" {
		fmt.Fprintf(os.Stderr, "TOP is not set and could not be determined.\n")
		os.Exit(1)
	}

	os.Clearenv()
	os.Setenv("PATH", filepath.Join(top, "prebuilts/build-tools/path", prebuiltos.PrebuiltOS()))
	os.Setenv("ALLOW_MISSING_DEPENDENCIES", "true")
	os.Setenv("ALLOW_BP_UNDER_SYMLINKS", "true")

	sort.Slice(allTests, func(i, j int) bool {
		return allTests[i].Name < allTests[j].Name
	})

	args := flag.Args()
	var testsToRun []TestCase

	testMap := make(map[string]TestCase)
	for _, tc := range allTests {
		testMap[tc.Name] = tc
	}

	if *fromFlag != "" {
		fromIndex := -1
		for i, tc := range allTests {
			if tc.Name == *fromFlag {
				fromIndex = i
				break
			}
		}
		if fromIndex == -1 {
			fmt.Fprintf(os.Stderr, "Unknown test: %s\n", *fromFlag)
			os.Exit(1)
		}
		testsToRun = allTests[fromIndex:]
	} else if len(args) == 0 {
		testsToRun = allTests
	} else {
		for _, arg := range args {
			if tc, ok := testMap[arg]; ok {
				testsToRun = append(testsToRun, tc)
			} else {
				fmt.Fprintf(os.Stderr, "Unknown test: %s\n", arg)
				os.Exit(1)
			}
		}
	}

	if len(testsToRun) == 0 {
		fmt.Fprintf(os.Stderr, "No tests found\n")
		os.Exit(1)
	}

	defaultEnv := map[string]string{
		"PATH":                       filepath.Join(top, "prebuilts/build-tools/path", prebuiltos.PrebuiltOS()),
		"ALLOW_MISSING_DEPENDENCIES": "true",
		"ALLOW_BP_UNDER_SYMLINKS":    "true",
	}

	harness := newTestHarness(top, defaultEnv)
	defer harness.cleanupAll()

	harness.info("Starting Soong integration test suite")
	harness.info("Mock top: %s", harness.mockTop)
	harness.info("Found %d tests", len(testsToRun))

	failed := false
	for _, tc := range testsToRun {
		harness.info("Running test case \x1b[96;1m%s\x1b[0m", tc.Name)
		if !harness.runTest(tc) {
			failed = true
			break
		}
		harness.info("Completed test case \x1b[96;1m%s\x1b[0m", tc.Name)
	}

	if failed {
		os.Exit(1)
	}
}

func must(e error) {
	if e != nil {
		fmt.Fprintf(os.Stderr, "ERROR: %s\n", e.Error())
		os.Exit(1)
	}
}
