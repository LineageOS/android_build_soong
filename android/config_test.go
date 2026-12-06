// Copyright 2017 Google Inc. All rights reserved.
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
	"android/soong/shared"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func validateConfigAnnotations(configurable jsonConfigurable) (err error) {
	reflectType := reflect.TypeOf(configurable)
	reflectType = reflectType.Elem()
	for i := 0; i < reflectType.NumField(); i++ {
		field := reflectType.Field(i)
		jsonTag := field.Tag.Get("json")
		// Check for mistakes in the json tag
		if jsonTag != "" && !strings.HasPrefix(jsonTag, ",") {
			if !strings.Contains(jsonTag, ",") {
				// Probably an accidental rename, most likely "omitempty" instead of ",omitempty"
				return fmt.Errorf("Field %s.%s has tag %s which specifies to change its json field name to %q.\n"+
					"Did you mean to use an annotation of %q?\n"+
					"(Alternatively, to change the json name of the field, rename the field in source instead.)",
					reflectType.Name(), field.Name, field.Tag, jsonTag, ","+jsonTag)
			} else {
				// Although this rename was probably intentional,
				// a json annotation is still more confusing than renaming the source variable
				requestedName := strings.Split(jsonTag, ",")[0]
				return fmt.Errorf("Field %s.%s has tag %s which specifies to change its json field name to %q.\n"+
					"To change the json name of the field, rename the field in source instead.",
					reflectType.Name(), field.Name, field.Tag, requestedName)

			}
		}
	}
	return nil
}

type configType struct {
	PopulateMe *bool `json:"omitempty"`
}

func (c *configType) SetDefaultConfig() {
}

// tests that ValidateConfigAnnotation works
func TestValidateConfigAnnotations(t *testing.T) {
	config := configType{}
	err := validateConfigAnnotations(&config)
	expectedError := `Field configType.PopulateMe has tag json:"omitempty" which specifies to change its json field name to "omitempty".
Did you mean to use an annotation of ",omitempty"?
(Alternatively, to change the json name of the field, rename the field in source instead.)`
	if err.Error() != expectedError {
		t.Errorf("Incorrect error; expected:\n"+
			"%s\n"+
			"got:\n"+
			"%s",
			expectedError, err.Error())
	}
}

// run validateConfigAnnotations against each type that might have json annotations
func TestProductConfigAnnotations(t *testing.T) {
	err := validateConfigAnnotations(&ProductVariables{})
	if err != nil {
		t.Error(err.Error())
	}
}

func TestMissingVendorConfig(t *testing.T) {
	c := &config{}
	if c.VendorConfig("test").Bool("not_set") {
		t.Errorf("Expected false")
	}
}

func verifyProductVariableMarshaling(t *testing.T, v ProductVariables) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.variables")
	err := saveToConfigFile(&v, path)
	if err != nil {
		t.Errorf("Couldn't save default product config: %q", err)
	}

	var v2 ProductVariables
	err = loadFromConfigFile(&v2, path)
	if err != nil {
		t.Errorf("Couldn't load default product config: %q", err)
	}
}
func TestDefaultProductVariableMarshaling(t *testing.T) {
	v := ProductVariables{}
	v.SetDefaultConfig()
	verifyProductVariableMarshaling(t, v)
}

func TestBootJarsMarshaling(t *testing.T) {
	v := ProductVariables{}
	v.SetDefaultConfig()
	v.BootJars = ConfiguredJarList{
		apexes: []string{"apex"},
		jars:   []string{"jar"},
	}

	verifyProductVariableMarshaling(t, v)
}

func assertStringEquals(t *testing.T, expected, actual string) {
	t.Helper()
	if actual != expected {
		t.Errorf("expected %q found %q", expected, actual)
	}
}

func TestReleaseAconfigExtraReleaseConfigs(t *testing.T) {
	testCases := []struct {
		name     string
		flag     string
		expected []string
	}{
		{
			name:     "empty",
			flag:     "",
			expected: []string{},
		},
		{
			name:     "specified",
			flag:     "bar foo",
			expected: []string{"bar", "foo"},
		},
		{
			name:     "duplicates",
			flag:     "foo bar foo",
			expected: []string{"foo", "bar"},
		},
	}

	for _, tc := range testCases {
		fixture := GroupFixturePreparers(
			PrepareForTestWithBuildFlag("RELEASE_ACONFIG_EXTRA_RELEASE_CONFIGS", tc.flag),
		)
		actual := fixture.RunTest(t).Config.ReleaseAconfigExtraReleaseConfigs()
		AssertArrayString(t, tc.name, tc.expected, actual)
	}
}

func TestConfiguredJarList(t *testing.T) {
	list1 := CreateTestConfiguredJarList([]string{"apex1:jarA"})

	t.Run("create", func(t *testing.T) {
		assertStringEquals(t, "apex1:jarA", list1.String())
	})

	t.Run("create invalid - missing apex", func(t *testing.T) {
		defer func() {
			err := recover().(error)
			assertStringEquals(t, "malformed (apex, jar) pair: 'jarA', expected format: <apex>:<jar>", err.Error())
		}()
		CreateTestConfiguredJarList([]string{"jarA"})
	})

	t.Run("create invalid - empty apex", func(t *testing.T) {
		defer func() {
			err := recover().(error)
			assertStringEquals(t, "invalid apex '' in <apex>:<jar> pair ':jarA', expected format: <apex>:<jar>", err.Error())
		}()
		CreateTestConfiguredJarList([]string{":jarA"})
	})

	list2 := list1.Append("apex2", "jarB")
	t.Run("append", func(t *testing.T) {
		assertStringEquals(t, "apex1:jarA,apex2:jarB", list2.String())
	})

	t.Run("append does not modify", func(t *testing.T) {
		assertStringEquals(t, "apex1:jarA", list1.String())
	})

	// Make sure that two lists created by appending to the same list do not share storage.
	list3 := list1.Append("apex3", "jarC")
	t.Run("append does not share", func(t *testing.T) {
		assertStringEquals(t, "apex1:jarA,apex2:jarB", list2.String())
		assertStringEquals(t, "apex1:jarA,apex3:jarC", list3.String())
	})

	list4 := list3.RemoveList(list1)
	t.Run("remove", func(t *testing.T) {
		assertStringEquals(t, "apex3:jarC", list4.String())
	})

	t.Run("remove does not modify", func(t *testing.T) {
		assertStringEquals(t, "apex1:jarA,apex3:jarC", list3.String())
	})

	// Make sure that two lists created by removing from the same list do not share storage.
	list5 := list3.RemoveList(CreateTestConfiguredJarList([]string{"apex3:jarC"}))
	t.Run("remove", func(t *testing.T) {
		assertStringEquals(t, "apex3:jarC", list4.String())
		assertStringEquals(t, "apex1:jarA", list5.String())
	})
}

func (p partialCompileFlags) updateUseD8(value bool) partialCompileFlags {
	p.Use_d8 = value
	return p
}

func (p partialCompileFlags) updateDisableStubValidation(value bool) partialCompileFlags {
	p.Disable_stub_validation = value
	return p
}

func (p partialCompileFlags) updateEnableIncJavac(value bool) partialCompileFlags {
	p.Enable_inc_javac = value
	return p
}

func (p partialCompileFlags) updateEnableIncKotlin(value bool) partialCompileFlags {
	p.Enable_inc_kotlin = value
	return p
}

func (p partialCompileFlags) updateEnableIncD8(value bool) partialCompileFlags {
	p.Enable_inc_d8 = value
	return p
}

func (p partialCompileFlags) updateEnableIncKotlinJavaDep(value bool) partialCompileFlags {
	p.Enable_inc_kotlin_java_dep = value
	return p
}

func (p partialCompileFlags) updateEnableIncD8OutsidePlatform(value bool) partialCompileFlags {
	p.Enable_inc_d8_outside_platform = value
	return p
}

func isSubsetOf(subname, supername string, sub, super partialCompileFlags) bool {
	superVal := reflect.ValueOf(super)
	subVal := reflect.ValueOf(sub)
	// If the are not structs of the same type, it is not a subset.
	if subVal.Kind() != reflect.Struct || superVal.Kind() != reflect.Struct || subVal.Type() != superVal.Type() {
		return false
	}
	// All True bool fields in sub must be True in super.
	for i := 0; i < subVal.NumField(); i++ {
		field := subVal.Field(i)
		if field.Kind() == reflect.Bool && field.Bool() {
			if !superVal.Field(i).Bool() {
				return false
			}
		}
	}
	return true
}

func TestPartialCompile(t *testing.T) {
	mockConfig := func(value string) *config {
		// TestConfig("out", nil, "", nil)
		c := &config{
			env: shared.EnvFileData{
				IsTest: true,
				Entries: map[string]string{
					"SOONG_PARTIAL_COMPILE": value,
				},
			},
		}
		return c
	}
	tests := []struct {
		value      string
		isEngBuild bool
		expected   partialCompileFlags
	}{
		{"", true, falsePartialCompileFlags},
		{"default", true, defaultPartialCompileFlags},
		{"default", false, falsePartialCompileFlags},
		{"false", true, falsePartialCompileFlags},
		{"true", true, truePartialCompileFlags},
		{"true", false, falsePartialCompileFlags},
		{"all", true, allPartialCompileFlags},

		// This verifies both use_d8 and the processing order.
		{"true,use_d8", true, truePartialCompileFlags.updateUseD8(true)},
		{"true,-use_d8", true, truePartialCompileFlags.updateUseD8(false)},
		{"use_d8,false", true, falsePartialCompileFlags},
		{"false,+use_d8", true, falsePartialCompileFlags.updateUseD8(true)},

		// disable_stub_validation can be specified with any of 3 options.
		{"false,-stub_validation", true, falsePartialCompileFlags.updateDisableStubValidation(true)},
		{"false,-enable_stub_validation", true, falsePartialCompileFlags.updateDisableStubValidation(true)},
		{"false,+disable_stub_validation", true, falsePartialCompileFlags.updateDisableStubValidation(true)},
		{"false,+stub_validation", true, falsePartialCompileFlags.updateDisableStubValidation(false)},
		{"false,+enable_stub_validation", true, falsePartialCompileFlags.updateDisableStubValidation(false)},
		{"false,-disable_stub_validation", true, falsePartialCompileFlags.updateDisableStubValidation(false)},

		// enable_inc_javac can be specified with any of 3 options.
		{"false,-inc_javac", true, falsePartialCompileFlags.updateEnableIncJavac(false)},
		{"false,-enable_inc_javac", true, falsePartialCompileFlags.updateEnableIncJavac(false)},
		{"false,+disable_inc_javac", true, falsePartialCompileFlags.updateEnableIncJavac(false)},
		{"false,+inc_javac", true, falsePartialCompileFlags.updateEnableIncJavac(true)},
		{"false,+enable_inc_javac", true, falsePartialCompileFlags.updateEnableIncJavac(true)},
		{"false,-disable_inc_javac", true, falsePartialCompileFlags.updateEnableIncJavac(true)},

		// enable_inc_kotlin can be specified with any of 3 options.
		{"false,-inc_kotlin", true, falsePartialCompileFlags.updateEnableIncKotlin(false)},
		{"false,-enable_inc_kotlin", true, falsePartialCompileFlags.updateEnableIncKotlin(false)},
		{"false,+disable_inc_kotlin", true, falsePartialCompileFlags.updateEnableIncKotlin(false)},
		{"false,+inc_kotlin", true, falsePartialCompileFlags.updateEnableIncKotlin(true)},
		{"false,+enable_inc_kotlin", true, falsePartialCompileFlags.updateEnableIncKotlin(true)},
		{"false,-disable_inc_kotlin", true, falsePartialCompileFlags.updateEnableIncKotlin(true)},

		// enable_inc_d8 can be specified with any of 3 options.
		{"false,-inc_d8", true, falsePartialCompileFlags.updateEnableIncD8(false)},
		{"false,-enable_inc_d8", true, falsePartialCompileFlags.updateEnableIncD8(false)},
		{"false,+disable_inc_d8", true, falsePartialCompileFlags.updateEnableIncD8(false)},
		{"false,+inc_d8", true, falsePartialCompileFlags.updateEnableIncD8(true)},
		{"false,+enable_inc_d8", true, falsePartialCompileFlags.updateEnableIncD8(true)},
		{"false,-disable_inc_d8", true, falsePartialCompileFlags.updateEnableIncD8(true)},

		// enable_inc_kotlin_java_dep can be specified with any of 3 options.
		{"false,-inc_kotlin_java_dep", true, falsePartialCompileFlags.updateEnableIncKotlinJavaDep(false)},
		{"false,-enable_inc_kotlin_java_dep", true, falsePartialCompileFlags.updateEnableIncKotlinJavaDep(false)},
		{"false,+disable_inc_kotlin_java_dep", true, falsePartialCompileFlags.updateEnableIncKotlinJavaDep(false)},
		{"false,+inc_kotlin_java_dep", true, falsePartialCompileFlags.updateEnableIncKotlinJavaDep(true)},
		{"false,+enable_inc_kotlin_java_dep", true, falsePartialCompileFlags.updateEnableIncKotlinJavaDep(true)},
		{"false,-disable_inc_kotlin_java_dep", true, falsePartialCompileFlags.updateEnableIncKotlinJavaDep(true)},

		// enable_inc_d8_outside_platform can be specified with any of 3 options.
		{"false,-inc_d8_outside_platform", true, falsePartialCompileFlags.updateEnableIncD8OutsidePlatform(false)},
		{"false,-enable_inc_d8_outside_platform", true, falsePartialCompileFlags.updateEnableIncD8OutsidePlatform(false)},
		{"false,+disable_inc_d8_outside_platform", true, falsePartialCompileFlags.updateEnableIncD8OutsidePlatform(false)},
		{"false,+inc_d8_outside_platform", true, falsePartialCompileFlags.updateEnableIncD8OutsidePlatform(true)},
		{"false,+enable_inc_d8_outside_platform", true, falsePartialCompileFlags.updateEnableIncD8OutsidePlatform(true)},
		{"false,-disable_inc_d8_outside_platform", true, falsePartialCompileFlags.updateEnableIncD8OutsidePlatform(true)},
	}

	for _, test := range tests {
		t.Run(test.value, func(t *testing.T) {
			config := mockConfig(test.value)
			flags, _ := config.parsePartialCompileFlags(test.isEngBuild)
			if flags != test.expected {
				t.Errorf("expected %v found %v", test.expected, flags)
			}
		})
	}

	subset_tests := []struct {
		subname   string
		supername string
		sub       partialCompileFlags
		super     partialCompileFlags
		expected  bool
	}{
		{"true", "all", truePartialCompileFlags, allPartialCompileFlags, true},
		{"false", "true", falsePartialCompileFlags, truePartialCompileFlags, true},
		{"default", "true", defaultPartialCompileFlags, truePartialCompileFlags, true},
		{"true", "false", truePartialCompileFlags, falsePartialCompileFlags, false},
		{"false", "empty", falsePartialCompileFlags, partialCompileFlags{}, true},
	}

	for _, test := range subset_tests {
		t.Run(fmt.Sprintf("%s-is-subset-of-%s", test.subname, test.supername), func(t *testing.T) {
			actual := isSubsetOf(test.subname, test.supername, test.sub, test.super)
			if actual != test.expected {
				t.Errorf("%s is a subset of %s? expected %v found %v", test.subname, test.supername, test.expected, actual)
			}
		})
	}
}

type configTestProperties struct {
	Use_generic_config *bool
}

type configTestModule struct {
	ModuleBase
	properties configTestProperties
}

func (d *configTestModule) GenerateAndroidBuildActions(ctx ModuleContext) {
	if ctx.ModuleName() == "foo" {
		if ctx.Module().UseGenericConfig() {
			ctx.ModuleErrorf("must not use generic config")
		}
	} else if ctx.ModuleName() == "bar" {
		if !ctx.Module().UseGenericConfig() {
			ctx.ModuleErrorf("must use generic config")
		}
	}

	if !ctx.Module().UseGenericConfig() {
		if ctx.Config().DeviceName() == "generic" {
			ctx.ModuleErrorf("Device name for this module must not be \"generic\"\n")
		}
	}
}

func configTestModuleFactory() Module {
	module := &configTestModule{}
	module.AddProperties(&module.properties)
	InitAndroidModule(module)
	return module
}

var prepareForConfigTest = GroupFixturePreparers(
	FixtureRegisterWithContext(func(ctx RegistrationContext) {
		ctx.RegisterModuleType("test", configTestModuleFactory)
	}),
)

func TestGenericConfig(t *testing.T) {
	bp := `
		test {
			name: "foo",
			vendor: true,
		}

		test {
			name: "bar",
		}
	`

	result := GroupFixturePreparers(
		prepareForConfigTest,
		FixtureWithRootAndroidBp(bp),
	).RunTest(t)

	foo := result.Module("foo", "").(*configTestModule)
	bar := result.Module("bar", "").(*configTestModule)

	AssertBoolEquals(t, "Do not use generic config", false, foo.UseGenericConfig())
	AssertBoolEquals(t, "Use generic config", true, bar.UseGenericConfig())
}
