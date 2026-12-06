// Copyright 2026 Google Inc. All rights reserved.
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

package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run executes the test mapping validation program based on the provided CLI arguments.
// It returns an error on failure instead of exiting directly to enable full testability.
func run(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("test_mapping_validator", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var fileListPath string
	var suiteIndexPath string
	var moduleInfoPath string
	var stampPath string
	var depfilePath string
	fs.StringVar(&fileListPath, "file-list", "", "Path to the TEST_MAPPING.list file")
	fs.StringVar(&suiteIndexPath, "suite-index", "", "Path to the generated test_mapping_module_index.json mapping test module names to registered suites")
	fs.StringVar(&moduleInfoPath, "module-info", "", "Optional path to Kati target module-info.json")
	fs.StringVar(&stampPath, "stamp", "", "Output stamp file to touch upon success")
	fs.StringVar(&depfilePath, "depfile", "", "Output Ninja dependency file (.d)")

	if err := fs.Parse(args); err != nil {
		return err
	}

	if fileListPath == "" || suiteIndexPath == "" || stampPath == "" {
		fs.Usage()
		return fmt.Errorf("missing required arguments: --file-list, --suite-index, and --stamp must be set")
	}

	// Load suite index
	suiteIndex, err := loadSuiteIndex(suiteIndexPath)
	if err != nil {
		return fmt.Errorf("loading suite index: %w", err)
	}

	// Load file list
	mappingPaths, err := loadFileList(fileListPath)
	if err != nil {
		return fmt.Errorf("loading file list: %w", err)
	}

	// Load module-info keys if provided
	var moduleInfo map[string]bool
	if moduleInfoPath != "" {
		moduleInfo, err = loadModuleInfoKeys(moduleInfoPath)
		if err != nil {
			return fmt.Errorf("loading module-info: %w", err)
		}
	}

	// Parse all files in parallel
	results := parseAllParallel(mappingPaths)

	// Validate all parsed files
	diagnostics := validate(suiteIndex, results, moduleInfo)

	// Report findings and capture log output
	var reportBuf bytes.Buffer
	printDiagnostics(&reportBuf, "TEST_MAPPING Validation Warnings", diagnostics)

	// Write to stdout (for direct execution / console logs / tests)
	if _, err := stdout.Write(reportBuf.Bytes()); err != nil {
		return fmt.Errorf("writing to stdout: %w", err)
	}

	// Write depfile if requested
	if depfilePath != "" {
		if err := writeDepfile(depfilePath, stampPath, mappingPaths); err != nil {
			return fmt.Errorf("writing depfile: %w", err)
		}
	}

	// Write stamp file (which doubles as the validation log file)
	if err := writeStamp(stampPath, reportBuf.Bytes()); err != nil {
		return fmt.Errorf("writing stamp: %w", err)
	}

	return nil
}

// loadModuleInfoKeys parses only the top-level JSON keys from module-info.json
// to keep parsing lightning-fast and memory-efficient.
func loadModuleInfoKeys(path string) (map[string]bool, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening module-info %q: %w", path, err)
	}
	defer file.Close()

	dec := json.NewDecoder(file)

	// Read the opening '{'
	t, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("reading open bracket of module-info: %w", err)
	}
	delim, ok := t.(json.Delim)
	if !ok || delim != '{' {
		return nil, fmt.Errorf("expected '{' at start of module-info, got %v", t)
	}

	keysMap := make(map[string]bool)

	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("reading module-info token: %w", err)
		}
		key, ok := t.(string)
		if !ok {
			return nil, fmt.Errorf("expected string key in module-info, got %v", t)
		}
		keysMap[key] = true

		// Skip the value corresponding to this key.
		var rawVal json.RawMessage
		if err := dec.Decode(&rawVal); err != nil {
			return nil, fmt.Errorf("skipping value for key %q in module-info: %w", key, err)
		}
	}

	return keysMap, nil
}
