// Copyright 2018 Google Inc. All rights reserved.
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
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/google/blueprint/pathtools"
	"github.com/google/blueprint/proptools"

	"android/soong/android"
	"android/soong/genrule"
)

func init() {
	RegisterPrebuiltApisBuildComponents(android.InitRegistrationContext)
}

func RegisterPrebuiltApisBuildComponents(ctx android.RegistrationContext) {
	ctx.RegisterModuleType("prebuilt_apis", PrebuiltApisFactory)
}

type prebuiltApisProperties struct {
	// list of api version directories
	Api_dirs []string

	// Directory containing finalized api txt files for extension versions.
	// Extension versions higher than the base sdk extension version will
	// be assumed to be finalized later than all Api_dirs.
	Extensions_dir *string

	// The sdk_version of java_import modules generated based on jar files.
	// Defaults to "current"
	Imports_sdk_version *string

	// If set to true, compile dex for java_import modules. Defaults to false.
	Imports_compile_dex *bool
}

type prebuiltApis struct {
	android.ModuleBase
	properties prebuiltApisProperties
}

func (module *prebuiltApis) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	// no need to implement
}

// parsePrebuiltPath parses the relevant variables out of a variety of paths, e.g.
// <version>/<scope>/<module>.jar
// <version>/<scope>/api/<module>.txt
// *Note when using incremental platform API, <version> may be of the form MM.m where MM is the
// API level and m is an incremental release, otherwise <version> is a single integer corresponding to the API level only.
// extensions/<version>/<scope>/<module>.jar
// extensions/<version>/<scope>/api/<module>.txt
func parsePrebuiltPath(ctx android.LoadHookContext, p string) (module string, version string, scope string) {
	elements := strings.Split(p, "/")

	scopeIdx := len(elements) - 2
	if elements[scopeIdx] == "api" {
		scopeIdx--
	}
	scope = elements[scopeIdx]
	if scope != "core" && scope != "public" && scope != "system" && scope != "test" && scope != "module-lib" && scope != "system-server" {
		ctx.ModuleErrorf("invalid scope %q found in path: %q", scope, p)
		return
	}
	version = elements[scopeIdx-1]

	module = strings.TrimSuffix(path.Base(p), path.Ext(p))
	return
}

// parseFinalizedPrebuiltPath extracts the module name, API level, and scope from a path
// like "37.0/public/api/foo.txt". It returns "foo", an ApiLevel for "37.0", and "public".
func parseFinalizedPrebuiltPath(ctx android.LoadHookContext, p string) (module string, apiLevel android.ApiLevel, scope string) {
	module, v, scope := parsePrebuiltPath(ctx, p)
	var err error
	apiLevel, err = android.ApiLevelFromUserWithConfig(ctx.Config(), v)
	if err != nil {
		ctx.ModuleErrorf("Unable to read version for prebuilt api '%v': %v", v, err)
		return
	}
	return
}

// parseFinalizedExtensionPrebuiltPath extracts the module name, extension version, and scope from a path
// like "extensions/22/public/api/foo.txt". It returns "foo", 22, and "public".
func parseFinalizedExtensionPrebuiltPath(ctx android.LoadHookContext, p string) (module string, extVersion int, scope string) {
	module, v, scope := parsePrebuiltPath(ctx, p)
	var err error
	extVersion, err = strconv.Atoi(v)
	if err != nil {
		ctx.ModuleErrorf("Unable to parse extension version %q: %v", v, err)
	}
	return
}

func prebuiltApiModuleName(moduleName, module, scope, version string) string {
	return fmt.Sprintf("%s_%s_%s_%s", moduleName, scope, version, module)
}
func createImport(mctx android.LoadHookContext, module, scope, version, path, sdkVersion string, compileDex bool) {
	props := struct {
		Name        *string
		Jars        []string
		Sdk_version *string
		Installable *bool
		Compile_dex *bool
	}{
		Name:        proptools.StringPtr(prebuiltApiModuleName(mctx.ModuleName(), module, scope, version)),
		Jars:        []string{path},
		Sdk_version: proptools.StringPtr(sdkVersion),
		Installable: proptools.BoolPtr(false),
		Compile_dex: proptools.BoolPtr(compileDex),
	}
	mctx.CreateModule(ImportFactory, &props)
}

func createApiModule(mctx android.LoadHookContext, name string, path string) {
	genruleProps := struct {
		Name *string
		Srcs []string
		Out  []string
		Cmd  *string
	}{}
	genruleProps.Name = proptools.StringPtr(name)
	genruleProps.Srcs = []string{path}
	genruleProps.Out = []string{name}
	genruleProps.Cmd = proptools.StringPtr("cp $(in) $(out)")
	mctx.CreateModule(genrule.GenRuleFactory, &genruleProps)
}

func createCombinedApiFilegroupModule(mctx android.LoadHookContext, name string, srcs []string) {
	filegroupProps := struct {
		Name *string
		Srcs []string
	}{}
	filegroupProps.Name = proptools.StringPtr(name)

	var transformedSrcs []string
	for _, src := range srcs {
		transformedSrcs = append(transformedSrcs, ":"+src)
	}
	filegroupProps.Srcs = transformedSrcs
	mctx.CreateModule(android.FileGroupFactory, &filegroupProps)
}

func createLatestApiModuleExtensionVersionFile(mctx android.LoadHookContext, name string, version string) {
	genruleProps := struct {
		Name *string
		Srcs []string
		Out  []string
		Cmd  *string
	}{}
	genruleProps.Name = proptools.StringPtr(name)
	genruleProps.Out = []string{name}
	genruleProps.Cmd = proptools.StringPtr("echo " + version + " > $(out)")
	mctx.CreateModule(genrule.GenRuleFactory, &genruleProps)
}

func createEmptyFile(mctx android.LoadHookContext, name string) {
	props := struct {
		Name *string
		Cmd  *string
		Out  []string
	}{}
	props.Name = proptools.StringPtr(name)
	props.Out = []string{name}
	props.Cmd = proptools.StringPtr("touch $(genDir)/" + name)
	mctx.CreateModule(genrule.GenRuleFactory, &props)
}

// globApiDirs collects all the files in all api_dirs and all scopes that match the given glob, e.g. '*.jar' or 'api/*.txt'.
// <api-dir>/<scope>/<glob> for all api-dir and scope.
func globApiDirs(mctx android.LoadHookContext, p *prebuiltApis, api_dir_glob string) []string {
	var files []string
	for _, apiver := range p.properties.Api_dirs {
		files = append(files, globScopeDir(mctx, apiver, api_dir_glob)...)
	}
	return files
}

// globExtensionDirs collects all the files under the extension dir (for all versions and scopes) that match the given glob
// <extension-dir>/<version>/<scope>/<glob> for all version and scope.
func globExtensionDirs(mctx android.LoadHookContext, p *prebuiltApis, extension_dir_glob string) []string {
	// <extensions-dir>/<num>/<extension-dir-glob>
	return globScopeDir(mctx, *p.properties.Extensions_dir+"/*", extension_dir_glob)
}

// globScopeDir collects all the files in the given subdir across all scopes that match the given glob, e.g. '*.jar' or 'api/*.txt'.
// <subdir>/<scope>/<glob> for all scope.
func globScopeDir(mctx android.LoadHookContext, subdir string, subdir_glob string) []string {
	var files []string
	dir := mctx.ModuleDir() + "/" + subdir
	for _, scope := range []string{"public", "system", "test", "core", "module-lib", "system-server"} {
		glob := fmt.Sprintf("%s/%s/%s", dir, scope, subdir_glob)
		vfiles, err := mctx.Glob(pathtools.GlobArgs{Pattern: glob})
		if err != nil {
			mctx.ModuleErrorf("failed to glob %s files under %q: %s", subdir_glob, dir+"/"+scope, err)
		}
		files = append(files, vfiles...)
	}
	for i, f := range files {
		files[i] = strings.TrimPrefix(f, mctx.ModuleDir()+"/")
	}
	return files
}

func prebuiltSdkStubs(mctx android.LoadHookContext, p *prebuiltApis) {
	// <apiver>/<scope>/<module>.jar
	files := globApiDirs(mctx, p, "*.jar")

	sdkVersion := proptools.StringDefault(p.properties.Imports_sdk_version, "current")
	compileDex := proptools.BoolDefault(p.properties.Imports_compile_dex, false)

	for _, f := range files {
		// create a Import module for each jar file
		module, apiLevel, scope := parseFinalizedPrebuiltPath(mctx, f)
		version := apiLevel.GetSdkVersion()
		createImport(mctx, module, scope, version, f, sdkVersion, compileDex)

		if module == "core-for-system-modules" {
			createSystemModules(mctx, version, scope)
		}
	}
}

func createSystemModules(mctx android.LoadHookContext, version, scope string) {
	props := struct {
		Name *string
		Libs []string
	}{}
	props.Name = proptools.StringPtr(prebuiltApiModuleName(mctx.ModuleName(), "system_modules", scope, version))
	props.Libs = append(props.Libs, prebuiltApiModuleName(mctx.ModuleName(), "core-for-system-modules", scope, version))

	mctx.CreateModule(systemModulesImportFactory, &props)
}

func PrebuiltApiModuleName(module, scope, version string) string {
	return module + ".api." + scope + "." + version
}

func PrebuiltApiCombinedModuleName(module, scope, version string) string {
	return module + ".api.combined." + scope + "." + version
}

func prebuiltApiFiles(mctx android.LoadHookContext, p *prebuiltApis) {
	// <apiver>/<scope>/api/<module>.txt
	apiLevelFiles := globApiDirs(mctx, p, "api/*.txt")
	if len(apiLevelFiles) == 0 {
		mctx.ModuleErrorf("no api file found under %q", mctx.ModuleDir())
	}

	// Create modules for all (<module>, <scope, <version>) triplets,
	for _, f := range apiLevelFiles {
		module, apiLevel, scope := parseFinalizedPrebuiltPath(mctx, f)
		createApiModule(mctx, PrebuiltApiModuleName(module, scope, apiLevel.GetSdkVersion()), f)
	}

	// Honor release flags to limit the selected versions of API files.
	// Previously, .latest targets always pointed to the absolute latest version.
	sdkVersionFull := mctx.Config().PlatformSdkVersionFull()
	applySdkLimit := sdkVersionFull != ""
	var maxApiLevel android.ApiLevel
	if applySdkLimit {
		maxApiLevel = android.ApiLevelFrom(mctx, sdkVersionFull)
		if maxApiLevel.IsInvalid() {
			mctx.ModuleErrorf("Failed to parse PlatformSdkVersionFull %q", sdkVersionFull)
			return
		}
	}
	maxExtVer := mctx.Config().PlatformSdkExtensionVersion()

	// Figure out the latest version of each module/scope
	type latestApiInfo struct {
		module, scope, path string
		apiLevel            android.ApiLevel
		extVersion          int
		isExtensionApiFile  bool
	}

	// Track all discovered modules to ensure they all have .latest targets,
	// even if they are completely filtered out, due to the current release configuration.
	allDiscoveredModules := make(map[string]bool)

	// Finds the highest platform SDK version for each module/scope
	// that is at most the limit specified by PlatformSdkVersionFull.
	getLatestSdk := func(files []string) map[string]latestApiInfo {
		m := make(map[string]latestApiInfo)
		for _, f := range files {
			module, apiLevel, scope := parseFinalizedPrebuiltPath(mctx, f)
			if strings.HasSuffix(module, "incompatibilities") {
				continue
			}
			key := module + "." + scope
			allDiscoveredModules[key] = true

			if applySdkLimit && apiLevel.GreaterThan(maxApiLevel) {
				continue
			}

			info, exists := m[key]
			if !exists || apiLevel.GreaterThan(info.apiLevel) {
				m[key] = latestApiInfo{module, scope, f, apiLevel, 0, false}
			}
		}
		return m
	}

	// Finds the highest extension version for each module/scope
	// that is at most the limit specified by PlatformSdkExtensionVersion.
	getLatestExtension := func(files []string) map[string]latestApiInfo {
		m := make(map[string]latestApiInfo)
		for _, f := range files {
			module, extVersion, scope := parseFinalizedExtensionPrebuiltPath(mctx, f)
			if strings.HasSuffix(module, "incompatibilities") {
				continue
			}
			key := module + "." + scope
			allDiscoveredModules[key] = true

			if extVersion > maxExtVer {
				continue
			}

			info, exists := m[key]
			if !exists || extVersion > info.extVersion {
				m[key] = latestApiInfo{module, scope, f, android.NoneApiLevel, extVersion, true}
			}
		}
		return m
	}

	latest := getLatestSdk(apiLevelFiles)
	if p.properties.Extensions_dir != nil {
		extensionApiFiles := globExtensionDirs(mctx, p, "api/*.txt")
		for k, v := range getLatestExtension(extensionApiFiles) {
			if _, exists := latest[k]; !exists {
				mctx.ModuleErrorf("Module %v finalized for extension %d but never during an API level; likely error", v.module, v.extVersion)
			}
			// The extension version is always at least as new as the last sdk int version (potentially identical)
			latest[k] = v
		}
	}

	// Now handle modules discovered but completely filtered out.
	for k := range allDiscoveredModules {
		if _, exists := latest[k]; !exists {
			parts := strings.Split(k, ".")
			module := parts[0]
			scope := parts[1]
			name := PrebuiltApiModuleName(module, scope, "latest")
			createEmptyFile(mctx, name)

			// Add a dummy entry so it gets processed in the loops below
			latest[k] = latestApiInfo{module, scope, "", android.NoneApiLevel, 0, false}
		}
	}

	// Sort the keys in order to make build.ninja stable
	sortedLatestKeys := android.SortedKeys(latest)

	for _, k := range sortedLatestKeys {
		info := latest[k]
		name := PrebuiltApiModuleName(info.module, info.scope, "latest")
		latestExtensionVersionModuleName := PrebuiltApiModuleName(info.module, info.scope, "latest.extension_version")

		if info.path == "" {
			// Module discovered but completely filtered out by flags.
			// Write "0" to signal it is not available.
			createLatestApiModuleExtensionVersionFile(mctx, latestExtensionVersionModuleName, "0")
			continue
		}

		if info.isExtensionApiFile {
			// Module is an extension API. Write the extension version.
			createLatestApiModuleExtensionVersionFile(mctx, latestExtensionVersionModuleName, strconv.Itoa(info.extVersion))
		} else {
			// Module is a platform API. Write "-1" to indicate it's not an extension.
			createLatestApiModuleExtensionVersionFile(mctx, latestExtensionVersionModuleName, "-1")
		}
		createApiModule(mctx, name, info.path)
	}

	// Create incompatibilities tracking files for all modules.
	incompatibilities := make(map[string]bool)
	files := globScopeDir(mctx, "dev", "api/*incompatibilities.txt")
	for _, f := range files {
		filename, _, scope := parsePrebuiltPath(mctx, f)
		referencedModule := strings.TrimSuffix(filename, "-incompatibilities")

		createApiModule(mctx, PrebuiltApiModuleName(referencedModule+"-incompatibilities", scope, "latest"), f)

		incompatibilities[referencedModule+"."+scope] = true
	}
	// Create empty incompatibilities files for remaining modules
	// If the incompatibility module has been created, create a corresponding combined module
	for _, k := range sortedLatestKeys {
		if _, ok := incompatibilities[k]; !ok {
			createEmptyFile(mctx, PrebuiltApiModuleName(latest[k].module+"-incompatibilities", latest[k].scope, "latest"))
		}
	}

	// Create combined latest api and removed api files modules.
	// The combined modules list all api files of the api scope and its subset api scopes.
	for _, k := range sortedLatestKeys {
		info := latest[k]
		name := PrebuiltApiCombinedModuleName(info.module, info.scope, "latest")

		// Iterate until the currentApiScope does not extend any other api scopes
		// i.e. is not a superset of any other api scopes
		// the relationship between the api scopes is defined in java/sdk_library.go
		var srcs []string
		currentApiScope := scopeByName[info.scope]
		for currentApiScope != nil {
			if _, ok := latest[fmt.Sprintf("%s.%s", info.module, currentApiScope.name)]; ok {
				srcs = append(srcs, PrebuiltApiModuleName(info.module, currentApiScope.name, "latest"))
			}
			currentApiScope = currentApiScope.extends
		}

		// srcs is currently listed in the order from the widest api scope to the narrowest api scopes
		// e.g. module lib -> system -> public
		// In order to pass the files in metalava from the narrowest api scope to the widest api scope,
		// the list has to be reversed.
		android.ReverseSliceInPlace(srcs)
		createCombinedApiFilegroupModule(mctx, name, srcs)
	}
}

func createPrebuiltApiModules(mctx android.LoadHookContext) {
	if p, ok := mctx.Module().(*prebuiltApis); ok {
		prebuiltApiFiles(mctx, p)
		prebuiltSdkStubs(mctx, p)
	}
}

// prebuilt_apis is a meta-module that generates modules for all API txt files
// found under the directory where the Android.bp is located.
// Specifically, an API file located at ./<ver>/<scope>/api/<module>.txt
// generates a module named <module>-api.<scope>.<ver>.
//
// It also creates <module>-api.<scope>.latest for the latest <ver>.
//
// Similarly, it generates a java_import for all API .jar files found under the
// directory where the Android.bp is located. Specifically, an API file located
// at ./<ver>/<scope>/api/<module>.jar generates a java_import module named
// <prebuilt-api-module>_<scope>_<ver>_<module>, and for SDK versions >= 30
// a java_system_modules module named
// <prebuilt-api-module>_public_<ver>_system_modules
func PrebuiltApisFactory() android.Module {
	module := &prebuiltApis{}
	module.AddProperties(&module.properties)
	android.InitAndroidModule(module)
	android.AddLoadHook(module, createPrebuiltApiModules)
	return module
}
