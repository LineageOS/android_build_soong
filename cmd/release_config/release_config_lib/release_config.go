// Copyright 2024 Google Inc. All rights reserved.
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

package release_config_lib

import (
	"bytes"
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	rc_proto "android/soong/cmd/release_config/release_config_proto"

	"google.golang.org/protobuf/proto"
)

// One directory's contribution to the a release config.
type ReleaseConfigContribution struct {
	// Path of the file providing this config contribution.
	path string

	// The index of the config directory where this release config
	// contribution was declared.
	// Flag values cannot be set in a location with a lower index.
	DeclarationIndex int

	// Protobufs relevant to the config.
	proto rc_proto.ReleaseConfig

	// Quick access to FlagValues based on flag name.
	FlagValues map[string]*FlagValue

	// The parsed aconfig_value_set module name from aconfig/{name}/Android.bp in the same directory.
	AconfigValueSetName string
}

// A generated release config.
type ReleaseConfig struct {
	// the Name of the release config
	Name string

	// The index of the config directory where this release config was
	// first declared.
	// Flag values cannot be set in a location with a lower index.
	DeclarationIndex int

	// What contributes to this config.
	Contributions []*ReleaseConfigContribution

	// Aliases for this release
	OtherNames []string

	// The names of release configs that we inherit
	InheritNames []string

	// map of InheritNames
	inheritNamesMap map[string]bool

	// True if this release config only allows inheritance and aconfig flag
	// overrides. Build flag value overrides are an error.
	AconfigFlagsOnly bool

	// True if this release config is not allowed as TARGET_RELEASE.
	DisallowLunchUse bool

	// Unmarshalled flag artifacts
	FlagArtifacts FlagArtifacts

	// Flags with no declaration that have value overrides.
	// This is used by `build-flag` to indicate that there are flag
	// values, but they are being ignored.
	IgnoredFlags map[string]bool

	// Generated release config
	ReleaseConfigArtifact *rc_proto.ReleaseConfigArtifact

	// We have begun compiling this release config.
	compileInProgress bool

	// Partitioned artifacts for {partition}/etc/build_flags.json
	PartitionBuildFlags map[string]*rc_proto.FlagArtifacts

	// Prior stage(s) for flag advancement (during development).
	// Once a flag has met criteria in a prior stage, it can advance to this one.
	PriorStagesMap map[string]bool

	// Set of files and glob patterns used/visited during execution.
	UsedFiles map[string]bool

	// What type of release config is this?  This should never be
	// ReleaseConfigType_CONFIG_TYPE_UNSPECIFIED.
	ReleaseConfigType rc_proto.ReleaseConfigType
}

// If true, this is a proper release config that can be used in "lunch".
func (config *ReleaseConfig) isConfigListable() bool {
	// Do not list disallowed release configs.
	if config.DisallowLunchUse {
		return false
	}
	// Logic based on ReleaseConfigType.
	switch config.ReleaseConfigType {
	case rc_proto.ReleaseConfigType_RELEASE_CONFIG:
		return true
	}

	return false
}

// If true, this ReleaseConfigType may only inherit from a ReleaseConfig of the
// same ReleaseConfigType.
var ReleaseConfigInheritanceDenyMap = map[rc_proto.ReleaseConfigType]bool{
	rc_proto.ReleaseConfigType_BUILD_VARIANT: true,
}

func ReleaseConfigContributionFactory(fUsage *FileUsageContext, protoPath string, dirIndex int) (rcc *ReleaseConfigContribution, err error) {
	rcc = &ReleaseConfigContribution{
		path:             protoPath,
		DeclarationIndex: dirIndex,
		FlagValues:       make(map[string]*FlagValue),
	}
	if protoPath == "" {
		return rcc, nil
	}
	if err = LoadMessage(fUsage, protoPath, &rcc.proto); err != nil {
		return nil, err
	}

	switch {
	case rcc.proto.Name == nil:
		return nil, fmt.Errorf("%s does not specify name", protoPath)
	case fmt.Sprintf("%s.textproto", *rcc.proto.Name) != filepath.Base(protoPath):
		return nil, fmt.Errorf("%s incorrectly declares release config %s", protoPath, *rcc.proto.Name)
	}

	// Provide a default value for ReleaseConfigType if not specified.
	if rcc.proto.ReleaseConfigType == nil {
		if *rcc.proto.Name == "root" {
			rcc.proto.ReleaseConfigType = rc_proto.ReleaseConfigType_EXPLICIT_INHERITANCE_CONFIG.Enum()
		} else {
			rcc.proto.ReleaseConfigType = rc_proto.ReleaseConfigType_RELEASE_CONFIG.Enum()
		}
	}
	return rcc, nil
}

func ReleaseConfigFactory(name string, index int) (c *ReleaseConfig) {
	return &ReleaseConfig{
		Name:             name,
		DeclarationIndex: index,
		IgnoredFlags:     make(map[string]bool),
		PriorStagesMap:   make(map[string]bool),
		inheritNamesMap:  make(map[string]bool),
		UsedFiles:        make(map[string]bool),
	}
}

func (config *ReleaseConfig) RecordUsedFile(path string) {
	if path != "" {
		config.UsedFiles[filepath.Clean(path)] = true
	}
}

func (config *ReleaseConfig) InheritConfig(iConfig *ReleaseConfig) error {
	if config.ReleaseConfigType != iConfig.ReleaseConfigType && ReleaseConfigInheritanceDenyMap[config.ReleaseConfigType] {
		return fmt.Errorf("Release config %s (type '%s') cannot inherit from %s (type '%s')",
			config.Name, config.ReleaseConfigType, iConfig.Name, iConfig.ReleaseConfigType)
	}
	// If we inherit from a release config which is aconfig_flags_only, then we are aconfig_flags_only.
	config.AconfigFlagsOnly = config.AconfigFlagsOnly || iConfig.AconfigFlagsOnly
	for _, fa := range iConfig.FlagArtifacts {
		name := *fa.FlagDeclaration.Name
		myFa, ok := config.FlagArtifacts[name]
		if !ok {
			return fmt.Errorf("Could not inherit flag %s from %s", name, iConfig.Name)
		}
		if fa.Redacted {
			myFa.Redact()
		}
		switch *myFa.FlagDeclaration.Workflow {
		case rc_proto.Workflow_MANUAL_NO_INHERIT:
			// Flag values for this flag are not inherited.
			continue
		}
		if name == "RELEASE_ACONFIG_VALUE_SETS" {
			// If there is a value assigned, add the trace.
			if len(fa.Value.GetStringValue()) > 0 {
				myFa.Traces = append(myFa.Traces, fa.Traces...)
				myFa.Value = &rc_proto.Value{Val: &rc_proto.Value_StringValue{
					myFa.Value.GetStringValue() + " " + fa.Value.GetStringValue()}}
			}
		} else if len(fa.Traces) > 1 {
			// A value was assigned. Set our value.
			myFa.Traces = append(myFa.Traces, fa.Traces[1:]...)
			myFa.Value = fa.Value
		}
	}
	for path := range iConfig.UsedFiles {
		config.RecordUsedFile(path)
	}
	maps.Copy(config.IgnoredFlags, iConfig.IgnoredFlags)
	return nil
}

func (config *ReleaseConfig) GenerateReleaseConfig(configs *ReleaseConfigs) error {
	if config.compileInProgress {
		return fmt.Errorf("Loop detected for release config %s", config.Name)
	}
	config.compileInProgress = true
	defer func() {
		config.compileInProgress = false
	}()
	if config.ReleaseConfigArtifact != nil {
		return nil
	}
	for _, m := range configs.ReleaseConfigMaps {
		config.RecordUsedFile(m.path)
		dir := filepath.Dir(m.path)
		config.RecordUsedFile(filepath.Join(dir, "flag_declarations", "*.textproto"))
	}
	for _, confDir := range configs.configDirs {
		config.RecordUsedFile(filepath.Join(confDir, "flag_values", config.Name, "*.textproto"))
	}

	isRoot := config.Name == "root"

	// Is this a build-prefix release config, such as 'ap3a'?
	isBuildPrefix, err := regexp.MatchString("^[a-z][a-z][0-9][0-9a-z]$", config.Name)
	if err != nil {
		return err
	}
	// Start with only the flag declarations.
	config.FlagArtifacts = configs.FlagArtifacts.Clone()
	releaseAconfigValueSets := config.FlagArtifacts["RELEASE_ACONFIG_VALUE_SETS"]
	releasePlatformVersion := config.FlagArtifacts["RELEASE_PLATFORM_VERSION"]

	// Generate any configs we need to inherit.  This will detect loops in
	// the config.
	contributionsToApply := []*ReleaseConfigContribution{}
	myInherits := []string{}
	myInheritsSet := make(map[string]bool)
	if config.ReleaseConfigType == rc_proto.ReleaseConfigType_RELEASE_CONFIG {
		if _, err = configs.GetReleaseConfigStrict("root"); err == nil {
			config.InheritNames = append([]string{"root"}, config.InheritNames...)
		}
	}
	for _, inherit := range config.InheritNames {
		if _, ok := myInheritsSet[inherit]; ok {
			continue
		}
		if isBuildPrefix && configs.Aliases[inherit] != nil {
			return fmt.Errorf("%s cannot inherit from alias %s", config.Name, inherit)
		}
		myInherits = append(myInherits, inherit)
		myInheritsSet[inherit] = true
		// TODO: there are some configs that rely on vgsbr being
		// present on branches where it isn't. Once the broken configs
		// are fixed, we can be more strict.  In the meantime, they
		// will wind up inheriting `trunk_staging` instead of the
		// non-existent (alias) that they reference today.  Once fixed,
		// this becomes:
		//    iConfig, err := configs.GetReleaseConfigStrict(inherit)
		iConfig, err := configs.GetReleaseConfig(inherit)
		if err != nil {
			return err
		}
		err = config.InheritConfig(iConfig)
		if err != nil {
			return err
		}
	}

	contributionsToApply = append(contributionsToApply, config.Contributions...)

	workflowManual := rc_proto.Workflow(rc_proto.Workflow_MANUAL)
	myDirsMap := make(map[int]bool)
	myValueDirsMap := make(map[int]bool)
	if isBuildPrefix && releasePlatformVersion != nil {
		if MarshalValue(releasePlatformVersion.Value) != strings.ToUpper(config.Name) {
			value := FlagValue{
				path: config.Contributions[0].path,
				proto: rc_proto.FlagValue{
					Name:  releasePlatformVersion.FlagDeclaration.Name,
					Value: UnmarshalValue(strings.ToUpper(config.Name)),
				},
			}
			if err := releasePlatformVersion.UpdateValue(value); err != nil {
				return err
			}
		}
	}
	for _, contrib := range contributionsToApply {
		if contrib.path != "" {
			config.RecordUsedFile(contrib.path)
		}
		contribAconfigValueSets := []string{}
		// Gather the aconfig_value_sets from this contribution, allowing duplicates for simplicity.
		for _, v := range contrib.proto.AconfigValueSets {
			contribAconfigValueSets = append(contribAconfigValueSets, v)
		}
		contribAconfigValueSetsString := strings.Join(contribAconfigValueSets, " ")
		releaseAconfigValueSets.Value = &rc_proto.Value{Val: &rc_proto.Value_StringValue{
			releaseAconfigValueSets.Value.GetStringValue() + " " + contribAconfigValueSetsString}}
		releaseAconfigValueSets.Traces = append(
			releaseAconfigValueSets.Traces,
			&rc_proto.Tracepoint{
				Source: proto.String(contrib.path),
				Value:  &rc_proto.Value{Val: &rc_proto.Value_StringValue{contribAconfigValueSetsString}},
			})

		for _, priorStage := range contrib.proto.PriorStages {
			config.PriorStagesMap[priorStage] = true
		}
		myDirsMap[contrib.DeclarationIndex] = true
		// This path *could* provide a value for this release config.
		myValueDirsMap[contrib.DeclarationIndex] = true
		if config.AconfigFlagsOnly {
			// AconfigFlagsOnly allows very very few build flag values, all of them are part of aconfig flags.
			allowedFlags := map[string]bool{
				"RELEASE_ACONFIG_EXTRA_RELEASE_CONFIGS": true,
			}
			for _, fv := range contrib.FlagValues {
				if !allowedFlags[*fv.proto.Name] {
					return fmt.Errorf("%s does not allow build flag overrides", config.Name)
				}
			}
		}
		for _, value := range contrib.FlagValues {
			name := *value.proto.Name
			fa, ok := config.FlagArtifacts[name]
			if !ok {
				// b/450252549: Ignore flag values where the flag declaration has been deleted.
				configs.IgnoredFlags[name] = true
				continue
			}
			// Record that flag declarations from fa.DeclarationIndex were included in this release config.
			myDirsMap[fa.DeclarationIndex] = true
			// Do not set myValueDirsMap, since it just records that we *could* provide values here.
			if fa.DeclarationIndex > contrib.DeclarationIndex {
				// Setting location is to the left of declaration.
				return fmt.Errorf("Setting value for flag %s (declared in %s) not allowed in %s\n",
					name, filepath.Dir(configs.ReleaseConfigMaps[fa.DeclarationIndex].path), value.path)
			}
			if isRoot && *fa.FlagDeclaration.Workflow != workflowManual {
				// The "root" release config can only contain workflow: MANUAL flags.
				return fmt.Errorf("Setting value for non-MANUAL flag %s is not allowed in %s", name, value.path)
			}
			switch *fa.FlagDeclaration.Workflow {
			case rc_proto.Workflow_MANUAL_BUILD_VARIANT_PLUS:
				// These can be set in either RELEASE_CONFIG or BUILD_VARIANT release configs.
				if config.ReleaseConfigType != rc_proto.ReleaseConfigType_BUILD_VARIANT &&
					config.ReleaseConfigType != rc_proto.ReleaseConfigType_RELEASE_CONFIG {
					return fmt.Errorf("Setting value for BUILD_VARIANT flag %s is not allowed in %s", name, value.path)
				}
			case rc_proto.Workflow_MANUAL_BUILD_VARIANT:
				// Non-BUILD_VARIANT release configs cannot set MANUAL_BUILD_VARIANT flags.
				if config.ReleaseConfigType != rc_proto.ReleaseConfigType_BUILD_VARIANT {
					return fmt.Errorf("Setting value for BUILD_VARIANT flag %s is not allowed in %s", name, value.path)
				}
			default:
				// BUILD_VARIANT release configs cannot set non-MANUAL_BUILD_VARIANT flags.
				if config.ReleaseConfigType == rc_proto.ReleaseConfigType_BUILD_VARIANT {
					return fmt.Errorf("Setting value for non-BUILD_VARIANT flag %s is not allowed in %s", name, value.path)
				}
			}
			if err := fa.UpdateValue(*value); err != nil {
				return err
			}
		}
	}

	if config.ReleaseConfigType == rc_proto.ReleaseConfigType_RELEASE_CONFIG {
		inheritBuildVariant := func() error {
			build_variant := configs.targetBuildVariant
			if config.Name == build_variant {
				return nil
			}
			variant, err := configs.GetReleaseConfigStrict(build_variant)
			if err != nil {
				// Failure to find the build-variant release config is
				// not an error.
				return nil
			}
			if variant.ReleaseConfigType != rc_proto.ReleaseConfigType_BUILD_VARIANT {
				return nil
			}
			if err = variant.GenerateReleaseConfig(configs); err != nil {
				return err
			}
			return config.InheritConfig(variant)
		}

		useVariant, ok := config.FlagArtifacts["RELEASE_BUILD_USE_VARIANT_FLAGS"]
		if ok && MarshalValue(useVariant.Value) != "" {
			if err = inheritBuildVariant(); err != nil {
				return err
			}
		}
	}

	// Now remove any duplicates from the actual value of RELEASE_ACONFIG_VALUE_SETS
	myAconfigValueSets := []string{}
	myAconfigValueSetsMap := map[string]bool{}
	for _, v := range strings.Fields(releaseAconfigValueSets.Value.GetStringValue()) {
		if v == "" || myAconfigValueSetsMap[v] {
			continue
		}
		myAconfigValueSetsMap[v] = true
		myAconfigValueSets = append(myAconfigValueSets, v)
	}
	releaseAconfigValueSets.Value = &rc_proto.Value{Val: &rc_proto.Value_StringValue{strings.TrimSpace(strings.Join(myAconfigValueSets, " "))}}

	directories := []string{}
	valueDirectories := []string{}
	// These path prefixes are exclusive for a release config.
	// "A release config shall exist in at most one of these."
	// If we find a benefit to generalizing this, we can do so at that time.
	exclusiveDirPrefixes := []string{
		"build/release",
		"vendor/google_shared/build/release",
	}
	var exclusiveDir string
	for idx, confDir := range configs.configDirs {
		if _, ok := myDirsMap[idx]; ok {
			directories = append(directories, confDir)
		}
		if _, ok := myValueDirsMap[idx]; ok {
			for _, dir := range exclusiveDirPrefixes {
				if strings.HasPrefix(confDir, dir) {
					if exclusiveDir != "" && !strings.HasPrefix(exclusiveDir, dir) {
						return fmt.Errorf("%s is declared in both %s and %s",
							config.Name, exclusiveDir, confDir)
					}
					exclusiveDir = confDir
				}
			}
			valueDirectories = append(valueDirectories, confDir)
		}
	}

	for _, fa := range config.FlagArtifacts {
		if fa.DeclarationPath != nil {
			config.RecordUsedFile(*fa.DeclarationPath)
		}
		for _, trace := range fa.Traces {
			if trace.Source != nil {
				config.RecordUsedFile(*trace.Source)
			}
		}
	}

	// Now build the per-partition artifacts
	config.PartitionBuildFlags = make(map[string]*rc_proto.FlagArtifacts)
	for _, v := range config.FlagArtifacts {
		artifact, err := v.MarshalWithoutTraces()
		if err != nil {
			return err
		}
		// Redacted flags return nil when rendered.
		if artifact == nil {
			continue
		}
		// If there are no flag overrides and the value renders as the empty string,
		// we may redact the flag from the partition artifacts.
		if len(v.Traces) == 1 && config.GetFlag(*v.FlagDeclaration.Name) == "" {
			continue
		}
		for _, container := range v.FlagDeclaration.Containers {
			if _, ok := config.PartitionBuildFlags[container]; !ok {
				config.PartitionBuildFlags[container] = &rc_proto.FlagArtifacts{}
			}
			config.PartitionBuildFlags[container].Flags = append(config.PartitionBuildFlags[container].Flags, artifact)
		}
	}
	unspecifiedValue := &rc_proto.Value{Val: &rc_proto.Value_UnspecifiedValue{false}}
	config.ReleaseConfigArtifact = &rc_proto.ReleaseConfigArtifact{
		Name:       proto.String(config.Name),
		OtherNames: config.OtherNames,
		Flags: func() []*rc_proto.FlagArtifact {
			ret := []*rc_proto.FlagArtifact{}
			for _, flagName := range config.FlagArtifacts.SortedFlagNames() {
				flag := config.FlagArtifacts[flagName]
				fa := &rc_proto.FlagArtifact{
					FlagDeclaration: flag.FlagDeclaration,
					Traces:          flag.Traces,
					Value:           flag.Value,
				}
				// TODO(b/431020600) finalization-test needs us to set value to `nil` instead of leaving it
				// as the unspecifiedValue.
				if proto.Equal(fa.Value, unspecifiedValue) {
					fa.Value.Reset()
				}
				ret = append(ret, fa)
			}
			return ret
		}(),
		AconfigValueSets:  myAconfigValueSets,
		Inherits:          myInherits,
		Directories:       directories,
		ValueDirectories:  valueDirectories,
		PriorStages:       SortedKeys(config.PriorStagesMap),
		ReleaseConfigType: config.ReleaseConfigType.Enum(),
		DisallowLunchUse:  proto.Bool(config.DisallowLunchUse),
	}

	return nil
}

// Get the marshalled value of a build flag for this release config.
//
// This is intended for build flags that affect how we generate artifacts
// (after the release config has been compiled).
func (config *ReleaseConfig) GetFlag(name string) string {
	if !config.compileInProgress && config.ReleaseConfigArtifact == nil {
		// Because this is an internal function, just panic rather than
		// return an error.
		panic("GetFlag called in invalid location")
	}
	if fa, ok := config.FlagArtifacts[name]; ok {
		return MarshalValue(fa.Value)
	} else {
		return ""
	}
}

// Write the makefile for this targetRelease.
func (config *ReleaseConfig) WriteMakefile(outFile, targetRelease string, configs *ReleaseConfigs) error {
	makeVars := make(map[string]string)

	config.GenerateReleaseConfig(configs)
	myFlagArtifacts := config.FlagArtifacts.Clone()

	// Add any RELEASE_ACONFIG_EXTRA_RELEASE_CONFIGS variables.
	var extraAconfigReleaseConfigs []string
	if extraAconfigValueSetsValue, ok := config.FlagArtifacts["RELEASE_ACONFIG_EXTRA_RELEASE_CONFIGS"]; ok {
		if val := MarshalValue(extraAconfigValueSetsValue.Value); len(val) > 0 {
			extraAconfigReleaseConfigs = strings.Fields(val)
		}
	}
	for _, rcName := range extraAconfigReleaseConfigs {
		rc, err := configs.GetReleaseConfigStrict(rcName)
		if err != nil {
			return err
		}
		err = rc.GenerateReleaseConfig(configs)
		if err != nil {
			return err
		}
		myFlagArtifacts["RELEASE_ACONFIG_VALUE_SETS_"+rcName] = rc.FlagArtifacts["RELEASE_ACONFIG_VALUE_SETS"]
		myFlagArtifacts["RELEASE_ACONFIG_FLAG_DEFAULT_PERMISSION_"+rcName] = rc.FlagArtifacts["RELEASE_ACONFIG_FLAG_DEFAULT_PERMISSION"]
	}

	// Sort the flags by name first.
	names := myFlagArtifacts.SortedFlagNames()
	partitions := make(map[string][]string)

	vNames := []string{}
	addVar := func(name, suffix, value string) {
		fullName := fmt.Sprintf("_ALL_RELEASE_FLAGS.%s.%s", name, suffix)
		vNames = append(vNames, fullName)
		makeVars[fullName] = value
	}

	for _, name := range names {
		flag := myFlagArtifacts[name]
		decl := flag.FlagDeclaration

		for _, container := range decl.Containers {
			partitions[container] = append(partitions[container], name)
		}
		value := MarshalValue(flag.Value)
		makeVars[name] = value
		addVar(name, "TYPE", ValueType(flag.Value))
		addVar(name, "PARTITIONS", strings.Join(decl.Containers, " "))
		addVar(name, "DEFAULT", MarshalValue(decl.Value))
		addVar(name, "VALUE", value)
		addVar(name, "DECLARED_IN", *flag.Traces[0].Source)
		addVar(name, "SET_IN", *flag.Traces[len(flag.Traces)-1].Source)
		addVar(name, "NAMESPACE", *decl.Namespace)
	}
	pNames := []string{}
	for k := range partitions {
		pNames = append(pNames, k)
	}
	slices.Sort(pNames)

	// Now sort the make variables, and output them.
	slices.Sort(vNames)

	// Write the flags as:
	//   _ALL_RELELASE_FLAGS
	//   _ALL_RELEASE_FLAGS.PARTITIONS.*
	//   all _ALL_RELEASE_FLAGS.*, sorted by name
	//   Final flag values, sorted by name.
	var sb bytes.Buffer

	fmt.Fprintf(&sb, "# TARGET_RELEASE=%s\n", config.Name)
	if targetRelease != config.Name {
		fmt.Fprintf(&sb, "# User specified TARGET_RELEASE=%s\n", targetRelease)
	}
	// As it stands this list is not per-product, but conceptually it is, and will be.
	fmt.Fprintf(&sb, "ALL_RELEASE_CONFIGS_FOR_PRODUCT :=$= %s\n", strings.Join(configs.GetAllReleaseNames(), " "))
	if config.DisallowLunchUse {
		fmt.Fprintf(&sb, "_disallow_lunch_use :=$= true\n")
	}
	fmt.Fprintf(&sb, "_ALL_RELEASE_FLAGS :=$= %s\n", strings.Join(names, " "))
	for _, pName := range pNames {
		fmt.Fprintf(&sb, "_ALL_RELEASE_FLAGS.PARTITIONS.%s :=$= %s\n", pName, strings.Join(partitions[pName], " "))
	}
	for _, vName := range vNames {
		fmt.Fprintf(&sb, "%s :=$= %s\n", vName, makeVars[vName])
	}
	fmt.Fprintf(&sb, "\n\n# Values for all build flags\n")
	for _, name := range names {
		fmt.Fprintf(&sb, "%s :=$= %s\n", name, makeVars[name])
	}
	return os.WriteFile(outFile, sb.Bytes(), 0644)
}

func (config *ReleaseConfig) WritePartitionBuildFlags(product string, outDir string) error {
	var err error
	for partition, flags := range config.PartitionBuildFlags {
		slices.SortFunc(flags.Flags, func(a, b *rc_proto.FlagArtifact) int {
			return cmp.Compare(*a.FlagDeclaration.Name, *b.FlagDeclaration.Name)
		})
		// The json file name must not be modified as this is read from
		// build_flags_json module
		if err = WriteMessage(filepath.Join(outDir, fmt.Sprintf("build_flags-%s-%s.json", product, partition)), flags); err != nil {
			return err
		}
	}
	return nil
}

func (config *ReleaseConfig) getDepsFiles(configs *ReleaseConfigs) []string {
	var depsFiles []string
	rcNames := make(map[string]bool)
	for path := range config.UsedFiles {
		if filepath.Base(filepath.Dir(path)) == "release_configs" && strings.HasSuffix(path, ".textproto") {
			name := strings.TrimSuffix(filepath.Base(path), ".textproto")
			rcNames[name] = true
		}
	}

	allUsed := make(map[string]bool)
	for path := range config.UsedFiles {
		allUsed[path] = true
	}

	wildcardDeps := make(map[string]bool)
	for name := range rcNames {
		for _, dir := range configs.configDirs {
			candidate := filepath.Clean(filepath.Join(dir, "release_configs", name+".textproto"))
			if !config.UsedFiles[candidate] {
				allUsed[candidate] = true
				wildcardDeps[candidate] = true
			}
		}
	}

	for _, path := range SortedKeys(allUsed) {
		if strings.Contains(path, "*") || wildcardDeps[path] {
			depsFiles = append(depsFiles, fmt.Sprintf("$(wildcard %s)", path))
		} else {
			depsFiles = append(depsFiles, path)
		}
	}
	return depsFiles
}

func (config *ReleaseConfig) WriteDepsFile(outFile string, configs *ReleaseConfigs) error {
	depsFiles := config.getDepsFiles(configs)
	content := fmt.Sprintf("$(KATI_extra_file_deps \\\n  %s \\\n)\n", strings.Join(depsFiles, " \\\n  "))
	return os.WriteFile(outFile, []byte(content), 0644)
}
