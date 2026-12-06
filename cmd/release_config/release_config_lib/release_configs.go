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
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"

	rc_proto "android/soong/cmd/release_config/release_config_proto"

	"google.golang.org/protobuf/proto"
)

// A single release_config_map.textproto and its associated data.
// Used primarily for debugging.
type ReleaseConfigMap struct {
	// The path to this release_config_map file.
	path string

	// Data received
	proto rc_proto.ReleaseConfigMap

	// Map of name:contribution for release config contributions.
	ReleaseConfigContributions map[string]*ReleaseConfigContribution

	// Flags declared this directory's flag_declarations/*.textproto
	FlagArtifactsForDecls FlagArtifacts

	// Containers used in FlagDeclarations.
	BuildFlagContainersMap map[string]bool

	// Potential aconfig and build flag contributions in this map directory.
	// This is used to detect errors.
	FlagValueDirs map[string][]string

	// The index for this ReleaseConfigMap
	DirIndex int
}

func (m *ReleaseConfigMap) GetDefaultContainers() []string {
	return m.proto.GetDefaultContainers()
}

type ReleaseConfigDirMap map[string]int

// An alias for a release config.
type Alias struct {
	// The target release config.
	Target *string

	// The path to the release_config_map file where this alias was declared.
	Source *string
}

// The generated release configs.
type ReleaseConfigs struct {
	// Ordered list of release config maps processed.
	ReleaseConfigMaps []*ReleaseConfigMap

	// Aliases
	Aliases map[string]*Alias

	// Dictionary of flag_name:FlagDeclaration, with no overrides applied.
	FlagArtifacts FlagArtifacts

	// Flags with no declaration that have value overrides.
	// This is used by `build-flag` to indicate that there are flag
	// values, but they are being ignored.
	IgnoredFlags map[string]bool

	// Containers used by build flags.
	BuildFlagContainers []string

	// Generated release configs artifact
	Artifact *rc_proto.ReleaseConfigsArtifact

	// Dictionary of name:ReleaseConfig
	// Use `GetReleaseConfigs(name)` to get a release config.
	ReleaseConfigs map[string]*ReleaseConfig

	// Map of directory to *ReleaseConfigMap
	releaseConfigMapsMap map[string]*ReleaseConfigMap

	// The list of config directories used.
	configDirs []string

	// A map from the config directory to its order in the list of config
	// directories.
	configDirIndexes ReleaseConfigDirMap

	// The TARGET_BUILD_VARIANT.
	targetBuildVariant string

	// True if we should allow a missing primary release config.  In this
	// case, we will substitute `trunk_staging` values, but the release
	// config will not be in ALL_RELEASE_CONFIGS_FOR_PRODUCT.
	allowMissing bool

	// True if we should error on aconfig_value_set mismatch.
	expectAconfigValueSet bool

	// Hash of all the paths used and their contents.
	FilesUsedHash []byte

	// Any duplicate declarations that we found (and allowed).
	// Key is flag name, value is a list of flag_declarations files.
	DuplicateFlags map[string][]*string

	// The list of duplicate_allowlist.txt files that we read, and their contents.
	DuplicateAllowlists map[string]map[string]bool

	// Generated DuplicateFlagsArtifact
	DuplicateFlagsArtifact *rc_proto.DuplicateFlagsArtifact
}

func (configs *ReleaseConfigs) WriteInheritanceGraph(outFile string) error {
	if configs.Artifact == nil {
		return fmt.Errorf("all_release_configs artifact has not been generated yet")
	}
	data := []string{}
	usedAliases := make(map[string]bool)
	priorStages := make(map[string][]string)
	for _, config := range configs.ReleaseConfigs {
		if config.Name == "root" {
			continue
		}
		var fillColor string
		inherits := []string{}
		for _, inherit := range config.InheritNames {
			if inherit == "root" {
				continue
			}
			data = append(data, fmt.Sprintf(`"%s" -> "%s"`, config.Name, inherit))
			inherits = append(inherits, inherit)
			// If inheriting an alias, add a link from the alias to that release config.
			if name, found := configs.Aliases[inherit]; found {
				if !usedAliases[inherit] {
					usedAliases[inherit] = true
					data = append(data, fmt.Sprintf(`"%s" -> "%s"`, inherit, *name.Target))
					data = append(data,
						fmt.Sprintf(`"%s" [ label="%s\ncurrently: %s" shape=oval ]`,
							inherit, inherit, *name.Target))
				}
			}
		}
		// Add links for all of the advancement progressions.
		for priorStage := range config.PriorStagesMap {
			data = append(data, fmt.Sprintf(`"%s" -> "%s" [ style=dashed color="#81c995" ]`,
				priorStage, config.Name))
			priorStages[config.Name] = append(priorStages[config.Name], priorStage)
		}
		label := config.Name
		if len(inherits) > 0 {
			label += "\\ninherits: " + strings.Join(inherits, " ")
		}
		if len(config.OtherNames) > 0 {
			label += "\\nother names: " + strings.Join(config.OtherNames, " ")
		}
		switch config.Name {
		case *configs.Artifact.ReleaseConfig.Name:
			// The active release config has a light blue fill.
			fillColor = `fillcolor="#d2e3fc" `
		case "trunk", "trunk_staging":
			// Certain workflow stages have a light green fill.
			fillColor = `fillcolor="#ceead6" `
		default:
			// Look for "next" and "*_next", make them light green as well.
			for _, n := range config.OtherNames {
				if n == "next" || strings.HasSuffix(n, "_next") {
					fillColor = `fillcolor="#ceead6" `
				}
			}
		}
		data = append(data,
			fmt.Sprintf(`"%s" [ label="%s" %s]`, config.Name, label, fillColor))
	}
	slices.Sort(data)
	data = append([]string{
		"digraph {",
		"graph [ ratio=.5 ]",
		"node [ shape=box style=filled fillcolor=white colorscheme=svg fontcolor=black ]",
	}, data...)
	data = append(data, "}")
	return os.WriteFile(outFile, []byte(strings.Join(data, "\n")), 0644)
}

// Write the "all_release_configs" artifact.
//
// The file will be in "{outDir}/all_release_configs-{product}.{format}"
//
// Args:
//
//	outDir string: directory path. Will be created if not present.
//	product string: TARGET_PRODUCT for the release_configs.
//	format string: one of "json", "pb", or "textproto"
//
// Returns:
//
//	error: Any error encountered.
func (configs *ReleaseConfigs) WriteArtifact(outDir, product, format string) error {
	if configs.Artifact == nil {
		return fmt.Errorf("all_release_configs artifact has not been generated yet")
	}
	return WriteMessage(
		configs.AllReleaseConfigsPath(outDir, product, format),
		configs.Artifact)
}

func (configs *ReleaseConfigs) WriteDuplicateFlags(outDir, product, format string) error {
	if err := configs.GenerateDuplicateFlagsArtifact(); err != nil {
		return err
	}
	return WriteMessage(
		configs.DuplicateFlagsPath(outDir, product, format),
		configs.DuplicateFlagsArtifact)
}

func (configs *ReleaseConfigs) AllReleaseConfigsPath(outDir, product, format string) string {
	return configs.artifactPath(outDir, "all_release_configs", product, format)
}

func (configs *ReleaseConfigs) DuplicateFlagsPath(outDir, product, format string) string {
	return configs.artifactPath(outDir, "duplicate_flags", product, format)
}

func (configs *ReleaseConfigs) artifactPath(outDir, base, product, format string) string {
	return filepath.Join(outDir, fmt.Sprintf("%s-%s.%s", base, product, format))
}

func ReleaseConfigsFactory(allowMissing bool, targetBuildVariant string) (c *ReleaseConfigs) {
	configs := ReleaseConfigs{
		Aliases:              make(map[string]*Alias),
		FlagArtifacts:        make(map[string]*FlagArtifact),
		IgnoredFlags:         make(map[string]bool),
		ReleaseConfigs:       make(map[string]*ReleaseConfig),
		releaseConfigMapsMap: make(map[string]*ReleaseConfigMap),
		configDirs:           []string{},
		configDirIndexes:     make(ReleaseConfigDirMap),
		allowMissing:         allowMissing,
		targetBuildVariant:   targetBuildVariant,
		DuplicateFlags:       make(map[string][]*string),
		DuplicateAllowlists:  make(map[string]map[string]bool),
	}
	workflowManual := rc_proto.Workflow(rc_proto.Workflow_MANUAL)
	releaseAconfigValueSets := FlagArtifact{
		FlagDeclaration: &rc_proto.FlagDeclaration{
			Name:        proto.String("RELEASE_ACONFIG_VALUE_SETS"),
			Namespace:   proto.String("build"),
			Description: proto.String("Aconfig value sets assembled by release-config"),
			Workflow:    &workflowManual,
			Containers:  []string{"system", "system_ext", "product", "vendor"},
			Value:       &rc_proto.Value{Val: &rc_proto.Value_UnspecifiedValue{false}},
		},
		DeclarationIndex: -1,
		Traces:           []*rc_proto.Tracepoint{},
	}
	configs.FlagArtifacts["RELEASE_ACONFIG_VALUE_SETS"] = &releaseAconfigValueSets
	return &configs
}

func (configs *ReleaseConfigs) GetSortedReleaseConfigs() (ret []*ReleaseConfig) {
	for _, config := range configs.ReleaseConfigs {
		ret = append(ret, config)
	}
	slices.SortFunc(ret, func(a, b *ReleaseConfig) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return ret
}

func ReleaseConfigMapFactory(fUsage *FileUsageContext, protoPath string, idx int) (m *ReleaseConfigMap, err error) {
	m = &ReleaseConfigMap{
		path:                       protoPath,
		ReleaseConfigContributions: make(map[string]*ReleaseConfigContribution),
		DirIndex:                   idx,
		FlagArtifactsForDecls:      make(FlagArtifacts),
		BuildFlagContainersMap:     make(map[string]bool),
	}
	if protoPath == "" {
		return m, nil
	}
	if err = LoadMessage(fUsage, protoPath, &m.proto); err != nil {
		return nil, err
	}
	if m.proto.DefaultContainers == nil {
		return nil, fmt.Errorf("Release config map %s lacks default_containers", protoPath)
	}
	for _, container := range m.proto.DefaultContainers {
		if !validContainer(container) {
			return nil, fmt.Errorf("Release config map %s has invalid container %s", protoPath, container)
		}
		m.BuildFlagContainersMap[container] = true
	}
	return m, nil
}

// Find the top of the release config contribution directory.
// Returns the parent of the flag_declarations and flag_values directories.
func (configs *ReleaseConfigs) GetDirIndex(path string) (int, error) {
	for p := path; p != "."; p = filepath.Dir(p) {
		if idx, ok := configs.configDirIndexes[p]; ok {
			return idx, nil
		}
	}
	return -1, fmt.Errorf("Could not determine release config directory from %s", path)
}

// Determine the default directory for writing a flag value.
//
// Returns the path of the highest-Indexed one of:
//   - Where the flag is declared
//   - Where the release config is first declared
//   - The last place the value is being written.
func (configs *ReleaseConfigs) GetFlagValueDirectory(config *ReleaseConfig, flag *FlagArtifact) (string, error) {
	current, err := configs.GetDirIndex(*flag.Traces[len(flag.Traces)-1].Source)
	if err != nil {
		return "", err
	}
	index := max(flag.DeclarationIndex, config.DeclarationIndex, current)
	return configs.configDirs[index], nil
}

// Return the (unsorted) release configs contributed to by `dir`.
func EnumerateReleaseConfigs(dir string) ([]string, error) {
	var ret []string
	err := WalkTextprotoFiles(dir, "release_configs", func(path string, d fs.DirEntry, err error) error {
		// Strip off the trailing `.textproto` from the name.
		name := filepath.Base(path)
		ret = append(ret, name[:len(name)-10])
		return err
	})
	return ret, err
}

type declReq struct {
	Map  *ReleaseConfigMap
	Path *string
}

type declInfo struct {
	Req      *declReq
	Artifact *FlagArtifact
}

type contribReq struct {
	Map  *ReleaseConfigMap
	Path *string
}

type contribInfo struct {
	Req     *contribReq
	Contrib *ReleaseConfigContribution
}

type valueReq struct {
	Map        *ReleaseConfigMap
	ConfigName *string
	Path       *string
}

type valueInfo struct {
	Req   *valueReq
	Value *FlagValue
}

type fileInfo struct {
	decl    *declInfo
	contrib *contribInfo
	value   *valueInfo
}

type fileHash struct {
	Path string
	Hash []byte
}

type FileUsageContext struct {
	// File tracking
	filesUsedChan chan *fileHash
	filesWg       sync.WaitGroup
	fileHashes    []*fileHash
}

func FileUsageFactory() *FileUsageContext {
	fUsage := &FileUsageContext{}
	fUsage.fileHashes = nil
	fUsage.filesUsedChan = make(chan *fileHash, 40)
	fUsage.filesWg.Go(func() {
		for u := range fUsage.filesUsedChan {
			fUsage.fileHashes = append(fUsage.fileHashes, u)
		}
	})
	return fUsage
}

type loadContext struct {
	declarationsOnly bool
	errorsChan       chan error
	errorsWg         sync.WaitGroup

	// WaitGroup for threads processing a directory.
	dirReaderWg sync.WaitGroup

	// Requests to read a flag_declarations/ file and send it to infoHandlerChan.
	declReaderChan chan *declReq
	declReaderWg   sync.WaitGroup

	// Requests to read a release_configs/ file and send it to infoHandlerChan
	contribReaderChan chan *contribReq
	contribReaderWg   sync.WaitGroup

	// Requests to read flag_values/ file and send it to infoHandlerChan
	valueReaderChan chan *valueReq
	valueReaderWg   sync.WaitGroup

	// Reads and processes data from infoHandlerChan.
	infoHandlerWg   sync.WaitGroup
	infoHandlerChan chan *fileInfo

	fUsage *FileUsageContext

	// Allowlist: these flags may have duplicate (identical) declarations
	// without generating an error.  This will be removed once all such
	// declarations have been fixed.
	AllowedDupDeclMap map[string]bool
}

func createLoadContext(configs *ReleaseConfigs, declarationsOnly bool) (ctx *loadContext) {
	numCPU := runtime.NumCPU()
	ctx = &loadContext{
		declarationsOnly:  declarationsOnly,
		errorsChan:        make(chan error, 40),
		declReaderChan:    make(chan *declReq, 20),
		contribReaderChan: make(chan *contribReq, 20),
		valueReaderChan:   make(chan *valueReq, 20),
		infoHandlerChan:   make(chan *fileInfo),
		AllowedDupDeclMap: make(map[string]bool),
		fUsage:            FileUsageFactory(),
	}

	// dirReader funcs are added as we read directories.
	// Create several threads to read flag_declarations, release_configs,
	// and flag_values files.
	for i := 0; i < numCPU; i++ {
		ctx.declReaderWg.Go(ctx.declReader)
		ctx.valueReaderWg.Go(ctx.valueReader)
		ctx.contribReaderWg.Go(ctx.contribReader)
	}
	// Only one thread to process all of the info as it arrives.
	ctx.infoHandlerWg.Go(ctx.infoHandler)
	// After we finish collecting all of the textproto files, Finalize() will
	// do validation and set final values based on all the textproto files that
	// were read.
	return ctx
}

func (ctx *loadContext) declReader() {
	for req := range ctx.declReaderChan {
		fa, err := FlagArtifactFactory(ctx.fUsage, *req.Path, req.Map.DirIndex, req.Map.proto.DefaultContainers)
		if err != nil {
			ctx.errorsChan <- err
			continue
		}
		ctx.infoHandlerChan <- &fileInfo{decl: &declInfo{Req: req, Artifact: fa}}
	}
}

func (ctx *loadContext) infoHandler() {
	for info := range ctx.infoHandlerChan {
		if info.decl != nil {
			m := info.decl.Req.Map
			m.FlagArtifactsForDecls[*info.decl.Artifact.FlagDeclaration.Name] = info.decl.Artifact
			for _, container := range info.decl.Artifact.FlagDeclaration.GetContainers() {
				m.BuildFlagContainersMap[container] = true
			}
		} else if info.contrib != nil {
			// information from a release_configs/ file.
			name := *info.contrib.Contrib.proto.Name
			m := info.contrib.Req.Map
			if def, ok := m.ReleaseConfigContributions[name]; ok {
				// We have already processed flag_values for this release config contribution.
				info.contrib.Contrib.FlagValues = def.FlagValues
			}
			m.ReleaseConfigContributions[name] = info.contrib.Contrib
		} else if info.value != nil {
			// information from a flag_values/ file.
			m := info.value.Req.Map
			// The flag_values/ info may arrive before the release_configs/ info.
			var err error
			rcc, ok := m.ReleaseConfigContributions[*info.value.Req.ConfigName]
			if !ok {
				rcc, err = ReleaseConfigContributionFactory(ctx.fUsage, "", m.DirIndex)
				if err != nil {
					ctx.errorsChan <- err
					continue
				}
				m.ReleaseConfigContributions[*info.value.Req.ConfigName] = rcc
			}
			rcc.FlagValues[*info.value.Value.proto.Name] = info.value.Value
		} else {
			ctx.errorsChan <- fmt.Errorf("Unparsable read result: %v", *info)
			continue
		}
	}
}

func (ctx *loadContext) contribReader() {
	for req := range ctx.contribReaderChan {
		rcc, err := ReleaseConfigContributionFactory(ctx.fUsage, *req.Path, req.Map.DirIndex)
		if err != nil {
			ctx.errorsChan <- err
			continue
		}
		name := *rcc.proto.Name
		dir := filepath.Dir(req.Map.path)
		bpPath := filepath.Join(dir, "aconfig", name, "Android.bp")
		if _, err := os.Stat(bpPath); err == nil {
			moduleName, err := parseAconfigBp(ctx.fUsage, bpPath)
			if err != nil {
				ctx.errorsChan <- err
			} else {
				rcc.AconfigValueSetName = moduleName
			}
		}
		ctx.infoHandlerChan <- &fileInfo{contrib: &contribInfo{Req: req, Contrib: rcc}}
	}
}

func (ctx *loadContext) valueReader() {
	for req := range ctx.valueReaderChan {
		value, err := FlagValueFactory(ctx.fUsage, *req.Path)
		if err != nil {
			ctx.errorsChan <- err
			continue
		}
		ctx.infoHandlerChan <- &fileInfo{value: &valueInfo{Req: req, Value: value}}
	}
}

func (configs *ReleaseConfigs) LoadReleaseConfigMap(ctx *loadContext, path string, ConfigDirIndex int, declarationsOnly bool) (*ReleaseConfigMap, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("%s does not exist\n", path)
	}
	m, err := ReleaseConfigMapFactory(ctx.fUsage, path, ConfigDirIndex)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(path)
	// Record any aliases, checking for duplicates.
	for _, alias := range m.proto.Aliases {
		name := *alias.Name
		if alias.Target == nil {
			ctx.errorsChan <- fmt.Errorf("Alias %s does not specify a target in %s", name, path)
			continue
		}
		if oldAlias, ok := configs.Aliases[name]; ok {
			if *oldAlias.Target != *alias.Target {
				ctx.errorsChan <- fmt.Errorf("Conflicting alias declarations for %s:\n  %s (in %s)\n  %s (in %s)",
					name, *oldAlias.Target, *oldAlias.Source, *alias.Target, path)
				continue
			}
		}
		configs.Aliases[name] = &Alias{Target: alias.Target, Source: &path}
	}

	// Temporarily allowlist duplicate flag declaration files to prevent
	// more from entering the tree while we work to clean up the duplicates
	// that already exist.
	dupFlagFile := filepath.Join(filepath.Dir(m.path), "duplicate_allowlist.txt")
	data, err := ReadTrackedFile(ctx.fUsage, dupFlagFile)
	switch {
	case err == nil:
		configs.DuplicateAllowlists[dupFlagFile] = make(map[string]bool)
		for _, flag := range strings.Split(string(data), "\n") {
			flag = strings.TrimSpace(flag)
			if flag == "" || strings.HasPrefix(flag, "//") || strings.HasPrefix(flag, "#") {
				continue
			}
			configs.DuplicateAllowlists[dupFlagFile][flag] = true
			ctx.AllowedDupDeclMap[flag] = true
		}
	case os.IsNotExist(err):
		// No action needed here.
	default:
		ctx.errorsChan <- fmt.Errorf("Failed to read %q: %v", dupFlagFile, err)
	}

	err = WalkTextprotoFilesCheckName(dir, "flag_declarations", func(path string, d fs.DirEntry, err error) error {
		// Gather up all errors found in flag declarations and report them together, so that it is easier to
		// find all of the duplicate declarations, for example.
		ctx.declReaderChan <- &declReq{
			Map:  m,
			Path: &path,
		}

		// Set the initial value in the flag artifact.
		return nil
	})
	if err != nil {
		return nil, err
	}

	err = WalkTextprotoFiles(dir, "release_configs", func(path string, d fs.DirEntry, err error) error {
		ctx.contribReaderChan <- &contribReq{
			Map:  m,
			Path: &path,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	subDirs := func(subdir string) (ret []string) {
		if flagVersions, err := os.ReadDir(filepath.Join(dir, subdir)); err == nil {
			for _, e := range flagVersions {
				if e.IsDir() && validReleaseConfigName(e.Name()) {
					ret = append(ret, e.Name())
				}
			}
		}
		return
	}
	m.FlagValueDirs = map[string][]string{
		"aconfig":     subDirs("aconfig"),
		"flag_values": subDirs("flag_values"),
	}

	if !declarationsOnly {
		for _, rcName := range m.FlagValueDirs["flag_values"] {
			err := WalkTextprotoFilesCheckName(dir, filepath.Join("flag_values", rcName), func(path string, d fs.DirEntry, err error) error {
				ctx.valueReaderChan <- &valueReq{
					Map:        m,
					ConfigName: &rcName,
					Path:       &path,
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
		}
	}

	configs.releaseConfigMapsMap[dir] = m
	return m, nil
}

func parseAconfigBp(fUsage *FileUsageContext, bpPath string) (string, error) {
	data, err := ReadTrackedFile(fUsage, bpPath)
	if err != nil {
		return "", err
	}
	lines := strings.Split(string(data), "\n")
	nameRegex := regexp.MustCompile(`^\s*name\s*:\s*"([^"]+)"`)
	for _, line := range lines {
		matches := nameRegex.FindStringSubmatch(line)
		if len(matches) > 1 {
			return matches[1], nil
		}
	}
	return "", fmt.Errorf("No module name found in %s", bpPath)
}

func (configs *ReleaseConfigs) GetReleaseConfig(name string) (*ReleaseConfig, error) {
	return configs.getReleaseConfig(name, configs.allowMissing, true)
}

func (configs *ReleaseConfigs) GetReleaseConfigStrict(name string) (*ReleaseConfig, error) {
	return configs.getReleaseConfig(name, false, true)
}

func (configs *ReleaseConfigs) getReleaseConfig(name string, allow_missing bool, generate bool) (*ReleaseConfig, error) {
	trace := []string{name}
	for target, ok := configs.Aliases[name]; ok; target, ok = configs.Aliases[name] {
		name = *target.Target
		trace = append(trace, name)
	}
	if config, ok := configs.ReleaseConfigs[name]; ok {
		var err error
		if generate {
			err = config.GenerateReleaseConfig(configs)
			if err == nil {
				maps.Copy(configs.IgnoredFlags, config.IgnoredFlags)
			}
		}
		return config, err
	}
	if allow_missing {
		if config, ok := configs.ReleaseConfigs["trunk_staging"]; ok {
			if generate {
				for _, confDir := range configs.configDirs {
					config.RecordUsedFile(filepath.Join(confDir, "flag_values", name, "*.textproto"))
				}
			}
			return config, nil
		}
	}
	return nil, fmt.Errorf("Missing config %s.  Trace=%v", name, trace)
}

func (configs *ReleaseConfigs) GetAllReleaseNames() []string {
	var allReleaseNames []string
	for _, v := range configs.ReleaseConfigs {
		if v.isConfigListable() {
			allReleaseNames = append(allReleaseNames, v.Name)
			allReleaseNames = append(allReleaseNames, v.OtherNames...)
		}
	}
	slices.Sort(allReleaseNames)
	return allReleaseNames
}

func (configs *ReleaseConfigs) GenerateAllReleaseConfigs(targetRelease string) error {
	if configs.Artifact != nil {
		return nil
	}
	releaseConfig, err := configs.getReleaseConfig(targetRelease, configs.allowMissing, false)
	if err != nil {
		return err
	}
	sortedReleaseConfigs := configs.GetSortedReleaseConfigs()
	orc := []*rc_proto.ReleaseConfigArtifact{}

	for _, c := range sortedReleaseConfigs {
		err := c.GenerateReleaseConfig(configs)
		if err != nil {
			return err
		}
		maps.Copy(configs.IgnoredFlags, c.IgnoredFlags)
		if c.Name != releaseConfig.Name {
			orc = append(orc, c.ReleaseConfigArtifact)
		}
	}

	configs.Artifact = &rc_proto.ReleaseConfigsArtifact{
		ReleaseConfig:       releaseConfig.ReleaseConfigArtifact,
		OtherReleaseConfigs: orc,
		ReleaseConfigMapsMap: func() map[string]*rc_proto.ReleaseConfigMap {
			ret := make(map[string]*rc_proto.ReleaseConfigMap)
			for k, v := range configs.releaseConfigMapsMap {
				ret[k] = &v.proto
			}
			return ret
		}(),
	}
	return nil
}
func (configs *ReleaseConfigs) GenerateDuplicateFlagsArtifact() error {
	if configs.Artifact == nil {
		return fmt.Errorf("all_release_configs artifact has not been generated yet")
	}

	flagArtifactMap := make(map[string]*rc_proto.FlagArtifact)
	for k, fa := range configs.FlagArtifacts {
		var err error
		flagArtifactMap[k], err = fa.Marshal()
		if err != nil {
			return fmt.Errorf("%s: Failed to marshal flag artifact: %v", *fa.FlagDeclaration.Name, err)
		}
	}

	configs.DuplicateFlagsArtifact = &rc_proto.DuplicateFlagsArtifact{
		FlagArtifactMap: flagArtifactMap,
		DuplicateAllowlists: func() []*rc_proto.DuplicateAllowlist {
			ret := []*rc_proto.DuplicateAllowlist{}
			paths := []string{}
			for p := range configs.DuplicateAllowlists {
				paths = append(paths, p)
			}
			slices.Sort(paths)
			for _, p := range paths {
				ret = append(ret, &rc_proto.DuplicateAllowlist{
					Path: proto.String(p),
					Allowed: func() []string {
						ret := []string{}
						for k := range configs.DuplicateAllowlists[p] {
							ret = append(ret, k)
						}
						slices.Sort(ret)
						return ret
					}(),
				})
			}
			return ret
		}(),
	}
	return nil
}

func (configs *ReleaseConfigs) GenerateReleaseConfigs(targetRelease string) error {
	_, err := configs.GetReleaseConfig(targetRelease)
	return err
}

func ReadReleaseConfigMaps(releaseConfigMapPaths StringList, targetRelease, variant string, useBuildVar, allowMissing, declarationsOnly, expectAconfigValueSet bool) (*ReleaseConfigs, error) {
	var err error

	if len(releaseConfigMapPaths) == 0 {
		releaseConfigMapPaths, err = GetDefaultMapPaths(useBuildVar)
		if err != nil {
			return nil, err
		}
		if len(releaseConfigMapPaths) == 0 {
			return nil, fmt.Errorf("No maps found")
		}
		if !useBuildVar {
			warnf("No --map argument provided.  Using: --map %s\n", strings.Join(releaseConfigMapPaths, " --map "))
		}
	}

	configs := ReleaseConfigsFactory(allowMissing, variant)
	configs.expectAconfigValueSet = expectAconfigValueSet
	ctx := createLoadContext(configs, declarationsOnly)

	var loadErrors []error
	ctx.errorsWg.Go(func() {
		for err := range ctx.errorsChan {
			loadErrors = append(loadErrors, err)
		}
	})

	mapsRead := make(map[string]bool)
	var idx int
	for _, releaseConfigMapPath := range releaseConfigMapPaths {
		// Soong needs to be able to find **ALL** of the contributions for some artifacts.
		// Finder looks for `release_config_map.textproto` for those artifacts.
		if filepath.Base(releaseConfigMapPath) != "release_config_map.textproto" {
			ctx.errorsChan <- fmt.Errorf(
				"%q: release config maps must be named `release_config_map.textproto`",
				releaseConfigMapPath)
		}
		// Maintain an ordered list of release config directories.
		configDir := filepath.Dir(releaseConfigMapPath)
		if mapsRead[configDir] {
			continue
		}
		mapsRead[configDir] = true
		configs.configDirIndexes[configDir] = idx
		configs.configDirs = append(configs.configDirs, configDir)
		m, err := configs.LoadReleaseConfigMap(ctx, releaseConfigMapPath, idx, declarationsOnly)
		if err != nil {
			ctx.errorsChan <- err
			continue
		}
		configs.ReleaseConfigMaps = append(configs.ReleaseConfigMaps, m)
		configs.releaseConfigMapsMap[configDir] = m
		idx += 1
	}

	// Finish starting all of the file reads
	ctx.dirReaderWg.Wait()
	close(ctx.declReaderChan)
	close(ctx.contribReaderChan)
	close(ctx.valueReaderChan)

	// Wait for all file reads to complete
	ctx.declReaderWg.Wait()
	ctx.contribReaderWg.Wait()
	ctx.valueReaderWg.Wait()
	close(ctx.infoHandlerChan)
	// Finish processing info from the reads.
	ctx.infoHandlerWg.Wait()

	configs.Finalize(ctx, targetRelease)
	close(ctx.errorsChan)
	ctx.errorsWg.Wait()
	configs.FilesUsedHash = ctx.fUsage.Finish()
	if len(loadErrors) > 0 {
		return nil, errors.Join(loadErrors...)
	}

	// Now that we have all of the release config maps, can meld them and generate the active config.
	err = configs.GenerateReleaseConfigs(targetRelease)
	return configs, err
}

func (configs *ReleaseConfigs) Finalize(ctx *loadContext, targetRelease string) error {
	buildFlagContainersMap := make(map[string]bool)
	for _, m := range configs.ReleaseConfigMaps {
		dirName := filepath.Dir(m.path)
		for _, fa := range m.FlagArtifactsForDecls {
			name := *fa.FlagDeclaration.Name
			path := *fa.DeclarationPath
			if def, ok := configs.FlagArtifacts[name]; !ok {
				configs.FlagArtifacts[name] = fa
			} else if !proto.Equal(def.FlagDeclaration, fa.FlagDeclaration) || !ctx.AllowedDupDeclMap[name] {
				ctx.errorsChan <- fmt.Errorf("Duplicate definition of %s in %s and %s", name, path,
					*configs.FlagArtifacts[name].DeclarationPath)
				continue
			} else {
				// Note the additional declaration.
				configs.FlagArtifacts[name].Traces = append(configs.FlagArtifacts[name].Traces, fa.Traces...)
				configs.FlagArtifacts[name].Duplicate = true
				if configs.DuplicateFlags[name] == nil {
					configs.DuplicateFlags[name] = []*string{configs.FlagArtifacts[name].Traces[0].Source}
				}
				configs.DuplicateFlags[name] = append(configs.DuplicateFlags[name], fa.Traces[0].Source)
			}
			for container := range m.BuildFlagContainersMap {
				buildFlagContainersMap[container] = true
			}
		}

		// Look for flag values for release configs that are not declared in `release_configs/`.
		for k, names := range m.FlagValueDirs {
			for _, rcName := range names {
				// Legacy directory.  We can remove this once the directory has been deleted.
				if strings.HasSuffix(rcName, "_ro_snapshot") {
					continue
				}
				rcc, ok := m.ReleaseConfigContributions[rcName]
				if !ok || rcc.path == "" {
					rcPath := filepath.Join(dirName, "release_configs", fmt.Sprintf("%s.textproto", rcName))
					ctx.errorsChan <- fmt.Errorf("%q exists but %q does not contribute to %q (create %q)",
						filepath.Join(dirName, k, rcName), dirName, rcName, rcPath)
					continue
				}
			}
		}

		for name, rcc := range m.ReleaseConfigContributions {
			if _, ok := configs.ReleaseConfigs[name]; !ok {
				configs.ReleaseConfigs[name] = ReleaseConfigFactory(name, m.DirIndex)
				configs.ReleaseConfigs[name].ReleaseConfigType = rcc.proto.GetReleaseConfigType()
			}
			config := configs.ReleaseConfigs[name]
			if rcc.path == "" {
				// There is no `release_configs/{name}.textproto`, but we have flag value overrides.
				// That error message was generated when we iterated over m.FlagValueDirs above.
				continue
			}
			if config.ReleaseConfigType != rcc.proto.GetReleaseConfigType() {
				ctx.errorsChan <- fmt.Errorf("%s mismatching ReleaseConfigType value %s", rcc.path, rcc.proto.GetReleaseConfigType())
				continue
			}

			for _, inh := range rcc.proto.Inherits {
				if !config.inheritNamesMap[inh] {
					config.InheritNames = append(config.InheritNames, inh)
					config.inheritNamesMap[inh] = true
				}
			}
			config.AconfigFlagsOnly = config.AconfigFlagsOnly || rcc.proto.GetAconfigFlagsOnly()
			config.DisallowLunchUse = config.DisallowLunchUse || rcc.proto.GetDisallowLunchUse()
			config.Contributions = append(config.Contributions, rcc)

			if configs.expectAconfigValueSet && len(rcc.proto.AconfigValueSets) > 0 {
				bpModuleName := rcc.AconfigValueSetName
				if bpModuleName == "" {
					bpPath := filepath.Join(dirName, "aconfig", name, "Android.bp")
					ctx.errorsChan <- fmt.Errorf("aconfig_value_set module %q for release config %q is missing in %s", rcc.proto.AconfigValueSets, name, bpPath)
				} else {
					matched := false
					if len(rcc.proto.AconfigValueSets) == 1 {
						matched = rcc.proto.AconfigValueSets[0] == bpModuleName
					} else {
						matched = slices.Contains(rcc.proto.AconfigValueSets, bpModuleName)
					}
					if !matched {
						ctx.errorsChan <- fmt.Errorf("aconfig_value_set module name mismatch for release config %q: release config expects %v, but Android.bp defines %q", name, rcc.proto.AconfigValueSets, bpModuleName)
					}
				}
			}
		}
	}
	for k := range buildFlagContainersMap {
		configs.BuildFlagContainers = append(configs.BuildFlagContainers, k)
	}
	slices.Sort(configs.BuildFlagContainers)

	// Link all of the aliases.
	otherNames := make(map[string][]string)
	for aliasName, aliasTarget := range configs.Aliases {
		if _, ok := configs.ReleaseConfigs[aliasName]; ok {
			ctx.errorsChan <- fmt.Errorf("Alias %s is a declared release config", aliasName)
			continue
		}
		target := *aliasTarget.Target
		visited := map[string]bool{aliasName: true}
		for {
			if _, ok := configs.ReleaseConfigs[target]; ok {
				otherNames[target] = append(otherNames[target], aliasName)
				break
			}
			if targetAlias, ok := configs.Aliases[target]; ok {
				if visited[target] {
					ctx.errorsChan <- fmt.Errorf("Alias cycle detected for %s: %s", aliasName, target)
					break
				}
				visited[target] = true
				target = *targetAlias.Target
			} else {
				ctx.errorsChan <- fmt.Errorf("Alias %s points to non-existing config %s", aliasName, *aliasTarget.Target)
				break
			}
		}
	}
	for name, aliases := range otherNames {
		slices.Sort(aliases)
		configs.ReleaseConfigs[name].OtherNames = aliases
	}

	return nil
}

// Write the depfile for this release config run.
func (configs *ReleaseConfigs) WriteHashFile(hashFilePath string) error {
	return os.WriteFile(hashFilePath, configs.FilesUsedHash, 0644)
}
