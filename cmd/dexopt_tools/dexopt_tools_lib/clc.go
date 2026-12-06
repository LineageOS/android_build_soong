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

package dexopt_tools_lib

import (
	"fmt"
	"strings"
)

// EncodeClc constructs the full Class Loader Context string and returns it along with
// the list of host paths of all shared libraries in the dependency tree.
func EncodeClc(context *Context, classpath []DevicePath, deps []string, onHost bool) (clcStr string, filePaths []string, err error) {
	encodedLibs, filePaths, err := EncodeSharedLibraries(context, deps, onHost)
	if err != nil {
		return "", nil, err
	}
	var stringClasspath []string
	for _, p := range classpath {
		stringClasspath = append(stringClasspath, p.String())
	}
	return fmt.Sprintf("PCL[%s]%s", strings.Join(stringClasspath, ":"), encodedLibs), filePaths, nil
}

// EncodeSharedLibraries recursively constructs the Class Loader Context (CLC) string
// in the "PCL[lib1:lib2]{dep1#dep2}" format expected by ART, and returns the list
// of host paths of all shared libraries in the dependency tree.
// This is necessary because ART requires a full tree of dependencies to correctly
// validate class loader isolation at runtime.
func EncodeSharedLibraries(context *Context, deps []string, onHost bool) (clcStr string, filePaths []string, err error) {
	var encodedLibs []string
	for _, name := range deps {

		lib := context.GetSharedLibrary(name)
		if lib == nil {
			return "", nil, fmt.Errorf("shared library %q not found in context", name)
		}

		path := lib.Path.String()
		hostPath := context.GetFileOnHost(lib.Path).String()
		if onHost {
			path = hostPath
		}
		filePaths = append(filePaths, hostPath)

		if _, err := context.Fs.PullFiles([]DevicePath{lib.Path}); err != nil {
			return "", nil, fmt.Errorf("failed to pull shared library %q jar %q: %w", name, lib.Path, err)
		}

		encoded, subFiles, err := EncodeClc(context, []DevicePath{DevicePath(path)}, lib.Deps, onHost)
		if err != nil {
			return "", nil, err
		}
		encodedLibs = append(encodedLibs, encoded)
		filePaths = append(filePaths, subFiles...)
	}

	if len(encodedLibs) == 0 {
		return "", filePaths, nil
	}

	return fmt.Sprintf("{%s}", strings.Join(encodedLibs, "#")), filePaths, nil
}
