// Copyright 2017 Google Inc. All rights reserved.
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
	"path/filepath"
	"strings"

	"github.com/google/blueprint"
	"github.com/google/blueprint/depset"
	"github.com/google/blueprint/proptools"

	"android/soong/android"
	"android/soong/java/config"
)

// OpenJDK 9 introduces the concept of "system modules", which replace the bootclasspath.  This
// file will produce the rules necessary to convert each unique set of bootclasspath jars into
// system modules in a runtime image using the jmod and jlink tools.

//go:generate go run ../../blueprint/gobtools/codegen

func init() {
	RegisterSystemModulesBuildComponents(android.InitRegistrationContext)

	pctx.SourcePathVariable("moduleInfoJavaPath", "build/soong/scripts/jars-to-module-info-java.sh")

	// Register sdk member types.
	android.RegisterSdkMemberType(&systemModulesSdkMemberType{
		android.SdkMemberTypeBase{
			PropertyName: "java_system_modules",
			SupportsSdk:  true,
		},
	})
}

func RegisterSystemModulesBuildComponents(ctx android.RegistrationContext) {
	ctx.RegisterModuleType("java_system_modules", SystemModulesFactory)
	ctx.RegisterModuleType("java_system_modules_import", systemModulesImportFactory)
}

var (
	jarsTosystemModules = pctx.AndroidStaticRule("jarsTosystemModules", blueprint.RuleParams{
		Command2: blueprint.NewCommand(
			android.Rm, ` -rf ${baseOutDir}/* ${workDir}/* && `,
			android.Mkdir, ` -p ${workDir}/jmod && `,
			`${moduleInfoJavaPath} java.base $in > ${workDir}/module-info.java && `,
			config.JavacCmdTool, ` --system=none --patch-module=java.base=${classpath} ${workDir}/module-info.java && `,
			android.SoongZip, ` -jar -o ${workDir}/classes.jar -C ${workDir} -f ${workDir}/module-info.class && `,
			android.MergeZips, ` -j ${workDir}/module.jar ${workDir}/classes.jar $in && `,
			// Note: The version of the java.base module created must match the version
			// of the jlink tool which consumes it.
			// Use LINUX-OTHER to be compatible with JDK 21+ (b/294137077)
			`${config.JmodCmd} create --module-version ${config.JlinkVersion} --target-platform LINUX-OTHER `,
			`  --class-path ${workDir}/module.jar ${workDir}/jmod/java.base.jmod && `,
			// Note: The system-modules jlink plugin is disabled because (a) it is not
			// useful on Android, and (b) it causes errors with later versions of jlink
			// when the jdk.internal.module is absent from java.base (as it is here).
			`${config.JlinkCmd} --module-path ${workDir}/jmod --add-modules java.base --output ${outDir} `,
			`  --disable-plugin system-modules && `,
			android.Rm, ` -rf ${workDir}/* && `,
			android.Touch, ` ${workDirStamp} ${baseOutDirStamp} && `,
			android.Cp, ` ${config.JrtFsJar} ${outDir}/lib/`,
		),
		CommandDeps: []string{
			"${moduleInfoJavaPath}",
			"${config.JmodCmd}",
			"${config.JlinkCmd}",
			"${config.JrtFsJar}",
		},
		CommandDepsTools: []blueprint.HostTool{
			android.Echo,
			android.Grep,
			android.Sed,
			android.Sort,
			android.ZipInfo,
		},
	},
		"classpath", "outDir", "workDir", "workDirStamp", "baseOutDir", "baseOutDirStamp")

	// Dependency tag that causes the added dependencies to be added as java_header_libs
	// to the sdk/module_exports/snapshot. Dependencies that are added automatically via this tag are
	// not automatically exported.
	systemModulesLibsTag = android.DependencyTagForSdkMemberType(javaHeaderLibsSdkMemberType, false)
)

func TransformJarsToSystemModules(ctx android.ModuleContext, jars android.Paths) (android.Path, android.Paths) {
	// The baseOutDir and the stamp files are so that ninja with landlock
	// sandboxing considers these directories writable.
	baseOutDir := android.PathForModuleOut(ctx, "jarsToSystemModulesOut")
	baseOutDirStamp := baseOutDir.Join(ctx, "stamp.txt")
	outDir := baseOutDir.Join(ctx, "system")
	workDir := android.PathForModuleOut(ctx, "modules")
	workDirStamp := workDir.Join(ctx, "stamp.txt")
	outputs := android.WritablePaths{
		outDir.Join(ctx, "lib/modules"),
		outDir.Join(ctx, "lib/jrt-fs.jar"),
		outDir.Join(ctx, "release"),
	}

	allOutputs := append(outputs, baseOutDirStamp, workDirStamp)

	// Dynamic shared libraries required by jarsTosystemModules to execute inside the sandbox.
	jarsTosystemModulesImplicitsDir := filepath.Join("prebuilts/build-tools", ctx.Config().PrebuiltOS(), "lib64")
	jarsTosystemModulesImplicitsPhony := ctx.CreateNinjaPhonyOnce(android.CNPOArgs{
		Name: "jarsTosystemModulesImplicits",
		Globs: []string{
			filepath.Join(jarsTosystemModulesImplicitsDir, "libbase.so"),
			filepath.Join(jarsTosystemModulesImplicitsDir, "libc++.so"),
			filepath.Join(jarsTosystemModulesImplicitsDir, "liblog.so"),
			filepath.Join(jarsTosystemModulesImplicitsDir, "libziparchive.so"),
			filepath.Join(jarsTosystemModulesImplicitsDir, "libz-host.so"),
		},
	})

	ctx.Build(pctx, android.BuildParams{
		Rule:        jarsTosystemModules,
		Description: "system modules",
		Outputs:     allOutputs,
		Inputs:      jars,
		Implicit:    jarsTosystemModulesImplicitsPhony,
		Args: map[string]string{
			"classpath":       strings.Join(jars.Strings(), ":"),
			"workDir":         workDir.String(),
			"workDirStamp":    workDirStamp.String(),
			"outDir":          outDir.String(),
			"baseOutDir":      baseOutDir.String(),
			"baseOutDirStamp": baseOutDirStamp.String(),
		},
	})

	return outDir, outputs.Paths()
}

// java_system_modules creates a system module from a set of java libraries that can
// be referenced from the system_modules property. It must contain at a minimum the
// java.base module which must include classes from java.lang amongst other java packages.
func SystemModulesFactory() android.Module {
	module := &SystemModules{}
	module.AddProperties(&module.properties)
	android.InitAndroidArchModule(module, android.HostAndDeviceSupported, android.MultilibCommon)
	android.InitDefaultableModule(module)
	return module
}

// @auto-generate: gob
type SystemModulesProviderInfo struct {
	// The aggregated header jars from all jars specified in the libs property.
	// Used when system module is added as a dependency to bootclasspath.
	HeaderJars android.Paths

	OutputDir     android.Path
	OutputDirDeps android.Paths

	// depset of header jars for this module and all transitive static dependencies
	TransitiveStaticLibsHeaderJars depset.DepSet[android.Path]
	Prebuilt                       bool
	Libs                           []string
}

var SystemModulesProvider = blueprint.NewProvider[*SystemModulesProviderInfo]()

type SystemModules struct {
	android.ModuleBase
	android.DefaultableModuleBase

	properties SystemModulesProperties

	outputDir  android.Path
	outputDeps android.Paths
}

type SystemModulesProperties struct {
	// List of java library modules that should be included in the system modules
	Libs []string
}

func (system *systemModulesImport) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	info := system.commonBuildActions(ctx)
	info.Prebuilt = true
	android.SetProvider(ctx, SystemModulesProvider, info)
}

func (system *SystemModules) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	android.SetProvider(ctx, SystemModulesProvider, system.commonBuildActions(ctx))
}

func (system *SystemModules) commonBuildActions(ctx android.ModuleContext) *SystemModulesProviderInfo {
	var jars android.Paths

	var transitiveStaticLibsHeaderJars []depset.DepSet[android.Path]
	ctx.VisitDirectDepsProxyWithTag(systemModulesLibsTag, func(module android.ModuleProxy) {
		if dep, ok := android.OtherModuleProvider(ctx, module, JavaInfoProvider); ok {
			jars = append(jars, dep.HeaderJars...)
			transitiveStaticLibsHeaderJars = append(transitiveStaticLibsHeaderJars, dep.TransitiveStaticLibsHeaderJars)
		}
	})

	system.outputDir, system.outputDeps = TransformJarsToSystemModules(ctx, jars)

	zipFileName := ctx.ModuleName() + ".zip"
	zipOutputFile := android.PathForModuleOut(ctx, zipFileName)

	rule := android.NewRuleBuilder(pctx, ctx)
	cmd := rule.Command()
	cmd.BuiltTool("soong_zip")
	cmd.FlagWithOutput("-o ", zipOutputFile)
	// Set the base directory for the paths within the zip to the root of the jlink output
	cmd.Flag("-C " + system.outputDir.String())
	// Add all files and directories recursively from the jlink output directory
	cmd.Flag("-D " + system.outputDir.String())
	cmd.Implicits(system.outputDeps)

	rule.Build("zip_system_module", "Zipping System Module "+ctx.ModuleName())
	ctx.SetOutputFiles(android.Paths{zipOutputFile}, ".zip")

	return &SystemModulesProviderInfo{
		HeaderJars:                     jars,
		OutputDir:                      system.outputDir,
		OutputDirDeps:                  system.outputDeps,
		TransitiveStaticLibsHeaderJars: depset.New(depset.PREORDER, nil, transitiveStaticLibsHeaderJars),
		Libs:                           system.properties.Libs,
	}
}

func (system *SystemModules) DepsMutator(ctx android.BottomUpMutatorContext) {
	ctx.AddHostToolDependencies("soong_zip")
}

// ComponentDepsMutator is called before prebuilt modules without a corresponding source module are
// renamed so unless the supplied libs specifically includes the prebuilt_ prefix this is guaranteed
// to only add dependencies on source modules.
//
// The systemModuleLibsTag will prevent the prebuilt mutators from replacing this dependency so it
// will never be changed to depend on a prebuilt either.
func (system *SystemModules) ComponentDepsMutator(ctx android.BottomUpMutatorContext) {
	ctx.AddVariationDependencies(nil, systemModulesLibsTag, system.properties.Libs...)
}

func (system *SystemModules) PrepareAndroidMKProviderInfo(config android.Config) *android.AndroidMkProviderInfo {
	info := &android.AndroidMkProviderInfo{}
	info.PrimaryInfo = android.AndroidMkInfo{
		Class:      "SYSTEM_MODULES",
		Include:    "$(BUILD_SYSTEM)/soong_system_modules.mk",
		OutputFile: android.OptionalPathForPath(system.outputDir),
	}
	info.PrimaryInfo.SetPath("LOCAL_SOONG_SYSTEM_MODULES_DIR", system.outputDir)
	info.PrimaryInfo.AddStrings("LOCAL_SOONG_SYSTEM_MODULES_LIBS", system.properties.Libs...)
	info.PrimaryInfo.AddPaths("LOCAL_SOONG_SYSTEM_MODULES_DEPS", system.outputDeps)
	// TODO(b/151177513): Licenses: Doesn't go through base_rules. May have to generate meta_lic and meta_module here.

	return info
}

// A prebuilt version of java_system_modules. It does not import the
// generated system module, it generates the system module from imported
// java libraries in the same way that java_system_modules does. It just
// acts as a prebuilt, i.e. can have the same base name as another module
// type and the one to use is selected at runtime.
func systemModulesImportFactory() android.Module {
	module := &systemModulesImport{}
	module.AddProperties(&module.properties, &module.prebuiltProperties)
	android.InitPrebuiltModule(module, &module.properties.Libs)
	android.InitAndroidArchModule(module, android.HostAndDeviceSupported, android.MultilibCommon)
	android.InitDefaultableModule(module)
	return module
}

type systemModulesImport struct {
	SystemModules
	prebuilt           android.Prebuilt
	prebuiltProperties prebuiltSystemModulesProperties
}

type prebuiltSystemModulesProperties struct {
	// Name of the source soong module that gets shadowed by this prebuilt
	// If unspecified, follows the naming convention that the source module of
	// the prebuilt is Name() without "prebuilt_" prefix
	Source_module_name *string
}

func (system *systemModulesImport) Name() string {
	return system.prebuilt.Name(system.ModuleBase.Name())
}

// BaseModuleName returns the source module that will get shadowed by this prebuilt
// e.g.
//
//	java_system_modules_import {
//	   name: "my_system_modules.v1",
//	   source_module_name: "my_system_modules",
//	}
//
//	java_system_modules_import {
//	   name: "my_system_modules.v2",
//	   source_module_name: "my_system_modules",
//	}
//
// `BaseModuleName` for both will return `my_system_modules`
func (system *systemModulesImport) BaseModuleName() string {
	return proptools.StringDefault(system.prebuiltProperties.Source_module_name, system.ModuleBase.Name())
}

func (system *systemModulesImport) Prebuilt() *android.Prebuilt {
	return &system.prebuilt
}

// ComponentDepsMutator is called before prebuilt modules without a corresponding source module are
// renamed so as this adds a prebuilt_ prefix this is guaranteed to only add dependencies on source
// modules.
func (system *systemModulesImport) ComponentDepsMutator(ctx android.BottomUpMutatorContext) {
	for _, lib := range system.properties.Libs {
		prebuiltName := android.PrebuiltNameFromSource(lib)
		if ctx.OtherModuleExists(prebuiltName) {
			ctx.AddVariationDependencies(nil, systemModulesLibsTag, prebuiltName)
		} else {
			// This can happen during the rerun of mutators for passive module, in which
			// case the prebuilt module has already been renamed by prebuilt_rename mutator,
			ctx.AddVariationDependencies(nil, systemModulesLibsTag, lib)
		}
	}
}

type systemModulesSdkMemberType struct {
	android.SdkMemberTypeBase
}

func (mt *systemModulesSdkMemberType) AddDependencies(ctx android.SdkDependencyContext, dependencyTag blueprint.DependencyTag, names []string) {
	ctx.AddVariationDependencies(nil, dependencyTag, names...)
}

func (mt *systemModulesSdkMemberType) IsInstance(ctx android.ModuleContext, module android.ModuleProxy) bool {
	if info, ok := android.OtherModuleProvider(ctx, module, SystemModulesProvider); ok {
		// A prebuilt system module cannot be added as a member of an sdk because the source and
		// snapshot instances would conflict.
		return !info.Prebuilt
	}
	return false
}

func (mt *systemModulesSdkMemberType) AddPrebuiltModule(ctx android.SdkMemberContext, member android.SdkMember) android.BpModule {
	return ctx.SnapshotBuilder().AddPrebuiltModule(member, "java_system_modules_import")
}

type systemModulesInfoProperties struct {
	android.SdkMemberPropertiesBase

	Libs []string
}

func (mt *systemModulesSdkMemberType) CreateVariantPropertiesStruct() android.SdkMemberProperties {
	return &systemModulesInfoProperties{}
}

func (p *systemModulesInfoProperties) PopulateFromVariant(ctx android.SdkMemberContext, variant android.ModuleProxy) {
	p.Libs = android.OtherModulePointerProviderOrDefault(ctx.SdkModuleContext(), variant, SystemModulesProvider).Libs
}

func (p *systemModulesInfoProperties) AddToPropertySet(ctx android.SdkMemberContext, propertySet android.BpPropertySet) {
	if len(p.Libs) > 0 {
		// Add the references to the libraries that form the system module.
		propertySet.AddPropertyWithTag("libs", p.Libs, ctx.SnapshotBuilder().SdkMemberReferencePropertyTag(true))
	}
}

// implement the following interface for IDE completion.
var _ android.IDEInfo = (*SystemModules)(nil)

func (s *SystemModules) IDEInfo(ctx android.BaseModuleContext, ideInfo *android.IdeInfo) {
	ideInfo.Deps = append(ideInfo.Deps, s.properties.Libs...)
	ideInfo.Libs = append(ideInfo.Libs, s.properties.Libs...)
}
