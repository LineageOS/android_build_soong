// Copyright 2025 Google Inc. All rights reserved.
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

import "github.com/google/blueprint"

//go:generate go run ../../blueprint/gobtools/codegen

// Providers of package filesystem
// @auto-generate: gob
type AndroidDeviceInfo struct {
	Main_device          bool
	Filesystems          []string
	Super_partition_name string
}

var AndroidDeviceInfoProvider = blueprint.NewProvider[AndroidDeviceInfo]()

// Providers of prebuilt_kernel_modules
// @auto-generate: gob
type PrebuiltKernelModulesComplianceMetadata struct {
	Srcs  []string
	Dests []string
}

var PrebuiltKernelModulesComplianceMetadataProvider = blueprint.NewProvider[PrebuiltKernelModulesComplianceMetadata]()
