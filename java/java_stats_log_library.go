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

package java

import (
	"android/soong/android"
	"android/soong/genrule"
	"fmt"
	"strings"

	"github.com/google/blueprint/proptools"
)

// javaStatsLogLibrary represents a Soong module that generates a Java API wrapper
// for Android statsd atoms using the stats-log-api-gen tool. It manages both the
// code generation (via a dynamic genrule) and compilation (via a dynamic java_library).
type javaStatsLogLibrary struct {
	android.ModuleBase

	// Implements ApexModule (via ApexModuleBase) to allow Soong's APEX mutators to
	// successfully traverse the dependency graph through this module type. Even though
	// this module type does not end up directly inside an APEX, it acts as a factory
	// for the dynamically generated java_library that will. Implementing ApexModule
	// ensures that APEX variant propagation and apex_available validation checks do
	// not fail during the build graph evaluation.
	android.ApexModuleBase

	properties JavaStatsLogLibraryProperties
}

// JavaStatsLogLibraryProperties defines the blueprint configuration properties
// for the java_stats_log_library module type.
type JavaStatsLogLibraryProperties struct {
	// The module name passed to stats-log-api-gen --module
	Module_name string

	// The java package for the generated class (passed to --javaPackage)
	Package_name string

	// The name of the generated java class (passed to --javaClass)
	Class_name string

	// Include support for logging WorkSource objects (passed to --worksource)
	Worksource_support *bool

	// Generate java classes with non-static methods (passed to --nonStatic)
	Non_static *bool

	// sdk_version of the generated java_library
	Sdk_version *string

	// platform_apis of the generated java_library
	Platform_apis *bool

	// min_sdk_version of the generated java_library (also passed to stats-log-api-gen as --minApiLevel)
	Min_sdk_version *string

	// Path to the vendor proto file (passed to --vendor-proto)
	Vendor_proto *string

	// Additional source file dependency targets (like proto filegroups) required for code generation
	Srcs []string

	// Additional library dependencies to compile against
	Libs []string

	// system_modules of the generated java_library
	System_modules *string

	// host_supported of the generated java_library and genrule
	Host_supported *bool
}

// JavaStatsLogLibraryFactory initializes and returns a new javaStatsLogLibrary module instance.
// It sets up the properties struct and registers a load hook to create the child genrule
// and java_library modules dynamically at parser load time.
func JavaStatsLogLibraryFactory() android.Module {
	m := &javaStatsLogLibrary{}
	m.AddProperties(&m.properties)
	android.InitAndroidModule(m)
	android.InitApexModule(m)
	// Register the load hook to dynamically generate the build targets.
	android.AddLoadHook(m, func(ctx android.LoadHookContext) { javaStatsLogLibraryHook(ctx, m) })
	return m
}

// Name returns the formatted name of the stats log library module.
func (m *javaStatsLogLibrary) Name() string {
	return m.BaseModuleName() + "_stats_log_library"
}

// BaseModuleName returns the original name specified in the Android.bp file.
func (m *javaStatsLogLibrary) BaseModuleName() string {
	return m.ModuleBase.Name()
}

// GenerateAndroidBuildActions is a no-op since all build actions are handled
// by the dynamically generated child genrule and java_library modules.
func (m *javaStatsLogLibrary) GenerateAndroidBuildActions(ctx android.ModuleContext) {
}

// javaStatsLogLibraryHook is executed during the load phase of the Soong parsing cycle.
// It parses the module configuration properties, constructs the code generator command line,
// instantiates a dynamic genrule module to run stats-log-api-gen, and then instantiates
// a dynamic java_library module to compile the generated Java source file.
func javaStatsLogLibraryHook(ctx android.LoadHookContext, m *javaStatsLogLibrary) {
	baseName := m.BaseModuleName()
	genruleName := baseName + "-java-gen"
	packageName := m.properties.Package_name
	className := m.properties.Class_name
	moduleName := m.properties.Module_name

	// 1. Validate mandatory configuration properties.
	if moduleName == "" {
		ctx.PropertyErrorf("module_name", "can't be empty")
	}
	if packageName == "" {
		ctx.PropertyErrorf("package_name", "can't be empty")
	}
	if className == "" {
		ctx.PropertyErrorf("class_name", "can't be empty")
	}

	// 2. Construct the stats-log-api-gen command line arguments.
	cmd := fmt.Sprintf("$(location stats-log-api-gen) --java $(out) --module %s --javaPackage %s --javaClass %s",
		moduleName, packageName, className)

	// stats-log-api-gen `--minApiLevel` flag is configured using the `min_sdk_version` property.
	// We decode `min_sdk_version` to an SdkSpec to handle integers, codenames, and special specs.
	if m.properties.Min_sdk_version != nil {
		sdkSpec := android.SdkSpecFrom(ctx, proptools.String(m.properties.Min_sdk_version))
		if !sdkSpec.ApiLevel.IsPreview() {
			apiLevel := sdkSpec.ApiLevel.FinalOrFutureInt()

			// stats-log-api-gen does not support --minApiLevel values below 29 (Android Q)
			// as stats logging was introduced in Q.
			if apiLevel < 29 {
				ctx.PropertyErrorf("min_sdk_version", "must be at least Q (29) or higher")
			}
			cmd += fmt.Sprintf(" --minApiLevel %d", apiLevel)
		}
	}
	if m.properties.Non_static != nil && *m.properties.Non_static {
		cmd += " --nonStatic"
	}
	if m.properties.Worksource_support != nil && *m.properties.Worksource_support {
		cmd += " --worksource"
	}

	// 3. Map java package to the output directory path required by Soong output structures.
	outPath := strings.ReplaceAll(packageName, ".", "/") + "/" + className + ".java"

	// Append the vendor proto argument if configured.
	if m.properties.Vendor_proto != nil {
		cmd += fmt.Sprintf(" --vendor-proto %s", *m.properties.Vendor_proto)
	}

	// Define properties for the dynamic genrule module.
	type genruleProps struct {
		Name  *string
		Tools []string
		Cmd   *string
		Out   []string
		Srcs  []string
	}

	// 4. Register the dynamic genrule module to run the code generator.
	ctx.CreateModule(genrule.GenRuleFactory, &genruleProps{
		Name:  proptools.StringPtr(genruleName),
		Tools: []string{"stats-log-api-gen"},
		Cmd:   proptools.StringPtr(cmd),
		Out:   []string{outPath},
		Srcs:  m.properties.Srcs,
	})

	// Define properties for the dynamic java_library module.
	type javaLibraryProperties struct {
		Name            *string
		Srcs            []string
		Libs            []string
		Sdk_version     *string
		Platform_apis   *bool
		Min_sdk_version *string
		Apex_available  []string
		System_modules  *string
		Host_supported  *bool
	}

	// Link androidx.annotation annotations as shared header dependencies.
	// This is required because the generated Java code (from stats-log-api-gen)
	// imports and uses 'androidx.annotation.RequiresApi' and 'androidx.annotation.VisibleForTesting'.
	// We use 'Libs' instead of 'Static_libs' to make them compile-time dependencies only
	// and prevent duplicate class conflicts during static linking.
	libs := []string{"androidx.annotation_annotation", "hide-annotation-lib"}
	libs = append(libs, m.properties.Libs...)

	// Automatically link the Stats HAL AIDL Java library if we are generating
	// code for vendor atoms, which requires VendorAtom and VendorAtomValue symbols.
	if m.properties.Vendor_proto != nil && !android.InList("android.frameworks.stats-V2-java", libs) {
		libs = append(libs, "android.frameworks.stats-V2-java")
	}

	// 5. Register the dynamic java_library module referencing the genrule output as its source.
	ctx.CreateModule(LibraryFactory, &javaLibraryProperties{
		Name:            proptools.StringPtr(baseName),
		Srcs:            []string{":" + genruleName},
		Libs:            libs,
		Sdk_version:     m.properties.Sdk_version,
		Platform_apis:   m.properties.Platform_apis,
		Min_sdk_version: m.properties.Min_sdk_version,
		Apex_available:  m.ApexProperties.Apex_available,
		System_modules:  m.properties.System_modules,
		Host_supported:  m.properties.Host_supported,
	})
}

// MinSdkVersionSupported implements android.ApexModule to satisfy the APEX packaging interface.
// Returning android.MinApiLevel declares compatibility with any APEX's min_sdk_version check.
func (m *javaStatsLogLibrary) MinSdkVersionSupported(ctx android.BaseModuleContext) android.ApiLevel {
	return android.MinApiLevel
}

func (m *javaStatsLogLibrary) IDEInfo(ctx android.BaseModuleContext, ideInfo *android.IdeInfo) {
	ideInfo.Statsd = &android.StatsdIdeInfo{
		ModuleName:  m.properties.Module_name,
		PackageName: m.properties.Package_name,
		ClassName:   m.properties.Class_name,
	}
}
