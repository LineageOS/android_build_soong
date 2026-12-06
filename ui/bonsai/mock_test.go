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

import (
	"fmt"
)

type mockConfig struct {
	outDir           string
	testMappingFiles []string
	dist             bool
	logsDir          string
}

func (m *mockConfig) OutDir() string            { return m.outDir }
func (m *mockConfig) Dist() bool                 { return m.dist }
func (m *mockConfig) LogsDir() string            { return m.logsDir }
func (m *mockConfig) TestMappingFiles() []string { return m.testMappingFiles }

type mockContext struct {
	logged []string
}

func (m *mockContext) Verbosef(format string, args ...interface{}) {
	m.logged = append(m.logged, fmt.Sprintf(format, args...))
}

func (m *mockContext) Fatalf(format string, args ...interface{}) {
	msg := fmt.Sprintf(format, args...)
	m.logged = append(m.logged, msg)
	panic(msg)
}
