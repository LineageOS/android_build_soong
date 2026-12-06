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

package bonsai

const (
	BonsaiSentinelDisabled = "#DISABLED\n"
	BonsaiSentinelDenylist = "#MODE:DENYLIST\n"
)

type BonsaiRunMode int

const (
	BonsaiDisabled BonsaiRunMode = iota
	BonsaiDryRun
	BonsaiEnabled
)

type Config interface {
	OutDir() string
	Dist() bool
	LogsDir() string
	TestMappingFiles() []string
}

type Context interface {
	Verbosef(format string, args ...interface{})
	Fatalf(format string, args ...interface{})
}

type BonsaiDebugSummary struct {
	Active            bool     `json:"active"`
	DisabledReason    string   `json:"disabled_reason,omitempty"`
	ChangedFiles      []string `json:"changed_files,omitempty"`
	TestMappingsFound []string `json:"test_mappings_found,omitempty"`
	TestMappingGroups []string `json:"test_mapping_groups,omitempty"`
	AllowlistedTests  []string `json:"allowlisted_tests,omitempty"`
	IncludedFilters   []string `json:"included_filters,omitempty"`
	ExcludedFilters   []string `json:"excluded_filters,omitempty"`
}
