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

// Parses Android build.prop files across partitions to extract properties that influence
// dexopt behavior, handling no-overrides and variable expansion.
package dexopt_tools_lib

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"
)

var logger = log.Printf

var (
	importRegex = regexp.MustCompile(`^import\s+([^\s]+)(?:\s+(.*))?$`)
	propRegex   = regexp.MustCompile(`^(.*?)(\?)?=(.*)$`)
	varRegex    = regexp.MustCompile(`\$\{(.*?)\}`)
)

func loadProperties(fs Filesystem, bootconfig string) (map[string]string, error) {
	props := make(map[string]string)

	// Parse bootconfig string first to support resolving import statements with "ro.boot."
	// properties which may be set by "androidboot." bootconfig.
	for _, entry := range strings.Fields(bootconfig) {
		if !strings.HasPrefix(entry, "androidboot.") {
			continue
		}
		parts := strings.SplitN(entry, "=", 2)
		if len(parts) < 2 {
			continue
		}
		value := strings.Trim(parts[1], "\"\n\r\t ")
		roKey := "ro.boot." + strings.TrimPrefix(parts[0], "androidboot.")
		props[roKey] = value
	}

	configs := []struct {
		path     string
		required bool
	}{
		{"/system/build.prop", true},
		{"/system_ext/etc/build.prop", false},
		{"/vendor/default.prop", false},
		{"/vendor/build.prop", false},
		{"/odm/etc/build.prop", false},
		{"/product/etc/build.prop", false},
	}

	for _, c := range configs {
		if err := loadPropertiesFromFile(fs, DevicePath(c.path), "", props, c.required); err != nil {
			return nil, err
		}
	}

	initRoCpuAbilist(props)
	return props, nil
}

func loadPropertiesFromFile(fs Filesystem, devicePath DevicePath, keyFilter string, props map[string]string, required bool) error {
	exists, err := fs.Exists(devicePath)
	if err != nil {
		return err
	}
	if !exists {
		if required {
			return fmt.Errorf("required property file %q not found", devicePath)
		}
		return nil
	}

	hostPaths, err := fs.PullFiles([]DevicePath{devicePath})
	if err != nil {
		return err
	}
	hostPath := hostPaths[0]

	file, err := os.Open(hostPath.String())
	if err != nil {
		if !required && os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("failed to open %s: %w", hostPath, err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		if match := importRegex.FindStringSubmatch(line); match != nil {
			importPath := match[1]
			importFilter := ""
			if len(match) > 2 {
				importFilter = match[2]
			}

			resolvedPath, success := resolveImportPath(importPath, props)
			if !success {
				logger("Warning: skipping import %q due to resolution failure", importPath)
				continue
			}

			if err := loadPropertiesFromFile(fs, DevicePath(resolvedPath), importFilter, props, false); err != nil {
				return err
			}
			continue
		}

		if match := propRegex.FindStringSubmatch(line); match != nil {
			key := match[1]
			noOverwrite := match[2] == "?"
			value := match[3]

			if noOverwrite {
				if _, exists := props[key]; exists {
					continue
				}
			}

			if !checkFilter(key, keyFilter) {
				continue
			}
			props[key] = value
		} else {
			logger("Warning: malformed system property line %q in file %q", line, devicePath)
		}
	}
	return scanner.Err()
}

func resolveImportPath(importPath string, props map[string]string) (string, bool) {
	success := true
	resolved := varRegex.ReplaceAllStringFunc(importPath, func(match string) string {
		key := match[2 : len(match)-1]
		val, ok := props[key]
		if !ok {
			logger("Warning: missing property %q required to resolve import path %q", key, importPath)
			success = false
			return ""
		}
		return val
	})
	if !success || resolved == "" {
		return "", false
	}
	return resolved, true
}

func checkFilter(key string, keyFilter string) bool {
	if keyFilter == "" {
		return true
	}
	if strings.HasSuffix(keyFilter, "*") {
		return strings.HasPrefix(key, keyFilter[:len(keyFilter)-1])
	}
	return key == keyFilter
}

func initRoCpuAbilist(props map[string]string) {
	if _, exists := props["ro.product.cpu.abilist"]; exists {
		return
	}
	var abilist32, abilist64 string
	for _, source := range []string{"product", "odm", "vendor", "system"} {
		abilist32 = props[fmt.Sprintf("ro.%s.product.cpu.abilist32", source)]
		abilist64 = props[fmt.Sprintf("ro.%s.product.cpu.abilist64", source)]
		if abilist32 != "" || abilist64 != "" {
			break
		}
	}
	props["ro.product.cpu.abilist32"] = abilist32
	props["ro.product.cpu.abilist64"] = abilist64

	var abilist []string
	if abilist64 != "" {
		abilist = append(abilist, abilist64)
	}
	if abilist32 != "" {
		abilist = append(abilist, abilist32)
	}
	props["ro.product.cpu.abilist"] = strings.Join(abilist, ",")
}
