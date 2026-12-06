// Copyright 2020 Google Inc. All rights reserved.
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

package android

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func InitSandbox(topDir string) {
	absSrcDir = topDir
}

// DO NOT USE THIS FUNCTION IN NEW CODE.
// Deprecated: This function will be removed as soon as the existing use cases that use it have been
// replaced.
func AbsSrcDirForExistingUseCases() string {
	_, file, _, ok := runtime.Caller(1)
	if !ok {
		panic("Could not determine caller of AbsSrcDirForExistingUseCases()")
	}
	if !strings.HasPrefix(file, "build/soong/cc/") {
		panic("No new usages of AbsSrcDirForExistingUseCases() are allowed.")
	}
	return absSrcDir
}

// Reads a file from the source tree, and adds a dependency on it
// so that analysis will rerun if the file changes.
// Prefer creating actions that process files at execution time
// instead of using this.
func ReadFile(ctx PathContext, path string) ([]byte, error) {
	_, file, _, ok := runtime.Caller(1)
	if !ok {
		return nil, fmt.Errorf("Could not determine caller of ReadFile")
	}
	if !strings.HasPrefix(file, "build/soong/") {
		return nil, fmt.Errorf("ReadFile is only allowed to be called by code in build/soong/")
	}
	ctx.AddNinjaFileDeps(path)
	f, err := ctx.Config().fs.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	return b, nil
}

// Writes a file to the output directory with the given contents.
// Prefer using android.WriteFileRule instead.
func WriteFile(ctx PathContext, path string, contents []byte) error {
	_, file, _, ok := runtime.Caller(1)
	if !ok {
		return fmt.Errorf("Could not determine caller of WriteFile")
	}
	// If you run the tests via `go test`, -trimpath won't be used, so the file will be
	// an absolute path, which is harder to determine if it's in build/soong, so skip the
	// check for unit tests.
	if !strings.HasPrefix(file, "build/soong/") && !ctx.Config().RunningInsideUnitTest() {
		return fmt.Errorf("WriteFile is only allowed to be called by code in build/soong/, got: %s", file)
	}
	path = filepath.Clean(path)
	outDir := ctx.Config().OutDir()
	if !strings.HasSuffix(outDir, "/") {
		outDir = outDir + "/"
	}
	if !strings.HasPrefix(path, outDir) {
		return fmt.Errorf("WriteFile is only allowed to write to the output directory.")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(absSrcDir, path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, contents, 0666)
}
