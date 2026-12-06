// Copyright 2023 Google Inc. All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
package java

import (
	"fmt"
	"maps"
	"strings"

	"android/soong/aconfig"
	"android/soong/android"
	"android/soong/tradefed"

	"github.com/google/blueprint"
	"github.com/google/blueprint/proptools"
)

//go:generate go run ../../blueprint/gobtools/codegen

func init() {
	RegisterRavenwoodBuildComponents(android.InitRegistrationContext)
}

func RegisterRavenwoodBuildComponents(ctx android.RegistrationContext) {
	ctx.RegisterModuleType("android_ravenwood_test", ravenwoodTestFactory)
	ctx.RegisterModuleType("android_ravenwood_libgroup", ravenwoodLibgroupFactory)
}

var ravenwoodLibContentTag = dependencyTag{name: "ravenwoodlibcontent"}
var ravenwoodLibSubruntimeTag = dependencyTag{name: "ravenwoodlibsubruntime"}
var ravenwoodUtilsTag = dependencyTag{name: "ravenwoodutils"}
var ravenwoodRuntimeTag = dependencyTag{name: "ravenwoodruntime"}
var ravenwoodImportTag = dependencyTag{name: "ravenwood-import"}
var allAconfigModuleTag = dependencyTag{name: "all_aconfig"}

const ravenwoodUtilsName = "ravenwood-utils"
const ravenwoodRuntimeName = "ravenwood-runtime"

// @auto-generate: gob
type ravenwoodLibgroupJniDepProviderInfo struct {
	// All the jni_libs module names with transient dependencies.
	names map[string]bool
}

var ravenwoodLibgroupJniDepProvider = blueprint.NewProvider[ravenwoodLibgroupJniDepProviderInfo]()

func getLibPath(archType android.ArchType) string {
	if archType.Multilib == "lib64" {
		return "lib64"
	}
	return "lib"
}

type ravenwoodTestProperties struct {
	// The name of the android_app module that the tests will run against.
	Instrumentation_for *string

	// If specified, the instrumentation target package name in the manifest is overwritten by it.
	Instrumentation_target_package *string

	// Specify whether to build resources. Defaults to false.
	Build_resources *bool

	// Specify the module to import from.
	Import *struct {
		// The name of the android_app module to import from.
		// Only classes and resources will be imported; no JNI libraries will be imported.
		Name string

		// Specify whether to include classes. Defaults to true.
		Include_classes *bool

		// Specify whether to include resources. Defaults to true.
		Include_resources *bool
	}
}

type ravenwoodTest struct {
	Library
	aapt

	ravenwoodTestProperties ravenwoodTestProperties
	testProperties          testProperties

	testConfig android.Path
	data       android.Paths

	forceOSType   android.OsType
	forceArchType android.ArchType
}

func ravenwoodTestFactory() android.Module {
	module := &ravenwoodTest{}

	module.addHostAndDeviceProperties()
	module.AddProperties(&module.aaptProperties, &module.testProperties, &module.ravenwoodTestProperties)

	module.Module.dexpreopter.isTest = true
	module.Module.linter.properties.Lint.Test_module_type = proptools.BoolPtr(true)

	module.testProperties.Test_suites = []string{
		"general-tests",
		"ravenwood-tests",
	}
	module.testProperties.Test_options.Unit_test = proptools.BoolPtr(false)
	module.Module.sourceProperties.Test_only = proptools.BoolPtr(true)
	module.Module.sourceProperties.Top_level_test_target = true

	// Enable Ravenizer for ravenwood tests by default.
	module.Module.properties.Ravenizer.Enabled = proptools.BoolPtr(true)
	module.Module.properties.Ravenizer.Strip_mockito = proptools.BoolPtr(true)

	InitJavaModule(module, android.DeviceSupported)
	android.InitDefaultableModule(module)

	return module
}

func reportMissing(ctx android.ModuleContext, name string) {
	if ctx.Config().AllowMissingDependencies() {
		ctx.AddMissingDependencies([]string{name})
	} else {
		ctx.ModuleErrorf("missing dependency %q", name)
	}
}

func (r *ravenwoodTest) InstallInTestcases() bool { return true }
func (r *ravenwoodTest) InstallForceOS() (*android.OsType, *android.ArchType) {
	return &r.forceOSType, &r.forceArchType
}
func (r *ravenwoodTest) TestSuites() []string {
	return r.testProperties.Test_suites
}

func (r *ravenwoodTest) DepsMutator(ctx android.BottomUpMutatorContext) {
	r.Library.DepsMutator(ctx)

	ctx.AddHostToolDependencies("aconfig")

	// Generically depend on the runtime
	ctx.AddVariationDependencies(nil, ravenwoodRuntimeTag, ravenwoodRuntimeName)

	// Directly depend on any utils so that we link against them
	utils := ctx.AddVariationDependencies(nil, ravenwoodUtilsTag, ravenwoodUtilsName)[0]
	if !utils.IsNil() {
		libgroupInfo := android.OtherModuleProviderOrDefault(ctx, utils, ravenwoodLibgroupInfoProvider)
		for _, lib := range libgroupInfo.libs {
			ctx.AddVariationDependencies(nil, libTag, lib)
		}
	}

	// Add jni libs
	for _, lib := range r.testProperties.Jni_libs.GetOrDefault(ctx, nil) {
		// ravenwood-runtime contains `libandroid_runtime_ravenwood`. Tests shouldn't
		// include it or the original one, as it'd break the environment.
		if lib == "libandroid_runtime" || lib == "libandroid_runtime_ravenwood" {
			ctx.PropertyErrorf("jni_libs", "Ravenwood test module shouldn't include \"%s\"", lib)
			continue
		}
		ctx.AddVariationDependencies(ctx.Config().BuildOSTarget.Variations(), jniLibTag, lib)
	}

	// Target app
	if targetApp := proptools.String(r.ravenwoodTestProperties.Instrumentation_for); targetApp != "" {
		ctx.AddVariationDependencies(nil, instrumentationForTag, targetApp)
	}

	// Import from another android_app
	if imp := r.ravenwoodTestProperties.Import; imp != nil {
		ctx.AddVariationDependencies(nil, ravenwoodImportTag, imp.Name)
	}

	sdkDep := decodeSdkDep(ctx, android.SdkContext(r))
	if sdkDep.hasFrameworkLibs() {
		r.aapt.deps(ctx, sdkDep)
	}

	for _, aconfig_declaration := range r.aaptProperties.Flags_packages {
		ctx.AddDependency(ctx.Module(), aconfigDeclarationTag, aconfig_declaration)
	}
}

func (r *ravenwoodTest) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	r.forceOSType = ctx.Config().BuildOS
	r.forceArchType = ctx.Config().BuildArch

	r.testConfig = tradefed.AutoGenTestConfig(ctx, tradefed.AutoGenTestConfigOptions{
		TestConfigProp:          r.testProperties.Test_config,
		TestConfigTemplateProp:  r.testProperties.Test_config_template,
		OptionsForAutogenerated: r.testProperties.Test_options.Tradefed_options,
		TestRunnerOptions:       r.testProperties.Test_options.Test_runner_options,
		TestSuites:              r.testProperties.Test_suites,

		// `auto_gen_config` should almost always be set to true, but let's still allow explicitly setting
		// it to false, which we might want use when testing a new config file.
		AutoGenConfig:  proptools.BoolPtr(proptools.BoolDefault(r.testProperties.Auto_gen_config, true)),
		DeviceTemplate: "${RavenwoodTestConfigTemplate}",
		HostTemplate:   "${RavenwoodTestConfigTemplate}",
	})
	r.data = android.PathsForModuleSrc(ctx, r.testProperties.Data.GetOrDefault(ctx, nil))
	r.data = append(r.data, android.PathsForModuleSrc(ctx, r.testProperties.Device_common_data)...)
	r.data = append(r.data, android.PathsForModuleSrc(ctx, r.testProperties.Device_first_data)...)
	r.data = append(r.data, android.PathsForModuleSrc(ctx, r.testProperties.Device_first_prefer32_data)...)
	r.data = append(r.data, android.PathsForModuleSrc(ctx, r.testProperties.Host_common_data)...)
	r.data = append(r.data, android.PathsForModuleSrc(ctx, r.testProperties.Host_first_data)...)

	if Bool(r.testProperties.Enable_static_aconfig_pb) {
		addStaticAconfigProto(ctx, &r.extraResources)
	}

	r.data = android.SortedUniquePaths(r.data)

	var testData []android.DataPath
	for _, data := range r.data {
		dataPath := android.DataPath{SrcPath: data}
		testData = append(testData, dataPath)
	}
	for _, d := range r.extraOutputFiles {
		testData = append(testData, android.DataPath{SrcPath: d})
	}

	var resourceApk android.Path
	var targetResourceApk android.Path

	// Handle import
	if imp := r.ravenwoodTestProperties.Import; imp != nil {
		importModule := ctx.GetDirectDepProxyWithTag(imp.Name, ravenwoodImportTag)

		if importModule.IsNil() {
			reportMissing(ctx, imp.Name)
		} else if dep, ok := android.OtherModuleProvider(ctx, importModule, JavaInfoProvider); ok {
			includeClasses := proptools.BoolDefault(imp.Include_classes, true)
			includeResources := proptools.BoolDefault(imp.Include_resources, true)

			if includeClasses {
				// Steal the jars from the imported module.
				// Adding the jars in extraClasspathJars adds them to the classpath for compilation.
				r.extraClasspathJars = append(r.extraClasspathJars, dep.ImplementationAndResourcesJars...)
				// Adding the jars in extraDepCombinedJars adds them to the final jar.
				r.extraDepCombinedJars = append(r.extraDepCombinedJars, dep.ImplementationAndResourcesJars...)
			}
			if includeResources {
				// Steal the resource APK from the imported module.
				// This should the imported module's resource-only APK that contains resources from its
				// dependencies too, which is "android-common/package-res.apk", *not*
				// "android-common/aapt2/package-res.apk
				resourceApk = dep.AndroidLibraryDependencyInfo.ExportPackage
				if !includeClasses {
					// If classes are not imported, ImplementationAndResourcesJars (which contains R.class)
					// is omitted. Include LocalRJars in both compilation classpath and final combined test
					// JAR so resource symbol references resolve without duplicating R.class when classes are imported.
					r.extraClasspathJars = append(r.extraClasspathJars, dep.LocalRJars...)
					r.extraDepCombinedJars = append(r.extraDepCombinedJars, dep.LocalRJars...)
				}
			}
		} else {
			reportMissing(ctx, imp.Name)
		}
	}

	// Handle target app
	if targetApp := ctx.GetDirectDepsProxyWithTag(instrumentationForTag); len(targetApp) > 0 {
		if dep, ok := android.OtherModuleProvider(ctx, targetApp[0], JavaInfoProvider); ok {
			// Steal the jars from the target app.
			// Dependencies tagged with instrumentationForTag are already included in
			// the build classpath, so they don't need to be added to r.extraClasspathJars.
			r.extraDepCombinedJars = append(r.extraDepCombinedJars, dep.ImplementationAndResourcesJars...)

			// Install the resource APK from the target app.
			targetResourceApk = dep.AndroidLibraryDependencyInfo.ExportPackage
		} else {
			reportMissing(ctx, targetApp[0].Name())
		}
	} else if targetAppName := proptools.String(r.ravenwoodTestProperties.Instrumentation_for); targetAppName != "" {
		reportMissing(ctx, targetAppName)
	}

	// When setting the manifest property, we only want to set it for aaptProperties.
	// Explicitly remove it from the Module properties to prevent it from using
	// AndroidManifest.xml as JAR manifest, creating a malformed JAR file.
	r.Module.properties.Manifest = proptools.Configurable[string]{}

	// Build resources before Java sources.
	if proptools.Bool(r.ravenwoodTestProperties.Build_resources) {
		if resourceApk != nil {
			ctx.PropertyErrorf("build_resources", "not supported when import.include_resources is true.")
		}
		r.aaptBuildActions(ctx)
		resourceApk = r.aapt.exportPackage
	}

	// Validate target_sdk_version settings on android_ravenwood_test modules.
	if proptools.String(r.deviceProperties.Target_sdk_version) != "" {
		if imp := r.ravenwoodTestProperties.Import; imp != nil && proptools.BoolDefault(imp.Include_resources, true) {
			// Disallow setting target_sdk_version on a Ravenwood module when importing resources from an app module.
			ctx.PropertyErrorf("target_sdk_version", "target_sdk_version cannot be set on android_ravenwood_test when importing resources from module %q.", imp.Name)
		} else if !proptools.Bool(r.ravenwoodTestProperties.Build_resources) && resourceApk == nil {
			// Disallow setting target_sdk_version on a Ravenwood module when build_resources is false (and no resource import).
			ctx.PropertyErrorf("target_sdk_version", "target_sdk_version cannot be set on android_ravenwood_test when build_resources is false and no resources are imported.")
		}
	}

	// Validate package_name settings on android_ravenwood_test modules.
	if packageNameProp := r.aapt.aaptProperties.Package_name.Get(ctx); packageNameProp.IsPresent() {
		if imp := r.ravenwoodTestProperties.Import; imp != nil && proptools.BoolDefault(imp.Include_resources, true) {
			// Disallow setting package_name on a Ravenwood module when importing resources from an app module.
			ctx.PropertyErrorf("package_name", "package_name cannot be set on android_ravenwood_test when importing resources from module %q.", imp.Name)
		} else if !proptools.Bool(r.ravenwoodTestProperties.Build_resources) && resourceApk == nil {
			// Disallow setting package_name on a Ravenwood module when build_resources is false (and no resource import).
			ctx.PropertyErrorf("package_name", "package_name cannot be set on android_ravenwood_test when build_resources is false and no resources are imported.")
		}
	}

	r.Library.GenerateAndroidBuildActions(ctx)
	// r.Library.GenerateAndroidBuildActions() may fail, stop here to avoid overwriting its errors
	// with new ones.
	if ctx.Failed() {
		return
	}

	// Start by depending on all files installed by dependencies
	var installDeps android.InstallPaths

	// All JNI libraries included in the runtime
	var runtimeJniModuleNames map[string]bool

	utilsList := ctx.GetDirectDepsProxyWithTag(ravenwoodUtilsTag)
	if len(utilsList) > 0 {
		utils := utilsList[0]
		for _, installFile := range android.GetInstallFiles(
			ctx, utils).InstallFiles {
			installDeps = append(installDeps, installFile)
		}
	} else {
		reportMissing(ctx, ravenwoodUtilsName)
	}

	runtimeList := ctx.GetDirectDepsProxyWithTag(ravenwoodRuntimeTag)
	if len(runtimeList) > 0 {
		runtime := runtimeList[0]
		jniDeps, ok := android.OtherModuleProvider(ctx, runtime, ravenwoodLibgroupJniDepProvider)
		if ok {
			runtimeJniModuleNames = jniDeps.names
		}
	} else {
		reportMissing(ctx, ravenwoodRuntimeName)
	}

	// Also depend on our config
	installPath := android.PathForModuleInstall(ctx, r.BaseModuleName())
	installConfig := ctx.InstallFile(installPath, ctx.ModuleName()+".config", r.testConfig)
	installDeps = append(installDeps, installConfig)

	// Depend on the JNI libraries, but don't install the ones that the runtime already
	// contains.
	soInstallPath := installPath.Join(ctx, getLibPath(r.forceArchType))
	for _, jniLib := range collectTransitiveJniDeps(ctx) {
		if _, ok := runtimeJniModuleNames[jniLib.name]; ok {
			continue // Runtime already includes it.
		}
		installJni := ctx.InstallFile(soInstallPath, jniLib.path.Base(), jniLib.path)
		installDeps = append(installDeps, installJni)
	}

	resPath := "ravenwood-res-apks"
	resApkInstallPath := installPath.Join(ctx, resPath)

	var resApkName string
	var targetResApkName string

	if resourceApk != nil {
		alignedResApk := android.PathForModuleOut(ctx, "ravenwood-res-aligned.apk")
		TransformZipAlign(ctx, alignedResApk, resourceApk, nil)
		installResApk := ctx.InstallFile(resApkInstallPath, "ravenwood-res.apk", alignedResApk)
		installDeps = append(installDeps, installResApk)
		resApkName = "ravenwood-res.apk"
	}

	if targetResourceApk != nil {
		alignedTargetResApk := android.PathForModuleOut(ctx, "ravenwood-target-res-aligned.apk")
		TransformZipAlign(ctx, alignedTargetResApk, targetResourceApk, nil)
		installTargetResApk := ctx.InstallFile(resApkInstallPath, "ravenwood-target-res.apk", alignedTargetResApk)
		installDeps = append(installDeps, installTargetResApk)
		targetResApkName = "ravenwood-target-res.apk"
	}

	// Generate manifest properties
	propertiesOutputPath := android.PathForModuleGen(ctx, "ravenwood.properties")

	resApkPath := ""
	if resApkName != "" {
		resApkPath = resPath + "/" + resApkName
	}
	targetResApkPath := ""
	if targetResApkName != "" {
		targetResApkPath = resPath + "/" + targetResApkName
	}

	propertiesContents := fmt.Sprintf(`
moduleName=%s
resourceApk=%s
targetResourceApk=%s
`, ctx.ModuleName(), resApkPath, targetResApkPath)

	propertiesContents = strings.TrimPrefix(propertiesContents, "\n")

	android.WriteFileRule(ctx, propertiesOutputPath, propertiesContents)

	installProps := ctx.InstallFile(installPath, "ravenwood.properties", propertiesOutputPath)
	installDeps = append(installDeps, installProps)

	// Copy data files
	hasSysprop := false
	for _, data := range r.data {
		if data.Base() == "ravenwood.sysprop" {
			hasSysprop = true
		}
		installedData := ctx.InstallFile(installPath, data.Rel(), data)
		installDeps = append(installDeps, installedData)
	}

	if !hasSysprop {
		// Install an autogenerated ravenwood.sysprop to overwrite any stale file.
		emptySyspropPath := android.PathForModuleGen(ctx, "ravenwood.sysprop")
		android.WriteFileRule(ctx, emptySyspropPath, "# Auto generated by ravenwood.go to remove potential stale file\nravenwood.ravenwood-sysprop.autogenerated=1\n")
		installedData := ctx.InstallFile(installPath, "ravenwood.sysprop", emptySyspropPath)
		installDeps = append(installDeps, installedData)
	}

	// Install our JAR with all dependencies
	ctx.InstallFile(installPath, ctx.ModuleName()+".jar", r.outputFile, installDeps...)

	moduleInfoJSON := ctx.ModuleInfoJSON()
	if _, ok := r.testConfig.(android.WritablePath); ok {
		moduleInfoJSON.AutoTestConfig = []string{"true"}
	}
	if r.testConfig != nil {
		moduleInfoJSON.TestConfig = append(moduleInfoJSON.TestConfig, r.testConfig.String())
	}
	moduleInfoJSON.CompatibilitySuites = []string{"general-tests", "ravenwood-tests"}

	android.SetProvider(ctx, android.TestSuiteInfoProvider, android.TestSuiteInfo{
		TestSuites:  r.TestSuites(),
		ConfigFile:  r.testConfig,
		NonArchData: testData,
	})
}

func (r *ravenwoodTest) IDEInfo(ctx android.BaseModuleContext, dpInfo *android.IdeInfo) {
	r.Library.IDEInfo(ctx, dpInfo)
	r.aapt.IDEInfo(ctx, dpInfo)

	if imp := r.ravenwoodTestProperties.Import; imp != nil {
		ctx.VisitDirectDepsProxyWithTag(ravenwoodImportTag, func(proxy android.ModuleProxy) {
			if info, ok := android.OtherModuleProvider(ctx, proxy, android.CommonModuleInfoProvider); ok {
				if info.IdeInfo != nil {
					// Only merge the SourceFiles and GeneratedSource fields because we only import the source files, but not other stuff.
					dpInfo.Srcs = append(dpInfo.Srcs, info.IdeInfo.Srcs...)
					dpInfo.SrcJars = append(dpInfo.SrcJars, info.IdeInfo.SrcJars...)
				}
			}
		})
	}
	if r.ravenwoodTestProperties.Instrumentation_for != nil {
		ctx.VisitDirectDepsProxyWithTag(instrumentationForTag, func(proxy android.ModuleProxy) {
			if info, ok := android.OtherModuleProvider(ctx, proxy, android.CommonModuleInfoProvider); ok {
				if info.IdeInfo != nil {
					// Only merge the SourceFiles and GeneratedSource fields because we only import the source files, but not other stuff.
					dpInfo.Srcs = append(dpInfo.Srcs, info.IdeInfo.Srcs...)
					dpInfo.SrcJars = append(dpInfo.SrcJars, info.IdeInfo.SrcJars...)
				}
			}
		})
	}

	raven := android.RavenwoodIdeInfo{
		TargetSdkVersion:    proptools.String(r.deviceProperties.Target_sdk_version),
		TargetSdkVersionInt: proptools.Int64Ptr(int64(r.TargetSdkVersion(ctx).FinalOrFutureInt())),
		TargetPackageName:   proptools.String(r.ravenwoodTestProperties.Instrumentation_target_package),
		Data:                r.data.Strings(),
	}
	dpInfo.Ravenwood = &raven
}

// This method is adapted from AndroidApp.aaptBuildActions() in app.go, with changes
// irrelevant to RavenwoodTest removed.
func (r *ravenwoodTest) aaptBuildActions(ctx android.ModuleContext) {
	usePlatformAPI := proptools.Bool(r.Module.deviceProperties.Platform_apis)
	if ctx.Module().(android.SdkContext).SdkVersion(ctx).Kind == android.SdkModule {
		usePlatformAPI = true
	}
	r.aapt.usesNonSdkApis = usePlatformAPI

	aconfigTextFilePaths := getAconfigFilePaths(ctx)

	r.aapt.buildActions(ctx,
		aaptBuildActionOptions{
			sdkContext:                     android.SdkContext(r),
			enforceDefaultTargetSdkVersion: true,
			forceNonFinalResourceIDs:       true,
			aconfigTextFiles:               aconfigTextFilePaths,
			usesLibrary:                    &r.usesLibrary,
		},
	)

	android.SetProvider(ctx, FlagsPackagesProvider, FlagsPackages{
		AconfigTextFiles: aconfigTextFilePaths,
	})

	// Add R classes into classpath
	if r.useResourceProcessorBusyBox(ctx) {
		// When building an app with ResourceProcessorBusyBox enabled ResourceProcessorBusyBox has already
		// created R.class files that provide IDs for resources in busybox/R.jar.  Pass that file in the
		// classpath when compiling everything else, and add it to the final classes jar.
		r.extraClasspathJars = append(r.extraClasspathJars, r.aapt.rJar)
		r.extraCombinedJars = append(r.extraCombinedJars, r.aapt.rJar)

		// We only need to set localRJar when using ResourceProcessorBusyBox because it generates a separate
		// R.jar that needs to be declared as a direct dependency for StrictDeps checks.
		r.localRJar = r.aapt.rJar
	} else {
		// When building an app without ResourceProcessorBusyBox the aapt2 rule creates R.srcjar containing
		// R.java files for the app's package and the packages from all transitive static android_library
		// dependencies.  Compile the srcjar alongside the rest of the sources.
		r.extraSrcJars = append(r.extraSrcJars, r.aapt.aaptSrcJar)
	}
}

type ravenwoodDataProperties struct {
	// The name of the subdirectory under the ravenwood runtime directory to install the files.
	Path string

	// The files to install.
	Srcs []string `android:"path,arch_variant"`
}

type ravenwoodLibgroupProperties struct {
	Libs []string

	Jni_libs proptools.Configurable[[]string]

	// We use this to copy various data files to the ravenwood runtime directory.
	Data []ravenwoodDataProperties

	// "ravenwood-runtime" uses it to specify "sub" runtimes,
	// which allows partially updating ravenwood-runtime without
	// rebuilding the downstream modules.
	Subruntimes []string

	// Subruntimes msut set it to "ravenwood-runtime" so that
	// the output files will be installed in "ravenwood-runtime/".
	Install_name *string
}

type ravenwoodLibgroup struct {
	android.ModuleBase
	// TODO(b/461815001): remove this and replace usage of WalkDepsProxy with
	//  VisitDirectDepsProxy and DepSets.
	blueprint.ModuleUsesIncrementalWalkDeps

	ravenwoodLibgroupProperties ravenwoodLibgroupProperties

	forceOSType   android.OsType
	forceArchType android.ArchType

	// Output file, unused, but it's needed by make.
	outputFileForMake android.ModuleOutPath
}

func ravenwoodLibgroupFactory() android.Module {
	module := &ravenwoodLibgroup{}
	module.AddProperties(&module.ravenwoodLibgroupProperties)

	android.InitAndroidArchModule(module, android.DeviceSupported, android.MultilibCommon)
	return module
}

// @auto-generate: gob
type ravenwoodLibgroupInfo struct {
	libs []string
}

var ravenwoodLibgroupInfoProvider = blueprint.NewMutatorProvider[ravenwoodLibgroupInfo]("deps")

func (r *ravenwoodLibgroup) InstallInTestcases() bool { return true }
func (r *ravenwoodLibgroup) InstallForceOS() (*android.OsType, *android.ArchType) {
	return &r.forceOSType, &r.forceArchType
}
func (r *ravenwoodLibgroup) TestSuites() []string {
	return []string{
		"general-tests",
		"ravenwood-tests",
	}
}

func (r *ravenwoodLibgroup) installName() string {
	return proptools.StringDefault(r.ravenwoodLibgroupProperties.Install_name, r.BaseModuleName())
}

func (r *ravenwoodLibgroup) DepsMutator(ctx android.BottomUpMutatorContext) {
	// Always depends on our underlying libs
	for _, lib := range r.ravenwoodLibgroupProperties.Libs {
		ctx.AddVariationDependencies(nil, ravenwoodLibContentTag, lib)
	}
	for _, lib := range r.ravenwoodLibgroupProperties.Jni_libs.GetOrDefault(ctx, nil) {
		ctx.AddVariationDependencies(ctx.Config().BuildOSTarget.Variations(), jniLibTag, lib)
	}
	for _, lib := range r.ravenwoodLibgroupProperties.Subruntimes {
		ctx.AddVariationDependencies(nil, ravenwoodLibSubruntimeTag, lib)
	}

	for _, data := range r.ravenwoodLibgroupProperties.Data {
		android.ExtractSourcesDeps(ctx, data.Srcs)
	}

	if r.Name() == ravenwoodRuntimeName {
		ctx.AddVariationDependencies(nil, allAconfigModuleTag, aconfig.AllAconfigModule)
	}

	android.SetProvider(ctx, ravenwoodLibgroupInfoProvider, ravenwoodLibgroupInfo{
		libs: r.ravenwoodLibgroupProperties.Libs,
	})
}

func (r *ravenwoodLibgroup) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	r.forceOSType = ctx.Config().BuildOS
	r.forceArchType = ctx.Config().BuildArch

	jniDepNames := make(map[string]bool)

	// We need to build subruntimes too, so collect their install files.
	var installDeps android.InstallPaths
	for _, subruntime := range ctx.GetDirectDepsProxyWithTag(ravenwoodLibSubruntimeTag) {
		jniDeps, ok := android.OtherModuleProvider(ctx, subruntime, ravenwoodLibgroupJniDepProvider)
		if ok {
			maps.Copy(jniDepNames, jniDeps.names)
		}
		for _, installFile := range android.GetInstallFiles(
			ctx, subruntime).InstallFiles {
			installDeps = append(installDeps, installFile)
		}
	}

	// Collect the JNI dependencies, including the transitive deps.
	jniLibs := collectTransitiveJniDeps(ctx)

	for _, jni := range jniLibs {
		jniDepNames[jni.name] = true
	}
	android.SetProvider(ctx, ravenwoodLibgroupJniDepProvider, ravenwoodLibgroupJniDepProviderInfo{
		names: jniDepNames,
	})

	var allInstalls android.InstallPaths
	allInstalls = append(allInstalls, installDeps...)

	install := func(to android.InstallPath, srcs ...android.Path) {
		for _, s := range srcs {
			allInstalls = append(allInstalls, ctx.InstallFile(to, s.Base(), s, installDeps...))
		}
	}

	// Install our runtime into expected location for packaging
	installPath := android.PathForModuleInstall(ctx, r.installName())
	for _, lib := range r.ravenwoodLibgroupProperties.Libs {
		libModule := ctx.GetDirectDepProxyWithTag(lib, ravenwoodLibContentTag)

		if libModule.IsNil() {
			reportMissing(ctx, lib)
			continue
		}
		if dep, ok := android.OtherModuleProvider(ctx, libModule, JavaInfoProvider); ok {
			if len(dep.ImplementationAndResourcesJars) > 1 {
				jarName := android.OutputFileForModule(ctx, libModule, "").Base()
				outputFile := android.PathForModuleOut(ctx, "combined", jarName)
				TransformJarsToJar(ctx, outputFile, "combine", dep.ImplementationAndResourcesJars,
					android.OptionalPath{}, false, nil, nil)
				install(installPath, outputFile)
			} else if len(dep.ImplementationAndResourcesJars) == 1 {
				install(installPath, dep.ImplementationAndResourcesJars[0])
			} else {
				reportMissing(ctx, lib)
			}
		} else {
			reportMissing(ctx, lib)
		}
	}

	soInstallPath := android.PathForModuleInstall(ctx, r.installName()).Join(ctx, getLibPath(r.forceArchType))
	for _, jniLib := range jniLibs {
		install(soInstallPath, jniLib.path)
	}

	for _, data := range r.ravenwoodLibgroupProperties.Data {
		dataInstallPath := installPath.Join(ctx, data.Path)
		dataSrcs := android.PathsForModuleSrc(ctx, data.Srcs)
		for _, file := range dataSrcs {
			install(dataInstallPath, file)
		}
	}

	// Copy aconfig flag storage files.
	if r.Name() == ravenwoodRuntimeName {
		allAconfigFound := false
		if allAconfig := ctx.GetDirectDepProxyWithTag(aconfig.AllAconfigModule, allAconfigModuleTag); !allAconfig.IsNil() {
			aadi, ok := android.OtherModuleProvider(ctx, allAconfig, aconfig.AllAconfigDeclarationsInfoProvider)
			if ok {
				// Binary proto file and the text proto.
				// We don't really use the text proto file, but having this would make debugging easier.
				install(installPath.Join(ctx, "aconfig/metadata/aconfig/etc"), aadi.ParsedFlagsFile, aadi.TextProtoFlagsFile)

				// The "new" storage files.
				install(installPath.Join(ctx, "aconfig/metadata/aconfig/maps"), aadi.StoragePackageMap, aadi.StorageFlagMap)
				install(installPath.Join(ctx, "aconfig/metadata/aconfig/boot"), aadi.StorageFlagVal, aadi.StorageFlagInfo)

				allAconfigFound = true
			}
		}
		if !allAconfigFound {
			reportMissing(ctx, aconfig.AllAconfigModule)
		}
	}

	android.SetProvider(ctx, android.TestSuiteInfoProvider, android.TestSuiteInfo{
		TestSuites: r.TestSuites(),
	})

	r.outputFileForMake = android.PathForModuleOut(ctx, "unused.txt")
	ctx.Build(pctx, android.BuildParams{
		Rule:      android.TouchRule,
		Output:    r.outputFileForMake,
		Implicits: allInstalls.Paths(),
	})
}

func (r *ravenwoodLibgroup) AndroidMkEntries() []android.AndroidMkEntries {
	return []android.AndroidMkEntries{android.AndroidMkEntries{
		Class: "ETC",
		// OutputFile is needed.
		OutputFile: android.OptionalPathForPath(r.outputFileForMake),
		ExtraEntries: []android.AndroidMkExtraEntriesFunc{
			func(ctx android.AndroidMkExtraEntriesContext, entries *android.AndroidMkEntries) {
				entries.SetBool("LOCAL_UNINSTALLABLE_MODULE", true)
			},
		},
	}}
}

// collectTransitiveJniDeps returns all JNI dependencies, including transitive
// ones, including NDK / stub libs. (Because Ravenwood has no "preinstalled" libraries)
func collectTransitiveJniDeps(ctx android.ModuleContext) []jniLib {
	libs, _ := collectJniDeps(ctx, true, false, nil)
	return libs
}
