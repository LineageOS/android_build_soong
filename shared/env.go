// Copyright 2015 Google Inc. All rights reserved.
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

// Implements the environment JSON file handling for serializing the
// environment variables that were used in soong_build so that soong_ui can
// check whether they have changed
package shared

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
)

type EnvFileData struct {
	IsTest  bool              `json:"-"`
	Allowed []string          `json:"allowed,omitempty"`
	Entries map[string]string `json:"entries,omitempty"`
}

func (e *EnvFileData) JSON() ([]byte, error) {
	data, err := json.MarshalIndent(e, "", "    ")
	if err != nil {
		return nil, err
	}

	data = append(data, '\n')

	return data, nil
}

// Common environment variables that the build system must not use.
var DeniedEnv = regexp.MustCompile(
	"^(?:(?:" + strings.Join([]string{
		"ANDROID_BUILD_TOP",
		"BASH_FUNC_.*",
		"DISPLAY",
		"EDITOR",
		"GIT_EDITOR",
		"HOME",
		"LANG",
		"PATH",
		"PWD",
		"PYTHONDONTWRITEBYTECODE",
		"PYTHONPATH",
		"SHELL",
		"TOP",
		"USER",
		"USERNAME",
		"XDG_.*",
	}, ")|(?:") + "))$",
)

// Reads and deserializes a Soong environment file located at the given file
// path to determine its staleness. If any environment variable values have
// changed, it prints and returns changed environment variable values and
// returns true.
// Failing to read or parse the file also causes it to return true.
func StaleEnvFile(filepath string, getenv func(string) string) (isStale bool,
	changedEnvironmentVariable []string, changedDetailed []string, err error) {

	contents, err := EnvFromFile(filepath)
	if err != nil {
		return true, nil, nil, err
	}

	var changed []string
	for key, old := range contents.Entries {
		cur := getenv(key)
		if old != cur {
			changed = append(changed, fmt.Sprintf("%s (%q -> %q)", key, old, cur))
			changedEnvironmentVariable = append(changedEnvironmentVariable, key)
		}
	}

	sort.Strings(changed)
	sort.Strings(changedEnvironmentVariable)

	if len(changed) > 0 {
		fmt.Printf("environment variables changed value:\n")
		for _, s := range changed {
			fmt.Printf("   %s\n", s)
		}
		return true, changedEnvironmentVariable, changed, nil
	}

	return false, nil, nil, nil
}

// Deserializes an EnvFileData from a json file.
func EnvFromFile(envFile string) (EnvFileData, error) {
	data, err := os.ReadFile(envFile)
	if err != nil {
		return EnvFileData{}, err
	}

	var contents EnvFileData
	err = json.Unmarshal(data, &contents)
	if err != nil {
		return EnvFileData{}, err
	}

	return contents, nil
}
