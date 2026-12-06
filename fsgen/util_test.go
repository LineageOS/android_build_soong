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

	"android/soong/android"
	"github.com/google/blueprint/proptools"
)

type testRecoveryImgModule struct {
	android.ModuleBase
	moduleName  string
	screenWidth int64
}

func (m *testRecoveryImgModule) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	m.moduleName, m.screenWidth = getRecoveryBackgroundPicturesGeneratorModuleName(ctx)
}

func testRecoveryImgModuleFactory() android.Module {
	m := &testRecoveryImgModule{}
	android.InitAndroidModule(m)
	return m
}

func TestGetRecoveryBackgroundPicturesGeneratorModuleName(t *testing.T) {
	testCases := []struct {
		name                string
		modifyConfig        func(config android.Config)
		mockFs              android.MockFS
		expectedModuleName  string
		expectedScreenWidth int64
	}{
		{
			name: "RecoveryUiScreenWidth set",
			modifyConfig: func(config android.Config) {
				config.TestProductVariables.RecoveryUiScreenWidth = proptools.Int64Ptr(1200)
			},
			expectedModuleName:  "test_product_generated_background_recovery_images_image",
			expectedScreenWidth: 1190, // 1200 - 10
		},
		{
			name: "DPI xxxhdpi",
			modifyConfig: func(config android.Config) {
				config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.TargetScreenDensity = "xxxhdpi"
			},
			mockFs: android.MockFS{
				"bootable/recovery/res-xxxhdpi": nil,
			},
			expectedModuleName:  "test_product_generated_background_recovery_images_image",
			expectedScreenWidth: 1430, // 1440 - 10
		},
		{
			name: "DPI xxhdpi",
			modifyConfig: func(config android.Config) {
				config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.TargetScreenDensity = "xxhdpi"
			},
			mockFs: android.MockFS{
				"bootable/recovery/res-xxhdpi": nil,
			},
			expectedModuleName:  "test_product_generated_background_recovery_images_image",
			expectedScreenWidth: 1070, // 1080 - 10
		},
		{
			name: "DPI xhdpi (unsupported)",
			modifyConfig: func(config android.Config) {
				config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.TargetScreenDensity = "xhdpi"
			},
			mockFs: android.MockFS{
				"bootable/recovery/res-xhdpi": nil,
			},
			expectedModuleName:  "",
			expectedScreenWidth: -1,
		},
		{
			name: "Margin width set",
			modifyConfig: func(config android.Config) {
				config.TestProductVariables.RecoveryUiScreenWidth = proptools.Int64Ptr(1200)
				config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.PrivateRecoveryUiProperties = map[string]string{
					"margin_width": "50",
				}
			},
			expectedModuleName:  "test_product_generated_background_recovery_images_image",
			expectedScreenWidth: 1140, // 1200 - 10 - 50
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			preparers := []android.FixturePreparer{
				android.PrepareForTestWithAndroidBuildComponents,
				android.FixtureRegisterWithContext(func(ctx android.RegistrationContext) {
					ctx.RegisterModuleType("test_recovery_img", testRecoveryImgModuleFactory)
				}),
			}
			if tc.modifyConfig != nil {
				preparers = append(preparers, android.FixtureModifyConfig(tc.modifyConfig))
			}
			if tc.mockFs != nil {
				preparers = append(preparers, android.FixtureMergeMockFs(tc.mockFs))
			}

			result := android.GroupFixturePreparers(preparers...).RunTestWithBp(t, `
				test_recovery_img {
					name: "foo",
				}
			`)

			m := result.ModuleForTests(t, "foo", "").Module().(*testRecoveryImgModule)

			android.AssertStringEquals(t, "module name", tc.expectedModuleName, m.moduleName)
			android.AssertIntEquals(t, "screen width", int(tc.expectedScreenWidth), int(m.screenWidth))
		})
	}
}
