// Copyright (C) 2026 The Android Open Source Project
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

package fsgen

import (
	"testing"
)

func TestGetFromModuleName(t *testing.T) {
	m := &moduleToInstallationProps{
		baseModuleNameToPropsMap: make(map[string][]installationProperties),
		moduleToPropsMap:         make(map[string]installationProperties),
	}

	// Setup mock data for a fully qualified module
	fqName := "//device/google/cuttlefish:my_module"
	prop := installationProperties{
		Namespace: "device/google/cuttlefish",
	}
	m.moduleToPropsMap[fqName] = prop

	// 1. Test resolving via Fully Qualified Name (The buggy path)
	name, resProp, ok := m.GetFromModuleName(fqName)
	if !ok {
		t.Fatalf("Expected GetFromModuleName to succeed for fully qualified name %s", fqName)
	}
	if name != fqName {
		t.Errorf("Expected resolved name to be %s, got %s", fqName, name)
	}
	if resProp.Namespace != prop.Namespace {
		t.Errorf("Expected resolved namespace to be %s, got %s", prop.Namespace, resProp.Namespace)
	}

	// Setup mock data for base name mapping
	baseName := "my_module"
	m.baseModuleNameToPropsMap[baseName] = []installationProperties{prop}

	// 2. Test resolving via Base Name (The standard path)
	name, resProp, ok = m.GetFromModuleName(baseName)
	if !ok {
		t.Fatalf("Expected GetFromModuleName to succeed for base name %s", baseName)
	}
	if name != fqName {
		t.Errorf("Expected resolved name to be %s, got %s", fqName, name)
	}
	if resProp.Namespace != prop.Namespace {
		t.Errorf("Expected resolved namespace to be %s, got %s", prop.Namespace, resProp.Namespace)
	}
}
