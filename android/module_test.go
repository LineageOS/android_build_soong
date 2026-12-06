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

package android

import (
	"fmt"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/google/blueprint/proptools"
)

func TestSrcIsModule(t *testing.T) {
	type args struct {
		s string
	}
	tests := []struct {
		name       string
		args       args
		wantModule string
	}{
		{
			name: "file",
			args: args{
				s: "foo",
			},
			wantModule: "",
		},
		{
			name: "module",
			args: args{
				s: ":foo",
			},
			wantModule: "foo",
		},
		{
			name: "tag",
			args: args{
				s: ":foo{.bar}",
			},
			wantModule: "foo{.bar}",
		},
		{
			name: "extra colon",
			args: args{
				s: ":foo:bar",
			},
			wantModule: "foo:bar",
		},
		{
			name: "fully qualified",
			args: args{
				s: "//foo:bar",
			},
			wantModule: "//foo:bar",
		},
		{
			name: "fully qualified with tag",
			args: args{
				s: "//foo:bar{.tag}",
			},
			wantModule: "//foo:bar{.tag}",
		},
		{
			name: "invalid unqualified name",
			args: args{
				s: ":foo/bar",
			},
			wantModule: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if gotModule := SrcIsModule(tt.args.s); gotModule != tt.wantModule {
				t.Errorf("SrcIsModule() = %v, want %v", gotModule, tt.wantModule)
			}
		})
	}
}

func TestSrcIsModuleWithTag(t *testing.T) {
	type args struct {
		s string
	}
	tests := []struct {
		name       string
		args       args
		wantModule string
		wantTag    string
	}{
		{
			name: "file",
			args: args{
				s: "foo",
			},
			wantModule: "",
			wantTag:    "",
		},
		{
			name: "module",
			args: args{
				s: ":foo",
			},
			wantModule: "foo",
			wantTag:    "",
		},
		{
			name: "tag",
			args: args{
				s: ":foo{.bar}",
			},
			wantModule: "foo",
			wantTag:    ".bar",
		},
		{
			name: "empty tag",
			args: args{
				s: ":foo{}",
			},
			wantModule: "foo",
			wantTag:    "",
		},
		{
			name: "extra colon",
			args: args{
				s: ":foo:bar",
			},
			wantModule: "foo:bar",
		},
		{
			name: "invalid tag",
			args: args{
				s: ":foo{.bar",
			},
			wantModule: "foo{.bar",
		},
		{
			name: "invalid tag 2",
			args: args{
				s: ":foo.bar}",
			},
			wantModule: "foo.bar}",
		},
		{
			name: "fully qualified",
			args: args{
				s: "//foo:bar",
			},
			wantModule: "//foo:bar",
		},
		{
			name: "fully qualified with tag",
			args: args{
				s: "//foo:bar{.tag}",
			},
			wantModule: "//foo:bar",
			wantTag:    ".tag",
		},
		{
			name: "invalid unqualified name",
			args: args{
				s: ":foo/bar",
			},
			wantModule: "",
		},
		{
			name: "invalid unqualified name with tag",
			args: args{
				s: ":foo/bar{.tag}",
			},
			wantModule: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotModule, gotTag := SrcIsModuleWithTag(tt.args.s)
			if gotModule != tt.wantModule {
				t.Errorf("SrcIsModuleWithTag() gotModule = %v, want %v", gotModule, tt.wantModule)
			}
			if gotTag != tt.wantTag {
				t.Errorf("SrcIsModuleWithTag() gotTag = %v, want %v", gotTag, tt.wantTag)
			}
		})
	}
}

type depsModule struct {
	ModuleBase
	props struct {
		Deps []string
	}
}

func (m *depsModule) GenerateAndroidBuildActions(ctx ModuleContext) {
	outputFile := PathForModuleOut(ctx, ctx.ModuleName())
	ctx.Build(pctx, BuildParams{
		Rule:   TouchRule,
		Output: outputFile,
	})
	installFile := ctx.InstallFile(PathForModuleInstall(ctx), ctx.ModuleName(), outputFile)
	ctx.InstallSymlink(PathForModuleInstall(ctx, "symlinks"), ctx.ModuleName(), installFile)
}

func (m *depsModule) DepsMutator(ctx BottomUpMutatorContext) {
	ctx.AddDependency(ctx.Module(), installDepTag{}, m.props.Deps...)
}

func depsModuleFactory() Module {
	m := &depsModule{}
	m.AddProperties(&m.props)
	InitAndroidArchModule(m, HostAndDeviceDefault, MultilibCommon)
	return m
}

var prepareForModuleTests = FixtureRegisterWithContext(func(ctx RegistrationContext) {
	ctx.RegisterModuleType("deps", depsModuleFactory)
})

func TestErrorDependsOnDisabledModule(t *testing.T) {
	bp := `
		deps {
			name: "foo",
			deps: ["bar"],
		}
		deps {
			name: "bar",
			enabled: false,
		}
	`

	prepareForModuleTests.
		ExtendWithErrorHandler(FixtureExpectsAtLeastOneErrorMatchingPattern(`module "foo": depends on disabled module "bar"`)).
		RunTestWithBp(t, bp)
}

func TestDistErrorChecking(t *testing.T) {
	bp := `
		deps {
			name: "foo",
      dist: {
        dest: "../invalid-dest",
        dir: "../invalid-dir",
        suffix: "invalid/suffix",
      },
      dists: [
        {
          dest: "../invalid-dest0",
          dir: "../invalid-dir0",
          suffix: "invalid/suffix0",
        },
        {
          dest: "../invalid-dest1",
          dir: "../invalid-dir1",
          suffix: "invalid/suffix1",
        },
      ],
 		}
	`

	expectedErrs := []string{
		"\\QAndroid.bp:5:13: module \"foo\": dist.dest: Path is outside directory: ../invalid-dest\\E",
		"\\QAndroid.bp:6:12: module \"foo\": dist.dir: Path is outside directory: ../invalid-dir\\E",
		"\\QAndroid.bp:7:15: module \"foo\": dist.suffix: Suffix may not contain a '/' character.\\E",
		"\\QAndroid.bp:11:15: module \"foo\": dists[0].dest: Path is outside directory: ../invalid-dest0\\E",
		"\\QAndroid.bp:12:14: module \"foo\": dists[0].dir: Path is outside directory: ../invalid-dir0\\E",
		"\\QAndroid.bp:13:17: module \"foo\": dists[0].suffix: Suffix may not contain a '/' character.\\E",
		"\\QAndroid.bp:16:15: module \"foo\": dists[1].dest: Path is outside directory: ../invalid-dest1\\E",
		"\\QAndroid.bp:17:14: module \"foo\": dists[1].dir: Path is outside directory: ../invalid-dir1\\E",
		"\\QAndroid.bp:18:17: module \"foo\": dists[1].suffix: Suffix may not contain a '/' character.\\E",
	}

	prepareForModuleTests.
		ExtendWithErrorHandler(FixtureExpectsAllErrorsToMatchAPattern(expectedErrs)).
		RunTestWithBp(t, bp)
}

func TestInstall(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("requires linux")
	}
	bp := `
		deps {
			name: "foo",
			deps: ["bar"],
		}

		deps {
			name: "bar",
			deps: ["baz", "qux"],
		}

		deps {
			name: "baz",
			deps: ["qux"],
		}

		deps {
			name: "qux",
		}
	`

	result := GroupFixturePreparers(
		prepareForModuleTests,
		PrepareForTestWithArchMutator,
	).RunTestWithBp(t, bp)

	module := func(name string, host bool) TestingModule {
		variant := "android_common"
		if host {
			variant = result.Config.BuildOSCommonTarget.String()
		}
		return result.ModuleForTests(t, name, variant)
	}

	outputRule := func(name string) TestingBuildParams { return module(name, false).Output(name) }

	installRule := func(name string) TestingBuildParams {
		return module(name, false).Output(filepath.Join("out/target/product/test_device/system", name))
	}

	symlinkRule := func(name string) TestingBuildParams {
		return module(name, false).Output(filepath.Join("out/target/product/test_device/system/symlinks", name))
	}

	hostOutputRule := func(name string) TestingBuildParams { return module(name, true).Output(name) }

	hostInstallRule := func(name string) TestingBuildParams {
		return module(name, true).Output(filepath.Join("out/host/linux-x86", name))
	}

	hostSymlinkRule := func(name string) TestingBuildParams {
		return module(name, true).Output(filepath.Join("out/host/linux-x86/symlinks", name))
	}

	assertInputs := func(params TestingBuildParams, inputs ...Path) {
		t.Helper()
		AssertArrayString(t, "expected inputs", Paths(inputs).Strings(),
			append(PathsIfNonNil(params.Input), params.Inputs...).Strings())
	}

	assertImplicits := func(params TestingBuildParams, implicits ...Path) {
		t.Helper()
		AssertArrayString(t, "expected implicit dependencies", Paths(implicits).Strings(),
			append(PathsIfNonNil(params.Implicit), params.Implicits...).Strings())
	}

	assertOrderOnlys := func(params TestingBuildParams, orderonlys ...Path) {
		t.Helper()
		AssertArrayString(t, "expected orderonly dependencies", Paths(orderonlys).Strings(),
			params.OrderOnly.Strings())
	}

	// Check host install rule dependencies
	assertInputs(hostInstallRule("foo"), hostOutputRule("foo").Output)
	assertImplicits(hostInstallRule("foo"),
		hostInstallRule("bar").Output,
		hostSymlinkRule("bar").Output,
		hostInstallRule("baz").Output,
		hostSymlinkRule("baz").Output,
		hostInstallRule("qux").Output,
		hostSymlinkRule("qux").Output,
	)
	assertOrderOnlys(hostInstallRule("foo"))

	// Check host symlink rule dependencies.  Host symlinks must use a normal dependency, not an
	// order-only dependency, so that the tool gets updated when the symlink is depended on.
	assertInputs(hostSymlinkRule("foo"), hostInstallRule("foo").Output)
	assertImplicits(hostSymlinkRule("foo"))
	assertOrderOnlys(hostSymlinkRule("foo"))

	// Check device install rule dependencies
	assertInputs(installRule("foo"), outputRule("foo").Output)
	assertImplicits(installRule("foo"))
	assertOrderOnlys(installRule("foo"),
		installRule("bar").Output,
		symlinkRule("bar").Output,
		installRule("baz").Output,
		symlinkRule("baz").Output,
		installRule("qux").Output,
		symlinkRule("qux").Output,
	)

	// Check device symlink rule dependencies.  Device symlinks could use an order-only dependency,
	// but the current implementation uses a normal dependency.
	assertInputs(symlinkRule("foo"), installRule("foo").Output)
	assertImplicits(symlinkRule("foo"))
	assertOrderOnlys(symlinkRule("foo"))
}

func TestInstallKatiEnabled(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("requires linux")
	}
	bp := `
		deps {
			name: "foo",
			deps: ["bar"],
		}

		deps {
			name: "bar",
			deps: ["baz", "qux"],
		}

		deps {
			name: "baz",
			deps: ["qux"],
		}

		deps {
			name: "qux",
		}
	`

	result := GroupFixturePreparers(
		prepareForModuleTests,
		PrepareForTestWithArchMutator,
		FixtureModifyConfig(SetKatiEnabledForTests),
		PrepareForTestWithMakevars,
	).RunTestWithBp(t, bp)

	rules := result.InstallMakeRulesForTesting(t)

	module := func(name string, host bool) TestingModule {
		t.Helper()
		variant := "android_common"
		if host {
			variant = result.Config.BuildOSCommonTarget.String()
		}
		return result.ModuleForTests(t, name, variant)
	}

	outputRule := func(name string) TestingBuildParams { return module(name, false).Output(name) }

	ruleForOutput := func(output string) InstallMakeRule {
		for _, rule := range rules {
			if rule.Target == output {
				return rule
			}
		}
		t.Fatalf("no make install rule for %s", output)
		return InstallMakeRule{}
	}

	installRule := func(name string) InstallMakeRule {
		return ruleForOutput(filepath.Join("out/target/product/test_device/system", name))
	}

	symlinkRule := func(name string) InstallMakeRule {
		return ruleForOutput(filepath.Join("out/target/product/test_device/system/symlinks", name))
	}

	hostOutputRule := func(name string) TestingBuildParams { return module(name, true).Output(name) }

	hostInstallRule := func(name string) InstallMakeRule {
		return ruleForOutput(filepath.Join("out/host/linux-x86", name))
	}

	hostSymlinkRule := func(name string) InstallMakeRule {
		return ruleForOutput(filepath.Join("out/host/linux-x86/symlinks", name))
	}

	assertDeps := func(rule InstallMakeRule, deps ...string) {
		t.Helper()
		AssertArrayString(t, "expected inputs", deps, rule.Deps)
	}

	assertOrderOnlys := func(rule InstallMakeRule, orderonlys ...string) {
		t.Helper()
		AssertArrayString(t, "expected orderonly dependencies", orderonlys, rule.OrderOnlyDeps)
	}

	// Check host install rule dependencies
	assertDeps(hostInstallRule("foo"),
		hostOutputRule("foo").Output.String(),
		hostInstallRule("bar").Target,
		hostSymlinkRule("bar").Target,
		hostInstallRule("baz").Target,
		hostSymlinkRule("baz").Target,
		hostInstallRule("qux").Target,
		hostSymlinkRule("qux").Target,
	)
	assertOrderOnlys(hostInstallRule("foo"))

	// Check host symlink rule dependencies.  Host symlinks must use a normal dependency, not an
	// order-only dependency, so that the tool gets updated when the symlink is depended on.
	assertDeps(hostSymlinkRule("foo"), hostInstallRule("foo").Target)
	assertOrderOnlys(hostSymlinkRule("foo"))

	// Check device install rule dependencies
	assertDeps(installRule("foo"), outputRule("foo").Output.String())
	assertOrderOnlys(installRule("foo"),
		installRule("bar").Target,
		symlinkRule("bar").Target,
		installRule("baz").Target,
		symlinkRule("baz").Target,
		installRule("qux").Target,
		symlinkRule("qux").Target,
	)

	// Check device symlink rule dependencies.  Device symlinks could use an order-only dependency,
	// but the current implementation uses a normal dependency.
	assertDeps(symlinkRule("foo"), installRule("foo").Target)
	assertOrderOnlys(symlinkRule("foo"))
}

type PropsTestModuleEmbedded struct {
	Embedded_prop *string
}

type StructInSlice struct {
	G string
	H bool
	I []string
}

type propsTestModule struct {
	ModuleBase
	DefaultableModuleBase
	props struct {
		A string `android:"arch_variant"`
		B *bool
		C []string
	}
	otherProps struct {
		PropsTestModuleEmbedded

		D      *int64
		Nested struct {
			E *string
		}
		F *string `blueprint:"mutated"`

		Slice_of_struct []StructInSlice
	}
}

func propsTestModuleFactory() Module {
	module := &propsTestModule{}
	module.AddProperties(&module.props, &module.otherProps)
	InitAndroidArchModule(module, HostAndDeviceSupported, MultilibBoth)
	InitDefaultableModule(module)
	return module
}

type propsTestModuleDefaults struct {
	ModuleBase
	DefaultsModuleBase
}

func propsTestModuleDefaultsFactory() Module {
	defaults := &propsTestModuleDefaults{}
	module := propsTestModule{}
	defaults.AddProperties(&module.props, &module.otherProps)
	InitDefaultsModule(defaults)
	return defaults
}

func (p *propsTestModule) GenerateAndroidBuildActions(ctx ModuleContext) {
	str := "abc"
	p.otherProps.F = &str
}

func TestUsedProperties(t *testing.T) {
	testCases := []struct {
		desc          string
		bp            string
		expectedProps []propInfo
	}{
		{
			desc: "only name",
			bp: `test {
			name: "foo",
		}
	`,
			expectedProps: []propInfo{
				propInfo{Name: "Name", Type: "string", Value: "foo"},
			},
		},
		{
			desc: "some props",
			bp: `test {
			name: "foo",
			a: "abc",
			b: true,
			d: 123,
		}
	`,
			expectedProps: []propInfo{
				propInfo{Name: "A", Type: "string", Value: "abc"},
				propInfo{Name: "B", Type: "bool", Value: "true"},
				propInfo{Name: "D", Type: "int64", Value: "123"},
				propInfo{Name: "Name", Type: "string", Value: "foo"},
			},
		},
		{
			desc: "unused non-pointer prop",
			bp: `test {
			name: "foo",
			b: true,
			d: 123,
		}
	`,
			expectedProps: []propInfo{
				// for non-pointer cannot distinguish between unused and intentionally set to empty
				propInfo{Name: "A", Type: "string", Value: ""},
				propInfo{Name: "B", Type: "bool", Value: "true"},
				propInfo{Name: "D", Type: "int64", Value: "123"},
				propInfo{Name: "Name", Type: "string", Value: "foo"},
			},
		},
		{
			desc: "nested props",
			bp: `test {
			name: "foo",
			nested: {
				e: "abc",
			}
		}
	`,
			expectedProps: []propInfo{
				propInfo{Name: "Name", Type: "string", Value: "foo"},
				propInfo{Name: "Nested.E", Type: "string", Value: "abc"},
			},
		},
		{
			desc: "arch props",
			bp: `test {
			name: "foo",
			arch: {
				x86_64: {
					a: "abc",
				},
			}
		}
	`,
			expectedProps: []propInfo{
				propInfo{Name: "Arch.X86_64.A", Type: "string", Value: "abc"},
				propInfo{Name: "Name", Type: "string", Value: "foo"},
			},
		},
		{
			desc: "embedded props",
			bp: `test {
			name: "foo",
			embedded_prop: "a",
		}
	`,
			expectedProps: []propInfo{
				propInfo{Name: "Embedded_prop", Type: "string", Value: "a"},
				propInfo{Name: "Name", Type: "string", Value: "foo"},
			},
		},
		{
			desc: "struct slice",
			bp: `test {
			name: "foo",
			slice_of_struct: [
				{
					g: "abc",
					h: false,
					i: ["baz"],
				},
				{
					g: "def",
					h: true,
					i: [],
				},
			]
		}
	`,
			expectedProps: []propInfo{
				propInfo{Name: "Name", Type: "string", Value: "foo"},
				propInfo{Name: "Slice_of_struct", Type: "struct slice", Values: []string{
					`android.StructInSlice{G: abc, H: false, I: [baz]}`,
					`android.StructInSlice{G: def, H: true, I: []}`,
				}},
			},
		},
		{
			desc: "defaults",
			bp: `
test_defaults {
	name: "foo_defaults",
	a: "a",
	b: true,
	c: ["default_c"],
	embedded_prop:"a",
	arch: {
		x86_64: {
			a: "x86_64 a",
		},
	},
}
test {
	name: "foo",
	defaults: ["foo_defaults"],
	c: ["c"],
	nested: {
		e: "nested e",
	},
	target: {
		linux: {
			a: "a",
		},
	},
}
	`,
			expectedProps: []propInfo{
				propInfo{Name: "A", Type: "string", Value: "a"},
				propInfo{Name: "Arch.X86_64.A", Type: "string", Value: "x86_64 a"},
				propInfo{Name: "B", Type: "bool", Value: "true"},
				propInfo{Name: "C", Type: "string slice", Values: []string{"default_c", "c"}},
				propInfo{Name: "Defaults", Type: "string slice", Values: []string{"foo_defaults"}},
				propInfo{Name: "Embedded_prop", Type: "string", Value: "a"},
				propInfo{Name: "Name", Type: "string", Value: "foo"},
				propInfo{Name: "Nested.E", Type: "string", Value: "nested e"},
				propInfo{Name: "Target.Linux.A", Type: "string", Value: "a"},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			result := GroupFixturePreparers(
				PrepareForTestWithAllowMissingDependencies,
				PrepareForTestWithDefaults,
				FixtureRegisterWithContext(func(ctx RegistrationContext) {
					ctx.RegisterModuleType("test", propsTestModuleFactory)
					ctx.RegisterModuleType("test_defaults", propsTestModuleDefaultsFactory)
				}),
				FixtureWithRootAndroidBp(tc.bp),
			).RunTest(t)

			foo := result.ModuleForTests(t, "foo", "").Module().base()

			AssertDeepEquals(t, "foo ", tc.expectedProps, foo.propertiesWithValues())
		})
	}
}

func populateFieldsWithTestValues(v reflect.Value) {
	if !v.CanSet() {
		return
	}
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			elemType := v.Type().Elem()
			newVal := reflect.New(elemType)
			populateFieldsWithTestValues(newVal.Elem())
			v.Set(newVal)
		} else {
			populateFieldsWithTestValues(v.Elem())
		}
	case reflect.Slice:
		if v.IsNil() || v.Len() == 0 {
			elemType := v.Type().Elem()
			newElem := reflect.Zero(elemType)
			if elemType.Kind() == reflect.Pointer || elemType.Kind() == reflect.Slice || elemType.Kind() == reflect.Struct {
				newElemVal := reflect.New(elemType).Elem()
				populateFieldsWithTestValues(newElemVal)
				newElem = newElemVal
			} else if elemType.Kind() == reflect.String {
				newElem = reflect.ValueOf("test_str")
			}
			newSlice := reflect.MakeSlice(v.Type(), 1, 1)
			newSlice.Index(0).Set(newElem)
			v.Set(newSlice)
		} else {
			for i := 0; i < v.Len(); i++ {
				populateFieldsWithTestValues(v.Index(i))
			}
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).PkgPath == "" {
				populateFieldsWithTestValues(v.Field(i))
			}
		}
	}
}

func checkNoAliasedPointersOrSlices(prefix string, sVal, dVal reflect.Value) []string {
	var errs []string
	if sVal.Kind() != dVal.Kind() {
		return nil
	}
	switch dVal.Kind() {
	case reflect.Pointer:
		if !dVal.IsNil() && dVal.Pointer() == sVal.Pointer() {
			errs = append(errs, fmt.Sprintf("Field %s shares pointer address with src (aliased pointer)", prefix))
		}
		if !sVal.IsNil() && !dVal.IsNil() && sVal.Pointer() != dVal.Pointer() {
			errs = append(errs, checkNoAliasedPointersOrSlices(prefix, sVal.Elem(), dVal.Elem())...)
		}
	case reflect.Slice:
		if !dVal.IsNil() && !sVal.IsNil() && sVal.Len() > 0 && dVal.UnsafePointer() == sVal.UnsafePointer() {
			errs = append(errs, fmt.Sprintf("Field %s shares backing array pointer with src (aliased slice)", prefix))
		}
		if sVal.Len() != dVal.Len() {
			errs = append(errs, fmt.Sprintf("Field %s slice length mismatch: src len %d != dst len %d", prefix, sVal.Len(), dVal.Len()))
		}
		for i := 0; i < min(sVal.Len(), dVal.Len()); i++ {
			if sVal.Type().Elem().Kind() != reflect.Struct {
				errs = append(errs, checkNoAliasedPointersOrSlices(fmt.Sprintf("%s[%d]", prefix, i), sVal.Index(i), dVal.Index(i))...)
			}
		}
	case reflect.Struct:
		typ := dVal.Type()
		for i := 0; i < typ.NumField(); i++ {
			field := typ.Field(i)
			if field.PkgPath != "" {
				continue
			}
			fName := field.Name
			if prefix != "" {
				fName = prefix + "." + field.Name
			}
			errs = append(errs, checkNoAliasedPointersOrSlices(fName, sVal.Field(i), dVal.Field(i))...)
		}
	}
	return errs
}

func TestCommonPropertiesCopyFromCompleteness(t *testing.T) {
	src := commonProperties{
		HideFromMake:        true,
		SkipInstall:         true,
		DebugName:           "test_module",
		DebugNamespace:      "test_namespace",
		DebugMutators:       []string{"mutator1", "mutator2"},
		DebugVariations:     []string{"var1", "var2"},
		MissingDeps:         []string{"dep1"},
		CompileMultiTargets: []Target{{Os: Linux, Arch: Arch{ArchType: X86_64}}},
	}

	srcVal := reflect.ValueOf(&src).Elem()
	populateFieldsWithTestValues(srcVal)

	dst := commonProperties{}
	if !dst.CopyFrom(&src) {
		t.Fatalf("commonProperties.CopyFrom returned false")
	}

	dstVal := reflect.ValueOf(&dst).Elem()
	errs := checkNoAliasedPointersOrSlices("", srcVal, dstVal)
	for _, err := range errs {
		t.Error(err)
	}
}

func TestCheckNoAliasedPointersOrSlices(t *testing.T) {
	type testStruct struct {
		Slice []string
	}

	t.Run("equal_length_no_alias", func(t *testing.T) {
		s := testStruct{Slice: []string{"a", "b"}}
		d := testStruct{Slice: []string{"a", "b"}}
		errs := checkNoAliasedPointersOrSlices("test", reflect.ValueOf(s), reflect.ValueOf(d))
		if len(errs) > 0 {
			t.Errorf("expected pass, got errors: %v", errs)
		}
	})

	t.Run("aliased_slice", func(t *testing.T) {
		slice := []string{"a", "b"}
		s := testStruct{Slice: slice}
		d := testStruct{Slice: slice}
		errs := checkNoAliasedPointersOrSlices("test", reflect.ValueOf(s), reflect.ValueOf(d))
		if len(errs) == 0 {
			t.Errorf("expected failure due to aliased slice, but got no errors")
		}
	})

	t.Run("mismatched_length_dst_longer", func(t *testing.T) {
		s := testStruct{Slice: []string{"a"}}
		d := testStruct{Slice: []string{"a", "b"}}
		errs := checkNoAliasedPointersOrSlices("test", reflect.ValueOf(s), reflect.ValueOf(d))
		if len(errs) == 0 {
			t.Errorf("expected failure due to slice length mismatch, but got no errors")
		}
	})

	t.Run("mismatched_length_src_longer", func(t *testing.T) {
		s := testStruct{Slice: []string{"a", "b"}}
		d := testStruct{Slice: []string{"a"}}
		errs := checkNoAliasedPointersOrSlices("test", reflect.ValueOf(s), reflect.ValueOf(d))
		if len(errs) == 0 {
			t.Errorf("expected failure due to slice length mismatch, but got no errors")
		}
	})
}

func BenchmarkCommonProperties_Reflective(b *testing.B) {
	src := &commonProperties{
		HideFromMake:        true,
		SkipInstall:         true,
		DebugName:           "test_module",
		DebugNamespace:      "test_namespace",
		DebugMutators:       []string{"mutator1", "mutator2", "mutator3"},
		DebugVariations:     []string{"var1", "var2", "var3"},
		MissingDeps:         []string{"dep1", "dep2"},
		CompileMultiTargets: []Target{{Os: Linux, Arch: Arch{ArchType: X86_64}}},
	}
	dst := &commonProperties{}
	srcVal := reflect.ValueOf(src)
	dstVal := reflect.ValueOf(dst)

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		proptools.CopyProperties(dstVal, srcVal)
	}
}

func BenchmarkCommonProperties_PropertyCopier(b *testing.B) {
	src := &commonProperties{
		HideFromMake:        true,
		SkipInstall:         true,
		DebugName:           "test_module",
		DebugNamespace:      "test_namespace",
		DebugMutators:       []string{"mutator1", "mutator2", "mutator3"},
		DebugVariations:     []string{"var1", "var2", "var3"},
		MissingDeps:         []string{"dep1", "dep2"},
		CompileMultiTargets: []Target{{Os: Linux, Arch: Arch{ArchType: X86_64}}},
	}
	dst := &commonProperties{}

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		dst.CopyFrom(src)
	}
}

func TestSortedUniqueNamedPaths(t *testing.T) {
	type np struct {
		path, name string
	}
	makePaths := func(l []np) NamedPaths {
		result := make(NamedPaths, 0, len(l))
		for _, p := range l {
			result = append(result, NamedPath{PathForTesting(p.path), p.name})
		}
		return result
	}

	tests := []struct {
		name        string
		in          []np
		expectedOut []np
	}{
		{
			name:        "empty",
			in:          []np{},
			expectedOut: []np{},
		},
		{
			name: "all_same",
			in: []np{
				{"a.txt", "A"},
				{"a.txt", "A"},
				{"a.txt", "A"},
				{"a.txt", "A"},
				{"a.txt", "A"},
			},
			expectedOut: []np{
				{"a.txt", "A"},
			},
		},
		{
			name: "same_path_different_names",
			in: []np{
				{"a.txt", "C"},
				{"a.txt", "A"},
				{"a.txt", "D"},
				{"a.txt", "B"},
				{"a.txt", "E"},
			},
			expectedOut: []np{
				{"a.txt", "A"},
				{"a.txt", "B"},
				{"a.txt", "C"},
				{"a.txt", "D"},
				{"a.txt", "E"},
			},
		},
		{
			name: "different_paths_same_name",
			in: []np{
				{"b/b.txt", "A"},
				{"a/a.txt", "A"},
				{"a/txt", "A"},
				{"b", "A"},
				{"a/b/d", "A"},
			},
			expectedOut: []np{
				{"a/a.txt", "A"},
				{"a/b/d", "A"},
				{"a/txt", "A"},
				{"b/b.txt", "A"},
				{"b", "A"},
			},
		},
		{
			name: "all_different",
			in: []np{
				{"b/b.txt", "A"},
				{"a/a.txt", "B"},
				{"a/txt", "D"},
				{"b", "C"},
				{"a/b/d", "E"},
			},
			expectedOut: []np{
				{"a/a.txt", "B"},
				{"a/b/d", "E"},
				{"a/txt", "D"},
				{"b/b.txt", "A"},
				{"b", "C"},
			},
		},
		{
			name: "some_different",
			in: []np{
				{"b/b.txt", "A"},
				{"a/a.txt", "B"},
				{"a/txt", "D"},
				{"a/b/d", "E"},
				{"b", "C"},
				{"a/a.txt", "B"},
				{"a/b/d", "E"},
			},
			expectedOut: []np{
				{"a/a.txt", "B"},
				{"a/b/d", "E"},
				{"a/txt", "D"},
				{"b/b.txt", "A"},
				{"b", "C"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actual := SortedUniqueNamedPaths(makePaths(tt.in))
			expected := makePaths(tt.expectedOut)
			t.Logf("actual: %v", actual)
			t.Logf("expected: %v", expected)
			AssertDeepEquals(t, "SortedUniqueNamedPaths ", expected, actual)
		})
	}
}

func TestSetAndroidMkEntriesWithTestOptions(t *testing.T) {
	tests := []struct {
		name        string
		testOptions CommonTestOptions
		expected    map[string][]string
	}{
		{
			name:        "empty",
			testOptions: CommonTestOptions{},
			expected:    map[string][]string{},
		},
		{
			name: "is unit test",
			testOptions: CommonTestOptions{
				Unit_test: boolPtr(true),
			},
			expected: map[string][]string{
				"LOCAL_IS_UNIT_TEST": []string{"true"},
			},
		},
		{
			name: "is not unit test",
			testOptions: CommonTestOptions{
				Unit_test: boolPtr(false),
			},
			expected: map[string][]string{},
		},
		{
			name: "empty tag",
			testOptions: CommonTestOptions{
				Tags: []string{},
			},
			expected: map[string][]string{},
		},
		{
			name: "single tag",
			testOptions: CommonTestOptions{
				Tags: []string{"tag1"},
			},
			expected: map[string][]string{
				"LOCAL_TEST_OPTIONS_TAGS": []string{"tag1"},
			},
		},
		{
			name: "multiple tag",
			testOptions: CommonTestOptions{
				Tags: []string{"tag1", "tag2", "tag3"},
			},
			expected: map[string][]string{
				"LOCAL_TEST_OPTIONS_TAGS": []string{"tag1", "tag2", "tag3"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actualEntries := AndroidMkEntries{
				EntryMap: map[string][]string{},
			}
			tt.testOptions.SetAndroidMkEntries(&actualEntries)
			actual := actualEntries.EntryMap
			t.Logf("actual: %v", actual)
			t.Logf("expected: %v", tt.expected)
			AssertDeepEquals(t, "TestProcessCommonTestOptions ", tt.expected, actual)
		})
	}
}

type sourceProducerTestModule struct {
	ModuleBase
	props struct {
		// A represents the source file
		A string
	}
}

func sourceProducerTestModuleFactory() Module {
	module := &sourceProducerTestModule{}
	module.AddProperties(&module.props)
	InitAndroidModule(module)
	return module
}

func (s sourceProducerTestModule) GenerateAndroidBuildActions(ModuleContext) {}

func (s sourceProducerTestModule) Srcs() Paths { return PathsForTesting(s.props.A) }

type outputFilesTestModule struct {
	ModuleBase
	props struct {
		// A represents the tag
		A string
		// B represents the output file for tag A
		B string
	}
}

func outputFilesTestModuleFactory() Module {
	module := &outputFilesTestModule{}
	module.AddProperties(&module.props)
	InitAndroidModule(module)
	return module
}

func (o outputFilesTestModule) GenerateAndroidBuildActions(ctx ModuleContext) {
	if o.props.A != "" || o.props.B != "" {
		ctx.SetOutputFiles(PathsForTesting(o.props.B), o.props.A)
	}
	// This is to simulate the case that some module uses an object to set its
	// OutputFilesProvider, but the object itself is empty.
	ctx.SetOutputFiles(Paths{}, "missing")
}

type pathContextAddMissingDependenciesWrapper struct {
	PathContext
	OtherModuleProviderContext
	module      Module
	missingDeps []string
}

func (p *pathContextAddMissingDependenciesWrapper) AddMissingDependencies(deps []string) {
	p.missingDeps = append(p.missingDeps, deps...)
}
func (p *pathContextAddMissingDependenciesWrapper) OtherModuleName(module ModuleOrProxy) string {
	return module.Name()
}

func (p *pathContextAddMissingDependenciesWrapper) Module() Module { return p.module }

func (p *pathContextAddMissingDependenciesWrapper) GetOutputFiles() OutputFilesInfo {
	return OutputFilesInfo{}
}

func (p *pathContextAddMissingDependenciesWrapper) EqualModules(m1, m2 Module) bool {
	return m1 == m2
}

func TestOutputFileForModule(t *testing.T) {
	testcases := []struct {
		name        string
		bp          string
		tag         string
		expected    string
		missingDeps []string
		env         map[string]string
		config      func(*config)
	}{
		{
			name: "SourceFileProducer",
			bp: `spt_module {
					name: "test_module",
					a: "spt.txt",
				}
			`,
			tag:      "",
			expected: "spt.txt",
		},
		{
			name: "OutputFileProviderEmptyStringTag",
			bp: `oft_module {
					name: "test_module",
					a: "",
					b: "empty.txt",
				}
			`,
			tag:      "",
			expected: "empty.txt",
		},
		{
			name: "OutputFileProviderTag",
			bp: `oft_module {
					name: "test_module",
					a: "foo",
					b: "foo.txt",
				}
			`,
			tag:      "foo",
			expected: "foo.txt",
		},
		{
			name: "OutputFileAllowMissingDependencies",
			bp: `oft_module {
				name: "test_module",
			}
			`,
			tag:         "missing",
			expected:    "missing_output_file/test_module",
			missingDeps: []string{"test_module"},
			config: func(config *config) {
				config.TestProductVariables.Allow_missing_dependencies = boolPtr(true)
			},
		},
	}

	for _, tt := range testcases {
		t.Run(tt.name, func(t *testing.T) {
			extraBp := `oft_module {
					name: "other_module"
				}`
			result := GroupFixturePreparers(
				PrepareForTestWithDefaults,
				FixtureRegisterWithContext(func(ctx RegistrationContext) {
					ctx.RegisterModuleType("spt_module", sourceProducerTestModuleFactory)
					ctx.RegisterModuleType("oft_module", outputFilesTestModuleFactory)
				}),
				FixtureWithRootAndroidBp(tt.bp+extraBp),
			).RunTest(t)

			config := TestConfig(buildDir, tt.env, tt.bp, nil)
			if tt.config != nil {
				tt.config(config.config)
			}
			ctx := &pathContextAddMissingDependenciesWrapper{
				PathContext:                PathContextForTesting(config),
				OtherModuleProviderContext: result.TestContext.OtherModuleProviderAdaptor(),
				module:                     result.ModuleForTests(t, "other_module", "").Module(),
			}
			got := OutputFileForModule(ctx, result.ModuleForTests(t, "test_module", "").Module(), tt.tag)
			AssertPathRelativeToTopEquals(t, "expected output path", tt.expected, got)
			AssertArrayString(t, "expected missing deps", tt.missingDeps, ctx.missingDeps)
		})
	}
}

func TestVintfFragmentModulesChecksPartition(t *testing.T) {
	bp := `
	vintf_fragment {
		name: "vintfModA",
		src: "test_vintf_file",
		vendor: true,
	}
	deps {
		name: "modA",
		vintf_fragment_modules: [
			"vintfModA",
		]
	}
	`

	testPreparer := GroupFixturePreparers(
		PrepareForTestWithAndroidBuildComponents,
		prepareForModuleTests,
	)

	testPreparer.
		ExtendWithErrorHandler(FixtureExpectsOneErrorPattern(
			"Module .+ and Vintf_fragment .+ are installed to different partitions.")).
		RunTestWithBp(t, bp)
}

func TestInvalidModuleName(t *testing.T) {
	bp := `
		deps {
			name: "fo o",
		}
	`
	prepareForModuleTests.
		ExtendWithErrorHandler(FixtureExpectsOneErrorPattern(`should use a valid name`)).
		RunTestWithBp(t, bp)
}

type requiredModule struct {
	ModuleBase
}

func (m *requiredModule) GenerateAndroidBuildActions(ctx ModuleContext) {}

func requiredModuleFactory() Module {
	m := &requiredModule{}
	InitAndroidArchModule(m, HostAndDeviceDefault, MultilibCommon)
	return m
}

var prepareForRequiredModuleTests = GroupFixturePreparers(FixtureRegisterWithContext(func(ctx RegistrationContext) {
	ctx.RegisterModuleType("required_module", requiredModuleFactory)
}),
	PrepareForTestWithArchMutator,
	PrepareForTestWithOverrides,
)

func TestInvalidRequiredModuleName(t *testing.T) {
	tests := []struct {
		name       string
		moduleName string
		wantError  string
	}{
		{
			name:       "invalid module name",
			moduleName: "bar baz",
			wantError:  `\QAndroid.bp:4:14: module "foo" variant \E"[^"]+"\Q: required: "bar baz" is not a valid module name\E`,
		},
		{
			name:       "invalid module name with colon",
			moduleName: ":bar",
			wantError:  `\QAndroid.bp:4:14: module "foo" variant \E"[^"]+"\Q: required: ":bar" is not a valid module name, did you mean "bar"?\E`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bp := fmt.Sprintf(`
				required_module {
					name: "foo",
					required: [%q],
				}
			`, tt.moduleName)
			t.Logf("bp:\n%s", bp)

			prepareForRequiredModuleTests.
				ExtendWithErrorHandler(FixtureExpectsAtLeastOneErrorMatchingPattern(tt.wantError)).
				RunTestWithBp(t, bp)
		})
	}
}

type runtimeHostToolModule struct {
	ModuleBase
	outputFile InstallPath
}

func (m *runtimeHostToolModule) GenerateAndroidBuildActions(ctx ModuleContext) {
	out := PathForModuleOut(ctx, ctx.ModuleName())
	WriteFileRule(ctx, out, "")
	m.outputFile = ctx.InstallFile(PathForModuleInstall(ctx, "bin"), ctx.ModuleName(), out)
}

func (m *runtimeHostToolModule) HostToolPath() OptionalPath {
	return OptionalPathForPath(m.outputFile)
}

func runtimeHostToolModuleFactory() Module {
	m := &runtimeHostToolModule{}
	m.base().commonProperties.NamespaceExportedToMake = true
	InitAndroidArchModule(m, HostSupported, MultilibCommon)
	return m
}

type deviceModule struct {
	ModuleBase
	outputFile ModuleOutPath
}

func (m *deviceModule) DepsMutator(ctx BottomUpMutatorContext) {
	ctx.AddHostToolDependencies("bar")
}

func (m *deviceModule) GenerateAndroidBuildActions(ctx ModuleContext) {
	m.outputFile = PathForModuleOut(ctx, ctx.ModuleName())
	rule := NewRuleBuilder(pctx, ctx)
	cmd := rule.Command()
	cmd.BuiltTool("bar")
	cmd.Output(m.outputFile)
	rule.Build("bar", "bar")
}

func deviceModuleFactory() Module {
	m := &deviceModule{}
	InitAndroidArchModule(m, DeviceSupported, MultilibCommon)
	return m
}

func TestRuntimeHostToolDeps(t *testing.T) {
	prepare := GroupFixturePreparers(
		PrepareForTestWithArchMutator,
		FixtureRegisterWithContext(func(ctx RegistrationContext) {
			ctx.RegisterModuleType("runtime_host_tool_module", runtimeHostToolModuleFactory)
			ctx.RegisterModuleType("device_module", deviceModuleFactory)
		}),
	)

	bp := `
		runtime_host_tool_module {
			name: "foo",
		}

		runtime_host_tool_module {
			name: "bar",
			runtime_host_tool_deps: [
				"cp",
				"bash",
				"foo",
			],
		}

		device_module {
			name: "baz",
		}
	`

	result := prepare.RunTestWithBp(t, bp)

	baz := result.ModuleForTests(t, "baz", "android_common")

	commandDeps := baz.Rule("bar").RuleParams.CommandDeps

	ctx := PathContextForTesting(result.TestContext.Config())

	getTestInstallPath := func(path Path) string {
		normalizedPath := NormalizePathForTesting(path)
		normalizedPath = strings.TrimPrefix(normalizedPath, "../")
		return filepath.Join("out", normalizedPath)
	}

	// Check that the command deps contain toybox symlink and the binary
	toyboxDeps := toyboxToolDeps(ctx, "cp")
	for _, toyboxDep := range toyboxDeps {
		AssertStringListContains(t, "command deps expected to contain toybox symlink", commandDeps, toyboxDep.String())
	}

	// Check that the command deps do not contain path interposer tool (used to be used for bash, but no longer is)
	AssertStringListDoesNotContain(t, "command deps expected to not contain path interposer tool", commandDeps, "out/.path_interposer")

	// Check that the command deps contain the host tool
	AssertStringListContains(t, "command deps expected to contain host tool", commandDeps, getTestInstallPath(PathForHostInstall(ctx, "bin", "bar")))

	// Check that the command deps contain the runtime host dependency of the host tool
	AssertStringListContains(t, "command deps expected to contain runtime host dependency", commandDeps, getTestInstallPath(PathForHostInstall(ctx, "bin", "foo")))
}
