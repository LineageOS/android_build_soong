// Copyright 2023 Google Inc. All rights reserved.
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

package aconfig

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"android/soong/android"

	"github.com/google/blueprint"
	"github.com/google/blueprint/proptools"
)

type AconfigReleaseConfigValue struct {
	ReleaseConfig string
	Values        []string `blueprint:"mutated"`
}

type DeclarationsModule struct {
	android.ModuleBase
	android.DefaultableModuleBase

	// Properties for "aconfig_declarations"
	properties struct {
		// aconfig files, relative to this Android.bp file
		Srcs proptools.Configurable[[]string] `android:"path"`

		// Release config flag package
		Package string

		// Values for release configs / RELEASE_ACONFIG_VALUE_SETS
		// The current release config is `ReleaseConfig: ""`, others
		// are from RELEASE_ACONFIG_EXTRA_RELEASE_CONFIGS.
		ReleaseConfigValues []AconfigReleaseConfigValue

		// Container(system/system_ext/vendor/apex) that this module belongs to
		Container string

		Group_declarations []string

		// Values for local overrides, strictly restricted to internal testing
		Values []string

		// The flags will only be repackaged if this prop is true.
		Exportable bool
	}
}

func DeclarationsFactory() android.Module {
	module := &DeclarationsModule{}

	android.InitAndroidModule(module)
	android.InitDefaultableModule(module)
	module.AddProperties(&module.properties)

	return module
}

type implicitValuesTagType struct {
	blueprint.BaseDependencyTag

	// The release config name for these values.
	// Empty string for the actual current release config.
	ReleaseConfig string
}

var implicitValuesTag = implicitValuesTagType{}

type groupDeclarationsTagType struct {
	blueprint.BaseDependencyTag
}

var groupDeclarationsTag = groupDeclarationsTagType{}

func (module *DeclarationsModule) DepsMutator(ctx android.BottomUpMutatorContext) {
	// Validate Properties
	if len(module.properties.Srcs.GetOrDefault(ctx, nil)) == 0 {
		ctx.PropertyErrorf("srcs", "missing source files")
		return
	}
	if len(module.properties.Package) == 0 {
		ctx.PropertyErrorf("package", "missing package property")
	}
	if len(module.properties.Container) == 0 {
		ctx.PropertyErrorf("container", "missing container property")
	}

	// Add a dependency on the aconfig_value_sets defined in
	// RELEASE_ACONFIG_VALUE_SETS, and add any aconfig_values that
	// match our package.
	valuesFromConfig := ctx.Config().ReleaseAconfigValueSets()
	if len(valuesFromConfig) > 0 {
		ctx.AddDependency(ctx.Module(), implicitValuesTag, valuesFromConfig...)
	}
	extraValueSetsMap := ctx.Config().ReleaseAconfigExtraReleaseConfigsValueSets()
	for _, rcName := range android.SortedKeys(extraValueSetsMap) {
		valueSets := extraValueSetsMap[rcName]
		if len(valueSets) > 0 {
			ctx.AddDependency(ctx.Module(), implicitValuesTagType{ReleaseConfig: rcName}, valueSets...)
		}
	}
	if len(module.properties.Group_declarations) > 0 {
		ctx.AddDependency(ctx.Module(), groupDeclarationsTag, module.properties.Group_declarations...)
	}
}

func joinAndPrefix(prefix string, values []string) string {
	var sb strings.Builder
	for _, v := range values {
		sb.WriteString(prefix)
		sb.WriteString(v)
	}
	return sb.String()
}

func optionalVariable(prefix string, value string) string {
	var sb strings.Builder
	if value != "" {
		sb.WriteString(prefix)
		sb.WriteString(value)
	}
	return sb.String()
}

// Assemble the actual filename.
// If `rcName` is not empty, then insert "-{rcName}" into the path before the
// file extension.
func assembleFileName(rcName, path string) string {
	if rcName == "" {
		return path
	}
	dir, file := filepath.Split(path)
	rcName = "-" + rcName
	ext := filepath.Ext(file)
	base := file[:len(file)-len(ext)]
	return dir + base + rcName + ext
}

func (module *DeclarationsModule) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	// Determine which release configs we are processing.
	//
	// We always process the current release config (empty string).
	// We may have been told to also create artifacts for some others.
	configs := append([]string{""}, ctx.Config().ReleaseAconfigExtraReleaseConfigs()...)
	slices.Sort(configs)

	values := make(map[string][]string)
	valuesFiles := make(map[string][]android.Path, 0)
	groupCaches := make(map[string][]android.Path)
	providerData := android.AconfigReleaseDeclarationsProviderData{
		Data: map[string]android.AconfigDeclarationsProviderData{},
	}
	ctx.VisitDirectDepsProxy(func(dep android.ModuleProxy) {
		depTag := ctx.OtherModuleDependencyTag(dep)
		if depData, ok := android.OtherModuleProvider(ctx, dep, valueSetProviderKey); ok {
			for _, config := range configs {
				tag := implicitValuesTagType{ReleaseConfig: config}
				if depTag == tag {
					paths, ok := depData.AvailablePackages[module.properties.Package]
					if ok {
						valuesFiles[config] = append(valuesFiles[config], paths...)
						for _, path := range paths {
							values[config] = append(values[config], path.String())
						}
					}
				}
			}
		}
		if depTag == groupDeclarationsTag {
			if depData, ok := android.OtherModuleProvider(ctx, dep, android.AconfigReleaseDeclarationsProviderKey); ok {
				for _, config := range configs {
					if data, ok := depData.Data[config]; ok {
						if data.Container != module.properties.Container {
							ctx.PropertyErrorf("group_declarations", "container %q does not match %q", data.Container, module.properties.Container)
						} else {
							groupCaches[config] = append(groupCaches[config], data.IntermediateCacheOutputPath)
						}
					}
				}
			}
		}
	})

	if len(module.properties.Values) > 0 {
		dir := ctx.ModuleDir()
		if !strings.HasPrefix(dir, "build/make/tools/aconfig") && !strings.HasPrefix(dir, "build/soong/aconfig") {
			ctx.PropertyErrorf("values", "The 'values' property is strictly restricted to aconfig internal testing and cannot be used in this directory.")
			return
		}
		localValues := android.PathsForModuleSrc(ctx, module.properties.Values)
		for _, config := range configs {
			valuesFiles[config] = append(valuesFiles[config], localValues...)
			for _, path := range localValues {
				values[config] = append(values[config], path.String())
			}
		}
	}

	for _, config := range configs {
		module.properties.ReleaseConfigValues = append(module.properties.ReleaseConfigValues, AconfigReleaseConfigValue{
			ReleaseConfig: config,
			Values:        values[config],
		})

		// Intermediate format
		declarationFiles := android.PathsForModuleSrc(ctx, module.properties.Srcs.GetOrDefault(ctx, nil))
		intermediateCacheFilePath := android.PathForModuleOut(ctx, assembleFileName(config, ctx.ModuleName()+".aconfig.pb"))
		var defaultPermission string
		defaultPermission = ctx.Config().ReleaseAconfigFlagDefaultPermission()
		if config != "" {
			if confPerm, ok := ctx.Config().GetBuildFlag("RELEASE_ACONFIG_FLAG_DEFAULT_PERMISSION_" + config); ok {
				defaultPermission = confPerm
			}
		}

		forceReadOnly := ctx.Config().GetBuildFlagBool("RELEASE_CONFIG_FORCE_READ_ONLY")
		// The build flag (RELEASE_ACONFIG_REQUIRE_ALL_READ_ONLY) is the negation of the aconfig flag
		// (allow-read-write) for historical reasons.
		allowReadWrite := !ctx.Config().GetBuildFlagBool("RELEASE_ACONFIG_REQUIRE_ALL_READ_ONLY")

		inputFiles := make([]android.Path, len(declarationFiles))
		copy(inputFiles, declarationFiles)
		inputFiles = append(inputFiles, valuesFiles[config]...)
		inputFiles = append(inputFiles, groupCaches[config]...)
		mainlineBetaNamespaceConfig := ctx.Config().ReleaseMainlineBetaNamespaceConfig()
		if mainlineBetaNamespaceConfig != "" {
			inputFiles = append(inputFiles, android.PathForSource(ctx, mainlineBetaNamespaceConfig))
		}
		args := map[string]string{
			"release_version":                ctx.Config().ReleaseVersion(),
			"package":                        module.properties.Package,
			"declarations":                   android.JoinPathsWithPrefix(declarationFiles, "--declarations "),
			"values":                         joinAndPrefix(" --values ", values[config]),
			"default-permission":             optionalVariable(" --default-permission ", defaultPermission),
			"allow-read-write":               optionalVariable(" --allow-read-write ", strconv.FormatBool(allowReadWrite)),
			"mainline-beta-namespace-config": optionalVariable(" --mainline-beta-namespace-config ", mainlineBetaNamespaceConfig),
			"force-read-only":                optionalVariable(" --force-read-only ", strconv.FormatBool(forceReadOnly)),
			"group_caches":                   android.JoinPathsWithPrefix(groupCaches[config], "--group-cache "),
		}
		if len(module.properties.Container) > 0 {
			args["container"] = "--container " + module.properties.Container
		}
		ctx.Build(pctx, android.BuildParams{
			Rule:        aconfigRule,
			Output:      intermediateCacheFilePath,
			Inputs:      inputFiles,
			Description: "aconfig_declarations",
			Args:        args,
		})

		if config == "" {
			ctx.SetOutputFiles(android.Paths{intermediateCacheFilePath}, "")
		}

		intermediateDumpFilePath := android.PathForModuleOut(ctx, assembleFileName(config, "aconfig-flags.txt"))
		ctx.Build(pctx, android.BuildParams{
			Rule:        aconfigTextRule,
			Output:      intermediateDumpFilePath,
			Inputs:      android.Paths{intermediateCacheFilePath},
			Description: "aconfig_text",
		})

		providerData.Data[config] = android.AconfigDeclarationsProviderData{
			Package:                     module.properties.Package,
			Container:                   module.properties.Container,
			Exportable:                  module.properties.Exportable,
			IntermediateCacheOutputPath: intermediateCacheFilePath,
			IntermediateDumpOutputPath:  intermediateDumpFilePath,
			Srcs:                        declarationFiles,
		}
	}
	android.SetProvider(ctx, android.AconfigDeclarationsProviderKey, providerData.Data[""])
	android.SetProvider(ctx, android.AconfigReleaseDeclarationsProviderKey, providerData)
}
