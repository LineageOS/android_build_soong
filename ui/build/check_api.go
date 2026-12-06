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

package build

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

func cleanCheckApiDir(ctx Context, config Config) {
	checkApiDir := filepath.Join(config.SoongOutDir(), "check_api")
	if err := os.RemoveAll(checkApiDir); err != nil {
		ctx.Fatalf("Failed to clean check_api dir %s: %s", checkApiDir, err)
	}
}

func runCheckApi(ctx Context, config Config) {
	checkApiDir := filepath.Join(config.SoongOutDir(), "check_api")
	entries, err := os.ReadDir(checkApiDir)
	if os.IsNotExist(err) {
		return
	} else if err != nil {
		ctx.Fatalf("Failed to read check_api dir %s: %s", checkApiDir, err)
	}

	var cmdFiles []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".cmd") {
			cmdFiles = append(cmdFiles, filepath.Join(checkApiDir, entry.Name()))
		}
	}

	sort.Strings(cmdFiles)

	failed := false
	for _, cmdFile := range cmdFiles {
		cmd := exec.Command("bash", cmdFile)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			failed = true
		}
	}

	if failed {
		ctx.Fatalf("checkapi failed")
	}
}
