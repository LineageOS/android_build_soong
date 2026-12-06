// Copyright 2021 Google Inc. All rights reserved.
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

package python

import (
	"android/soong/android"
	"android/soong/cc"
)

var PrepareForTestWithPythonBuildComponents = android.GroupFixturePreparers(
	android.FixtureRegisterWithContext(registerPythonBinaryComponents),
	android.FixtureRegisterWithContext(registerPythonLibraryComponents),
	android.FixtureRegisterWithContext(registerPythonTestComponents),
)

// mockSharedLibraryModule is a lightweight mock shared library that provides
// cc.SharedLibraryInfoProvider without relying on cc compiler/linker
// toolchain.
type mockSharedLibraryModule struct {
	android.ModuleBase
	outputPath android.WritablePath
}

func (m *mockSharedLibraryModule) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	ext := ".so"
	if ctx.Target().Os == android.Darwin {
		ext = ".dylib"
	}
	m.outputPath = android.PathForModuleOut(ctx, m.Name()+ext)

	ctx.Build(pctx, android.BuildParams{
		Rule:   android.TouchRule,
		Output: m.outputPath,
	})

	ctx.SetOutputFiles(android.Paths{m.outputPath}, "")

	android.SetProvider(ctx, cc.SharedLibraryInfoProvider, cc.SharedLibraryInfo{
		SharedLibrary: m.outputPath,
	})
}

func (m *mockSharedLibraryModule) OutputFiles(tag string) (android.Paths, error) {
	return android.Paths{m.outputPath}, nil
}

func mockSharedLibraryFactory() android.Module {
	m := &mockSharedLibraryModule{}
	android.InitAndroidArchModule(m, android.HostAndDeviceSupported, android.MultilibBoth)
	return m
}

// PrepareForTestWithPythonMocks registers mock module types and mock host tools
// commonly required by Python module unit tests to avoid C++ toolchain panics
// and satisfy transitive python packaging dependencies.
var PrepareForTestWithPythonMocks = android.GroupFixturePreparers(
	android.FixtureRegisterWithContext(func(ctx android.RegistrationContext) {
		ctx.RegisterModuleType("mock_shared_library", mockSharedLibraryFactory)
	}),
	android.PrepareForTestWithHostTools("py3-launcher", "aprotoc", "soong_zip"),
	android.FixtureAddTextFile("python_mocks/Android.bp", `
		mock_shared_library {
			name: "libsqlite",
			host_supported: true,
		}
		python_library_host {
			name: "py3-stdlib-prebuilt",
		}
	`),
)
