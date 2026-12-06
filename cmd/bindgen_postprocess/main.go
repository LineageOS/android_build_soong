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
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: %s <outputStaticFnsFile> <wrapperFile>", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()

	if flag.NArg() != 2 {
		flag.Usage()
		os.Exit(1)
	}

	outputStaticFnsFile := flag.Arg(0)
	wrapperFile := flag.Arg(1)

	if outputStaticFnsFile == "" {
		// No static functions file used in this build
		return
	}

	content, err := os.ReadFile(outputStaticFnsFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to read %s: %s\n", outputStaticFnsFile, err)
		os.Exit(1)
	}

	lines := strings.Split(string(content), "\n")

	expected := fmt.Sprintf(`#include "%s"`, wrapperFile)
	found := false
	for i, line := range lines {
		if line == expected {
			lines[i] = fmt.Sprintf(`#include "%s"`, filepath.Base(wrapperFile))
			found = true
			break
		}
	}
	if !found {
		fmt.Fprintf(os.Stderr, "Failed to find %s in %s\n", expected, outputStaticFnsFile)
		os.Exit(1)
	}
	err = os.WriteFile(outputStaticFnsFile, []byte(strings.Join(lines, "\n")), 0644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to write %s: %s\n", outputStaticFnsFile, err)
		os.Exit(1)
	}
}
