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

package build

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"android/soong/ui/tracer"

	"android/soong/ui/metrics"
	"android/soong/ui/metrics/metrics_proto"
	"android/soong/ui/status"

	"android/soong/shared"

	"github.com/google/blueprint"
	"github.com/google/blueprint/bootstrap"
	"github.com/google/blueprint/pathtools"

	"google.golang.org/protobuf/proto"
)

const (
	availableEnvFile = "soong.environment.available"

	soongBuildTag      = "build"
	jsonModuleGraphTag = "modulegraph"
	soongDocsTag       = "soong_docs"

	// bootstrapEpoch is used to determine if an incremental build is incompatible with the current
	// version of bootstrap and needs cleaning before continuing the build.  Increment this for
	// incompatible changes, for example when moving the location of a microfactory binary that is
	// executed during bootstrap before the primary builder has had a chance to update the path.
	bootstrapEpoch = 1
)

var (
	// Used during parallel update of symlinks in out directory to reflect new
	// TOP dir.
	symlinkWg            shared.WaitGroupWithErrorCollector
	numFound, numUpdated uint32
)

// Checks if the string is a valid go identifier. This is equivalent to blueprint's definition
// of an identifier, so it will match the same identifiers as those that can be used in bp files.
func isGoIdentifier(ident string) bool {
	for i, r := range ident {
		valid := r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) && i > 0
		if !valid {
			return false
		}
	}
	return len(ident) > 0
}

// writeEnvironmentFile dumps the given environment variables into a json file used by soong_build.
// The environment variables are first filtered to only the ones listed in the usedEnvVarFiles, so
// that soong_build is only invalidated on changes to relevant environment variables.
// It will also check the old version of the file and print a message to the user about any environment
// variables that changed.
func writeEnvironmentFile(ctx Context, config Config, envFile string, envVars map[string]string, usedEnvVarFiles []string) error {
	contents, err := makeEnvFileData(envVars, usedEnvVarFiles)
	if err != nil {
		return err
	}

	data, err := contents.JSON()
	if err != nil {
		return err
	}

	oldContents, err := shared.EnvFromFile(envFile)
	if errors.Is(err, os.ErrNotExist) {
		return os.WriteFile(envFile, data, 0644)
	} else if err != nil {
		fmt.Printf("%s appears out of date or corrupted, regenerating...\n", envFile)
		return os.WriteFile(envFile, data, 0644)
	}

	allEnvs := make([]string, 0, len(oldContents.Entries)+len(contents.Entries))
	allEnvs = slices.AppendSeq(allEnvs, maps.Keys(oldContents.Entries))
	allEnvs = slices.AppendSeq(allEnvs, maps.Keys(contents.Entries))
	slices.Sort(allEnvs)
	allEnvs = slices.Compact(allEnvs)

	var changed []string
	for _, env := range allEnvs {
		v1, ok1 := oldContents.Entries[env]
		v2, ok2 := contents.Entries[env]
		if ok1 == ok2 && v1 == v2 {
			continue
		}
		if ok1 && v1 == "" {
			v1 = "(defined but empty)"
		}
		if ok2 && v2 == "" {
			v2 = "(defined but empty)"
		}
		changed = append(changed, fmt.Sprintf("%s (%q -> %q)", env, v1, v2))
		ctx.Metrics.AddChangedEnvironmentVariable(env)
	}

	if len(changed) > 0 {
		fmt.Printf("environment variables changed value:\n")
		for _, env := range changed {
			fmt.Printf("   %s\n", env)
		}

		if config.EnforceNoEnvChanges() {
			msg := fmt.Sprintf("Reanalysis will run due to environment change: %s", strings.Join(changed, ", "))
			// Both Error and Fatalf are used because Fatalf cannot write the error message to
			// error.log.
			ctx.Status.Error(msg)
			ctx.Fatalf(msg)
		}
	}

	// We only checked for changes in defined environment variables here, but there may also
	// be changes in the allowed environment variables list, so still use WriteFileIfChanged.
	return pathtools.WriteFileIfChanged(envFile, data, 0644)
}

// makeEnvFileData creates an EnvFileData struct from the given environment variables and used
// environment variable files. It filters the environment variables to only include those listed in
// the used environment variable files and also checks for any malformed or denied environment
// variables.
func makeEnvFileData(envVars map[string]string, usedEnvVarFiles []string) (shared.EnvFileData, error) {
	var allowed []string
	for _, f := range usedEnvVarFiles {
		data, err := os.ReadFile(f)
		if err != nil {
			return shared.EnvFileData{}, err
		}
		for i, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if len(line) == 0 || strings.HasPrefix(line, "#") {
				continue
			}
			if !isGoIdentifier(line) {
				return shared.EnvFileData{}, fmt.Errorf("%s:%d: Environment variables must be valid go identifiers: %q", f, i+1, line)
			}
			if shared.DeniedEnv.MatchString(line) {
				return shared.EnvFileData{}, fmt.Errorf("%s:%d: Environment variable %q is not allowed", f, i+1, line)
			}
			allowed = append(allowed, line)
		}
	}

	slices.Sort(allowed)
	allowed = slices.Compact(allowed)

	filteredEnvVars := make(map[string]string)
	for k, v := range envVars {
		if slices.Contains(allowed, k) {
			filteredEnvVars[k] = v
		}
	}

	contents := shared.EnvFileData{
		Entries: filteredEnvVars,
		Allowed: allowed,
	}

	return contents, nil
}

// This uses Android.bp files and various tools to generate <builddir>/build.ninja.
//
// However, the execution of <builddir>/build.ninja happens later in
// build/soong/ui/build/build.go#Build()
//
// We want to rely on as few prebuilts as possible, so we need to bootstrap
// Soong. The process is as follows:
//
// 1. We use "Microfactory", a simple tool to compile Go code, to build
//    first itself, then soong_ui from soong_ui.bash. This binary contains
//    parts of soong_build that are needed to build itself.
// 2. This simplified version of soong_build then reads the Blueprint files
//    that describe itself and emits .bootstrap/build.ninja that describes
//    how to build its full version and use that to produce the final Ninja
//    file Soong emits.
// 3. soong_ui executes .bootstrap/build.ninja
//
// (After this, Kati is executed to parse the Makefiles, but that's not part of
// bootstrapping Soong)

// A tiny struct used to tell Blueprint that it's in bootstrap mode. It would
// probably be nicer to use a flag in bootstrap.Args instead.
type BlueprintConfig struct {
	toolDir                     string
	soongOutDir                 string
	outDir                      string
	runGoTests                  bool
	debugCompilation            bool
	subninjas                   []string
	primaryBuilderInvocations   []bootstrap.PrimaryBuilderInvocation
	isActionSandboxedBuild      bool
	usesExtraDevBuildRbeActions bool
}

func (c BlueprintConfig) HostToolDir() string {
	return c.toolDir
}

func (c BlueprintConfig) SoongOutDir() string {
	return c.soongOutDir
}

func (c BlueprintConfig) OutDir() string {
	return c.outDir
}

func (c BlueprintConfig) RunGoTests() bool {
	return c.runGoTests
}

func (c BlueprintConfig) DebugCompilation() bool {
	return c.debugCompilation
}

func (c BlueprintConfig) Subninjas() []string {
	return c.subninjas
}

func (c BlueprintConfig) PrimaryBuilderInvocations() []bootstrap.PrimaryBuilderInvocation {
	return c.primaryBuilderInvocations
}

func (c BlueprintConfig) IsBootstrap() bool {
	return true
}

func (c BlueprintConfig) IsActionSandboxedBuild() bool {
	return c.isActionSandboxedBuild
}

func (c BlueprintConfig) UsesExtraDevBuildRbeActions() bool {
	return c.usesExtraDevBuildRbeActions
}

func writeEmptyFile(ctx Context, path string) {
	err := os.MkdirAll(filepath.Dir(path), 0777)
	if err != nil {
		ctx.Fatalf("Failed to create parent directories of empty file '%s': %s", path, err)
	}

	if exists, err := fileExists(path); err != nil {
		ctx.Fatalf("Failed to check if file '%s' exists: %s", path, err)
	} else if !exists {
		err = os.WriteFile(path, nil, 0666)
		if err != nil {
			ctx.Fatalf("Failed to create empty file '%s': %s", path, err)
		}
	}
}

func fileExists(path string) (bool, error) {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return true, nil
}

type PrimaryBuilderFactory struct {
	name         string
	description  string
	config       Config
	output       string
	specificArgs []string
	debugPort    string
}

func (pb PrimaryBuilderFactory) primaryBuilderInvocation(config Config) bootstrap.PrimaryBuilderInvocation {
	commonArgs := make([]string, 0, 0)

	commonArgs = append(commonArgs, "--kati_suffix", config.KatiSuffix())
	if !config.SkipKati() {
		commonArgs = append(commonArgs, "--kati_enabled")
	}

	if !pb.config.skipSoongTests {
		commonArgs = append(commonArgs, "-t")
	}

	if pb.config.buildFromSourceStub {
		commonArgs = append(commonArgs, "--build-from-source-stub")
	}

	if pb.config.moduleDebugFile != "" {
		commonArgs = append(commonArgs, "--soong_module_debug")
		commonArgs = append(commonArgs, pb.config.moduleDebugFile)
	}

	if pb.config.incrementalDebugFile != "" {
		commonArgs = append(commonArgs, "--incremental-debug-file")
		commonArgs = append(commonArgs, pb.config.incrementalDebugFile)
	}

	commonArgs = append(commonArgs, "-l", filepath.Join(pb.config.FileListDir(), "Android.bp.list"))
	invocationEnv := make(map[string]string)
	if pb.debugPort != "" {
		//debug mode
		commonArgs = append(commonArgs, "--delve_listen", pb.debugPort,
			"--delve_path", shared.ResolveDelveBinary())
		// GODEBUG=asyncpreemptoff=1 disables the preemption of goroutines. This
		// is useful because the preemption happens by sending SIGURG to the OS
		// thread hosting the goroutine in question and each signal results in
		// work that needs to be done by Delve; it uses ptrace to debug the Go
		// process and the tracer process must deal with every signal (it is not
		// possible to selectively ignore SIGURG). This makes debugging slower,
		// sometimes by an order of magnitude depending on luck.
		// The original reason for adding async preemption to Go is here:
		// https://github.com/golang/proposal/blob/master/design/24543-non-cooperative-preemption.md
		invocationEnv["GODEBUG"] = "asyncpreemptoff=1"
	}

	var allArgs []string
	allArgs = append(allArgs, pb.specificArgs...)

	availableEnvFile := pb.config.AvailableEnvFile()
	allArgs = append(allArgs, commonArgs...)
	allArgs = append(allArgs, "--available_env", availableEnvFile)
	if profileCpu := os.Getenv("SOONG_PROFILE_CPU"); profileCpu != "" {
		allArgs = append(allArgs, "--cpuprofile", profileCpu+"."+pb.name)
	}
	if profileMem := os.Getenv("SOONG_PROFILE_MEM"); profileMem != "" {
		allArgs = append(allArgs, "--memprofile", profileMem+"."+pb.name)
	}
	allArgs = append(allArgs, "Android.bp")

	implicits := []string{
		pb.output + ".glob_results",
		availableEnvFile,
	}
	if pb.config.partialAnalysisTargetsFromFile != "" {
		timestamp := pb.config.PartialAnalysisTimestamp()
		implicits = append(implicits, timestamp)
		retriggerPartialAnalysis := false
		if exists, err := fileExists(timestamp); err != nil && !exists {
			// timestamp does not exist, likely first build.
			retriggerPartialAnalysis = true
		} else if exists, err := fileExists(pb.config.PartialAnalysisAvailableModulesFromFile()); err != nil && !exists {
			// module names from previous partial analysis does not exist, likely first build.
			retriggerPartialAnalysis = true
		} else {
			// retrigger analysis if the requested module could not be found in the partial analysis grah from previous build.
			availableTargetsData, err := os.ReadFile(pb.config.PartialAnalysisAvailableModulesFromFile())
			if err != nil {
				fmt.Errorf("Failed to open partial analysis available modules file %s: %v\n", pb.config.PartialAnalysisAvailableModulesFromFile(), err)
			}
			availableTargetsMap := make(map[string]bool)
			for _, available := range strings.Split(string(availableTargetsData), ",") {
				availableTargetsMap[available] = true
			}
			for _, requested := range config.PartialAnalysisRequestedModulesFromArgs() {
				if _, exists := availableTargetsMap[requested]; !exists {
					retriggerPartialAnalysis = true
					break
				}
			}
		}

		if retriggerPartialAnalysis {
			if err := os.WriteFile(timestamp, nil, 0666); err != nil {
				fmt.Errorf("Failed to create partial analysis timestamp file %s: %v", timestamp, err)
			}
		}
	}

	return bootstrap.PrimaryBuilderInvocation{
		Implicits:   implicits,
		Outputs:     []string{pb.output},
		Args:        allArgs,
		Description: pb.description,
		// NB: Changing the value of this environment variable will not result in a
		// rebuild. The bootstrap Ninja file will change, but apparently Ninja does
		// not consider changing the pool specified in a statement a change that's
		// worth rebuilding for.
		Console: os.Getenv("SOONG_UNBUFFERED_OUTPUT") == "1",
		Env:     invocationEnv,
	}
}

// bootstrapEpochCleanup deletes files used by bootstrap during incremental builds across
// incompatible changes.  Incompatible changes are marked by incrementing the bootstrapEpoch
// constant.  A tree is considered out of date for the current epoch of the
// .soong.bootstrap.epoch.<epoch> file doesn't exist.
func bootstrapEpochCleanup(ctx Context, config Config) {
	epochFile := fmt.Sprintf(".soong.bootstrap.epoch.%d", bootstrapEpoch)
	epochPath := filepath.Join(config.SoongOutDir(), epochFile)
	if exists, err := fileExists(epochPath); err != nil {
		ctx.Fatalf("failed to check if bootstrap epoch file %q exists: %q", epochPath, err)
	} else if !exists {
		// The tree is out of date for the current epoch, delete files used by bootstrap
		// and force the primary builder to rerun.
		soongNinjaFile := config.SoongNinjaFile()
		os.Remove(soongNinjaFile)
		for _, file := range blueprint.GetNinjaShardFiles(soongNinjaFile) {
			if ok, _ := fileExists(file); ok {
				os.Remove(file)
			}
		}
		os.Remove(soongNinjaFile + ".globs")
		os.Remove(soongNinjaFile + ".globs_time")
		os.Remove(soongNinjaFile + ".glob_results")

		// Mark the tree as up to date with the current epoch by writing the epoch marker file.
		writeEmptyFile(ctx, epochPath)
	}
}

func bootstrapBlueprint(ctx Context, config Config) {
	e := ctx.BeginTrace(metrics.RunSoong, "blueprint bootstrap")
	defer e.End()

	st := ctx.Status.StartTool()
	defer st.Finish()
	st.SetTotalActions(1)
	action := &status.Action{
		Description: "bootstrap blueprint",
		Outputs:     []string{"bootstrap blueprint"},
	}
	st.StartAction(action)

	// Clean up some files for incremental builds across incompatible changes.
	bootstrapEpochCleanup(ctx, config)

	baseArgs := []string{"--soong_variables", config.SoongVarsFile()}

	mainSoongBuildExtraArgs := append(baseArgs, "-o", config.SoongNinjaFile())
	if config.EmptyNinjaFile() {
		mainSoongBuildExtraArgs = append(mainSoongBuildExtraArgs, "--empty-ninja-file")
	}
	if config.buildFromSourceStub {
		mainSoongBuildExtraArgs = append(mainSoongBuildExtraArgs, "--build-from-source-stub")
	}
	if config.incrementalBuildActions {
		mainSoongBuildExtraArgs = append(mainSoongBuildExtraArgs, "--incremental-build-actions")
	}
	if len(config.partialAnalysisTargets) > 0 {
		mainSoongBuildExtraArgs = append(mainSoongBuildExtraArgs, fmt.Sprintf("%s=\"%s\"", "--partial-analysis-targets", config.partialAnalysisTargets))
	} else if config.partialAnalysisTargetsFromFile != "" {
		mainSoongBuildExtraArgs = append(mainSoongBuildExtraArgs, fmt.Sprintf("%s=\"%s\"", "--partial-analysis-targets-from-file", config.partialAnalysisTargetsFromFile))
	}
	if config.incrementalProviderTest {
		mainSoongBuildExtraArgs = append(mainSoongBuildExtraArgs, "--incremental-provider-test")
	}
	if config.checkbuild {
		mainSoongBuildExtraArgs = append(mainSoongBuildExtraArgs, "--checkbuild")
	}

	pbfs := []PrimaryBuilderFactory{
		{
			name:         soongBuildTag,
			description:  fmt.Sprintf("analyzing Android.bp files and generating ninja file at %s", config.SoongNinjaFile()),
			config:       config,
			output:       config.SoongNinjaFile(),
			specificArgs: mainSoongBuildExtraArgs,
		},
		{
			name:        jsonModuleGraphTag,
			description: fmt.Sprintf("generating the Soong module graph at %s", config.ModuleGraphFile()),
			config:      config,
			output:      config.ModuleGraphFile(),
			specificArgs: append(baseArgs,
				"--module_graph_file", config.ModuleGraphFile(),
				"--module_actions_file", config.ModuleActionsFile(),
			),
		},
		{
			name:        soongDocsTag,
			description: fmt.Sprintf("generating Soong docs at %s", config.SoongDocsHtml()),
			config:      config,
			output:      config.SoongDocsHtml(),
			specificArgs: append(baseArgs,
				"--soong_docs", config.SoongDocsHtml(),
			),
		},
	}

	// Figure out which invocations will be run under the debugger:
	//   * SOONG_DELVE if set specifies listening port
	//   * SOONG_DELVE_STEPS if set specifies specific invocations to be debugged, otherwise all are
	debuggedInvocations := make(map[string]bool)
	delvePort := os.Getenv("SOONG_DELVE")
	if delvePort != "" {
		if steps := os.Getenv("SOONG_DELVE_STEPS"); steps != "" {
			var validSteps []string
			for _, pbf := range pbfs {
				debuggedInvocations[pbf.name] = false
				validSteps = append(validSteps, pbf.name)

			}
			for _, step := range strings.Split(steps, ",") {
				if _, ok := debuggedInvocations[step]; ok {
					debuggedInvocations[step] = true
				} else {
					ctx.Fatalf("SOONG_DELVE_STEPS contains unknown soong_build step %s\n"+
						"Valid steps are %v", step, validSteps)
				}
			}
		} else {
			//  SOONG_DELVE_STEPS is not set, run all steps in the debugger
			for _, pbf := range pbfs {
				debuggedInvocations[pbf.name] = true
			}
		}
	}

	var invocations []bootstrap.PrimaryBuilderInvocation
	for _, pbf := range pbfs {
		if debuggedInvocations[pbf.name] {
			pbf.debugPort = delvePort
		}
		pbi := pbf.primaryBuilderInvocation(config)
		invocations = append(invocations, pbi)
	}

	blueprintArgs := bootstrap.Args{
		ModuleListFile: filepath.Join(config.FileListDir(), "Android.bp.list"),
		OutFile:        shared.JoinPath(config.SoongOutDir(), "bootstrap.ninja"),
		EmptyNinjaFile: false,
	}

	blueprintCtx := blueprint.NewContext()
	blueprintCtx.AddSourceRootDirs(config.GetSourceRootDirs()...)
	blueprintCtx.SetIgnoreUnknownModuleTypes(true)
	blueprintConfig := BlueprintConfig{
		soongOutDir: config.SoongOutDir(),
		toolDir:     config.HostToolDir(),
		outDir:      config.OutDir(),
		runGoTests:  !config.skipSoongTests,
		// If we want to debug soong_build, we need to compile it for debugging
		debugCompilation:            delvePort != "",
		primaryBuilderInvocations:   invocations,
		isActionSandboxedBuild:      config.IsActionSandboxedBuild(),
		usesExtraDevBuildRbeActions: config.UsesExtraDevBuildRbeActions(),
	}

	// since `bootstrap.ninja` is regenerated unconditionally, we ignore the deps, i.e. little
	// reason to write a `bootstrap.ninja.d` file
	_, err := bootstrap.RunBlueprint(blueprintArgs, bootstrap.DoEverything, blueprintCtx, blueprintConfig)

	result := status.ActionResult{
		Action: action,
	}
	if err != nil {
		result.Error = err
		result.Output = err.Error()
	}
	st.FinishAction(result)
	if err != nil {
		ctx.Fatalf("bootstrap failed")
	}
}

func updateSymlinks(ctx Context, dir, prevCWD, cwd string, updateSemaphore chan struct{}) error {
	visit := func(path string, d fs.DirEntry, err error) error {
		if d.IsDir() && path != dir {
			symlinkWg.Go(func() error {
				return updateSymlinks(ctx, path, prevCWD, cwd, updateSemaphore)
			})
			return filepath.SkipDir
		}
		f, err := d.Info()
		if err != nil {
			return err
		}
		// If the file is not a symlink, we don't have to update it.
		if f.Mode()&os.ModeSymlink != os.ModeSymlink {
			return nil
		}

		atomic.AddUint32(&numFound, 1)
		target, err := os.Readlink(path)
		if err != nil {
			return err
		}
		if strings.HasPrefix(target, prevCWD) &&
			(len(target) == len(prevCWD) || target[len(prevCWD)] == '/') {
			target = filepath.Join(cwd, target[len(prevCWD):])
			if err := os.Remove(path); err != nil {
				return err
			}
			if err := os.Symlink(target, path); err != nil {
				return err
			}
			atomic.AddUint32(&numUpdated, 1)
		}
		return nil
	}

	<-updateSemaphore
	defer func() { updateSemaphore <- struct{}{} }()
	if err := filepath.WalkDir(dir, visit); err != nil {
		return err
	}
	return nil
}

// b/376466642: If the concurrency of updateSymlinks is unbounded, Go's runtime spawns a
// theoretically unbounded number of threads to handle blocking syscalls. This causes the runtime to
// panic due to hitting thread limits in rare cases. Limiting to GOMAXPROCS concurrent symlink
// updates should make this a non-issue.
func newUpdateSemaphore() chan struct{} {
	numPermits := runtime.GOMAXPROCS(0)
	c := make(chan struct{}, numPermits)
	for i := 0; i < numPermits; i++ {
		c <- struct{}{}
	}
	return c
}

func fixOutDirSymlinks(ctx Context, config Config, outDir string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}

	// Record the .top as the very last thing in the function.
	tf := filepath.Join(outDir, ".top")
	defer func() {
		if err := os.WriteFile(tf, []byte(cwd), 0644); err != nil {
			fmt.Fprintf(os.Stderr, "Unable to log CWD: %v", err)
		}
	}()

	// Find the previous working directory if it was recorded.
	var prevCWD string
	pcwd, err := os.ReadFile(tf)
	if err != nil {
		if os.IsNotExist(err) {
			// No previous working directory recorded, nothing to do.
			return nil
		}
		ctx.Println(fmt.Sprintf("Failed to read pcwd: %v", err))
		return err
	}

	prevCWD = strings.Trim(string(pcwd), "\n")

	if prevCWD == cwd || prevCWD == "" {
		// We are in the same source dir, or prevCWD came up empty for some reason,
		// so nothing to update.
		return nil
	}

	ctx.Println(fmt.Sprintf("CWD directory changed from %v to %v, updating output symlinks", prevCWD, cwd))

	symlinkWg.Go(func() error {
		return updateSymlinks(ctx, outDir, prevCWD, cwd, newUpdateSemaphore())
	})
	symlinkWg.Wait()
	if errs := symlinkWg.Errors(); len(errs) > 0 {
		return errors.Join(errs...)
	}
	ctx.Println(fmt.Sprintf("Updated %d/%d symlinks in dir %v", numUpdated, numFound, outDir))

	return nil
}

func migrateOutputSymlinks(ctx Context, config Config) error {
	// Figure out the real out directory ("out" could be a symlink).
	outDir := config.OutDir()
	s, err := os.Lstat(outDir)
	if err != nil {
		if os.IsNotExist(err) {
			// No out dir exists, no symlinks to migrate.
			return nil
		}
		return err
	}
	if s.Mode()&os.ModeSymlink == os.ModeSymlink {
		target, err := filepath.EvalSymlinks(outDir)
		if err != nil {
			return err
		}
		outDir = target
	}
	return fixOutDirSymlinks(ctx, config, outDir)
}

func runSoong(ctx Context, config Config, enforceNoSoongOutput bool) {
	e := ctx.BeginTrace(metrics.RunSoong, "soong")
	defer e.End()

	if err := migrateOutputSymlinks(ctx, config); err != nil {
		ctx.Fatalf("failed to migrate output directory to current TOP dir: %v", err)
	}

	// This is done unconditionally, but does not take a measurable amount of time
	bootstrapBlueprint(ctx, config)

	soongBuildEnv := config.Environment().Copy()

	// For Soong bootstrapping tests
	if os.Getenv("ALLOW_MISSING_DEPENDENCIES") == "true" {
		soongBuildEnv.Set("ALLOW_MISSING_DEPENDENCIES", "true")
	}

	func() {
		e := ctx.BeginTrace(metrics.RunSoong, "environment check")
		defer e.End()

		envFile := config.AvailableEnvFile()
		err := writeEnvironmentFile(ctx, config, envFile, soongBuildEnv.AsMap(), config.usedEnvVarFiles)
		if err != nil {
			ctx.Fatalf("failed to write environment file %s: %s", envFile, err)
		}
	}()

	ninja := func(targets ...string) {
		e := ctx.BeginTrace(metrics.RunSoong, "bootstrap")
		defer e.End()

		fifo := filepath.Join(config.OutDir(), ".ninja_fifo")
		nr := status.NewNinjaReader(ctx, ctx.Status.StartTool(), fifo, ctx.SigNumFunc)
		defer ctx.RecordBuildActionMetrics()
		func() {
			defer nr.Close()
			var ninjaEnv Environment
			var ninjaCmd string
			var ninjaArgs []string
			switch config.ninjaCommand {
			case NINJA_N2:
				ninjaCmd = config.N2Bin()
				ninjaArgs = []string{
					// TODO: implement these features, or remove them.
					//"-d", "keepdepfile",
					//"-d", "stats",
					//"-o", "usesphonyoutputs=yes",
					//"-o", "preremoveoutputs=yes",
					//"-w", "dupbuild=err",
					//"-w", "outputdir=err",
					//"-w", "missingoutfile=err",
					"-v",
					"-j", strconv.Itoa(config.Parallel()),
					"--frontend-file", fifo,
					"-f", filepath.Join(config.SoongOutDir(), "bootstrap.ninja"),
				}
			case NINJA_SISO:
				sisoLogDir := filepath.Join(config.LogsDir(), "bootstrap")
				// create log dir, otherwise glog will use /tmp instead.
				err := os.MkdirAll(sisoLogDir, 0777)
				if err != nil {
					ctx.Fatalf("Failed to create siso log dir: %v\n", err)
				}
				ninjaCmd = config.SisoBin()
				ninjaArgs = []string{
					"--log_dir", sisoLogDir, // for glog, e.g. siso.*INFO*
					"ninja",
					"-d", "keepdepfile",
					// TODO: implement these features, or remove them.
					//"-d", "stats",
					//"-o", "usesphonyoutputs=yes",
					//"-o", "preremoveoutputs=yes",
					//"-w", "dupbuild=err",
					//"-w", "outputdir=err",
					//"-w", "missingoutfile=err",
					"--local_jobs", strconv.Itoa(config.Parallel()),
					//"--remote_jobs", strconv.Itoa(config.RemoteParallel()),
					"--frontend_file", fifo,
					"-f", filepath.Join(config.SoongOutDir(), "bootstrap.ninja"),
				}
				if value := config.SisoConfigDir(); value != "" {
					value = createSisoConfigDir(ctx, config, value)
					ninjaArgs = append(ninjaArgs, fmt.Sprintf("--config_repo_dir=%s", value))
				}

				if value := config.CartFSEndpoint(); value != "" {
					ninjaArgs = append(ninjaArgs, fmt.Sprintf("--cartfs_endpoint=%s", value))
				}
				if value := config.ABFSEndpoint(); value != "" {
					ninjaArgs = append(ninjaArgs, fmt.Sprintf("--abfs_endpoint=%s", value))
				}
				if ty := config.ActionSandboxingType(); ty != "" {
					ninjaArgs = append(ninjaArgs, "--config", "action_sandbox="+ty)
				}
				sisoExperiments := []string{
					"ignore-missing-out-in-depfile",
				}
				if config.Environment().IsEnvTrue("SOONG_SISO_NETWORK") {
					ninjaArgs = append(ninjaArgs, "--block_action_network_access")
				}
				if config.UseRBE() && !config.environ.IsFalse("SOONG_BOOTSTRAP_WITH_RBE") {
					ninjaArgs = append(ninjaArgs, "--write_reclient_metrics_logs")
					if config.UseRBEproxy() {
						ctx.Verbosef("with rbeproxy\n")
					} else {
						ctx.Verbosef("with reapi\n")
					}

					sisoExperiments = append(sisoExperiments, "fallback-on-exec-error")
					if project := getRBEProject(ctx, config); project != "" {
						ninjaArgs = append(ninjaArgs, "--project", project)
					}
					if instance, ok := config.environ.Get("RBE_instance"); ok {
						ninjaArgs = append(ninjaArgs, "--reapi_instance", instance)
					}
					if config.UseRBEproxy() {
						if _, ok := config.environ.Get("RBE_service"); ok {
							if addr, ok := config.Environment().Get("RBE_PROXY_ADDR"); ok {
								ninjaArgs = append(ninjaArgs, "--reapi_address", addr)
							}
						}
						ninjaArgs = append(ninjaArgs, "--reapi_insecure")
					} else {
						if service, ok := config.environ.Get("RBE_service"); ok {
							ninjaArgs = append(ninjaArgs, "--reapi_address", service)
						}
					}
					if config.EnableSisoRacing() {
						sisoExperiments = append(sisoExperiments, "racing")
					}
					if config.EnableTwoPhaseCaching() {
						sisoExperiments = append(sisoExperiments, "two-phase-caching")
					}
					if config.UseNativeREAPI() {
						ninjaArgs = append(ninjaArgs, "--re_cache_enable_write=true")
					}
					if config.EnableGenerateTwoPhaseCaching() {
						tapCommand, ok := config.environ.Get("SISO_TAP_COMMAND")
						if !ok {
							tapCommand = config.SisoTapBin()
						}
						ninjaEnv.Set("SISO_TAP_COMMAND", tapCommand)
					}
					if salt := config.SisoActionSalt(); salt != "" {
						ninjaArgs = append(ninjaArgs, "--action_salt", salt)
					}
				}
				if exps, ok := config.Environment().Get("SISO_EXPERIMENTS"); ok {
					sisoExperiments = append(sisoExperiments, exps)
				}
				ninjaEnv.Set("SISO_EXPERIMENTS", strings.Join(sisoExperiments, ","))
				if helper, ok := config.Environment().Get("SISO_CREDENTIAL_HELPER"); ok {
					ninjaEnv.Set("SISO_CREDENTIAL_HELPER", helper)
				}
				if addr, ok := config.Environment().Get("SISO_COLLECTOR_ADDR"); ok {
					ninjaArgs = append(ninjaArgs, "--collector_address", addr)
					metricsLabels, ok := config.Environment().Get("SISO_METRICS_LABELS")
					if !ok || metricsLabels == "" {
						labels := []string{
							"type=developer",
							"tool=siso",
							"host_os=" + runtime.GOOS,
						}
						metricsLabels = strings.Join(labels, ",")
					}
					ninjaArgs = append(ninjaArgs, "--metrics_labels", metricsLabels)
					ninjaArgs = append(ninjaArgs,
						"--enable_cloud_monitoring",
						"--enable_cloud_profiler",
						"--enable_cloud_trace",
					)
					if metricsProject, ok := config.Environment().Get("RBE_metrics_project"); ok {
						ninjaEnv.Set("RBE_metrics_project", metricsProject)
					}
				}

				if config.IsVerbose() {
					// Output `siso version`.
					vcmd := Command(ctx, config, nil, "siso version",
						config.SisoBin(), "version")
					versionOutput, err := vcmd.CombinedOutput()
					if err != nil {
						ctx.Fatalf("Failed to run siso version: %s\n", err)
					}
					ctx.Verbosef("%s", versionOutput)
				}
			default:
				// NINJA_NINJA is the default.
				ninjaCmd = config.NinjaBin()
				ninjaArgs = []string{
					"-d", "keepdepfile",
					"-d", "stats",
					"-o", "usesphonyoutputs=yes",
					"-o", "preremoveoutputs=yes",
					"-w", "dupbuild=err",
					"-w", "outputdir=err",
					"-w", "missingoutfile=err",
					"-j", strconv.Itoa(config.Parallel()),
					"--frontend_file", fifo,
					"-f", filepath.Join(config.SoongOutDir(), "bootstrap.ninja"),
				}

				if config.ActionSandboxingType() == "nsjail" {
					ninjaArgs = append(ninjaArgs, []string{
						"-o", fmt.Sprintf("nsjail=%s", config.PrebuiltBuildTool("nsjail")),
						"-o", fmt.Sprintf("nsjail_workdir=%s", filepath.Join(config.SoongOutDir(), "action_sandboxing_workdir")),
					}...)
				}
			}

			if extra, ok := config.Environment().Get("SOONG_UI_NINJA_ARGS"); ok {
				ctx.Printf(`CAUTION: arguments in $SOONG_UI_NINJA_ARGS=%q, e.g. "-n", can make soong_build FAIL or INCORRECT`, extra)
				ninjaArgs = append(ninjaArgs, strings.Fields(extra)...)
			}

			ninjaArgs = append(ninjaArgs, targets...)

			cmd := Command(ctx, config, e, "soong bootstrap",
				ninjaCmd, ninjaArgs...)

			// if PATH was completely unset, the shell would set a default one, which
			// we don't want to use, so set a placeholder value instead.
			ninjaEnv.Set("PATH", "path_disabled")
			SetupLitePath(ctx, config, "")

			cmd.Environment = &ninjaEnv
			cmd.Sandbox = soongSandbox
			cmd.RunAndStreamOrFatal()
		}()

		if enforceNoSoongOutput && nr.HasAnyOutput() {
			ctx.Fatalf("Soong must not output anything to stdout/stderr on a successful build, please remove the prints")
		}
	}

	var targets []string

	if config.JsonModuleGraph() {
		targets = append(targets, config.ModuleGraphFile())
	}

	if config.SoongDocs() {
		targets = append(targets, config.SoongDocsHtml())
	}

	if config.SoongBuildInvocationNeeded() {
		// This build generates <builddir>/build.ninja, which is used later by build/soong/ui/build/build.go#Build().
		targets = append(targets, config.SoongNinjaFile())
	}

	for _, target := range targets {
		if err := checkGlobs(ctx, config, target); err != nil {
			ctx.Fatalf("Error checking globs: %s", err.Error())
		}
	}

	beforeSoongTimestamp := time.Now()

	ninja(targets...)

	loadSoongBuildMetrics(ctx, config, beforeSoongTimestamp)

	soongNinjaFile := config.SoongNinjaFile()
	distGzipFile(ctx, config, soongNinjaFile, "soong_ui/soong")
	for _, file := range blueprint.GetNinjaShardFiles(soongNinjaFile) {
		if ok, _ := fileExists(file); ok {
			distGzipFile(ctx, config, file, "soong_ui/soong")
		}
	}
	distFile(ctx, config, config.SoongVarsFile(), "soong_ui/soong")
	distFile(ctx, config, config.SoongExtraVarsFile(), "soong_ui/soong")

	if !config.SkipKati() {
		distGzipFile(ctx, config, config.SoongAndroidMk(), "soong_ui/soong")
		distGzipFile(ctx, config, config.SoongMakeVarsMk(), "soong_ui/soong")
	} else {
		distGzipFile(ctx, config, config.SoongPhonyNinjaFile(), "soong_ui/soong")
		distGzipFile(ctx, config, config.SoongDistNinjaFile(), "soong_ui/soong")
		distGzipFile(ctx, config, config.SoongNoDistNinjaFile(), "soong_ui/soong")
	}

	if config.JsonModuleGraph() {
		distGzipFile(ctx, config, config.ModuleGraphFile(), "soong_ui/soong")
	}

	if config.ninjaCommand == NINJA_SISO {
		distFile(ctx, config, config.SisoConfigFile(true), "soong_ui/bootstrap")
		distFile(ctx, config, config.SisoDepsFile(true), "soong_ui/bootstrap")
		distFile(ctx, config, config.SisoFsStateFile(true), "soong_ui/bootstrap")
		distFile(ctx, config, config.SisoFilegroupsFile(true), "soong_ui/bootstrap")
	}
}

// checkGlobs manages the globs that cause soong to rerun.
//
// When soong_build runs, it will run globs. It will write all the globs
// it ran into the "{finalOutFile}.globs" file. Then every build,
// soong_ui will check that file, rerun the globs, and if they changed
// from the results that soong_build got, update the ".glob_results"
// file, causing soong_build to rerun. The ".glob_results" file will
// be empty on the first run of soong_build, because we don't know
// what the globs are yet, but also remain empty until the globs change
// so that we don't run soong_build a second time unnecessarily.
// Both soong_build and soong_ui will also update a ".globs_time" file
// with the time that they ran at every build. When soong_ui checks
// globs, it only reruns globs whose dependencies are newer than the
// time in the ".globs_time" file.
func checkGlobs(ctx Context, config Config, finalOutFile string) error {
	e := ctx.BeginTrace(metrics.RunSoong, "check_globs")
	defer e.End()
	st := ctx.Status.StartTool()
	st.Status("Running globs...")
	defer st.Finish()

	globsFile, err := os.Open(finalOutFile + ".globs")
	if errors.Is(err, os.ErrNotExist) {
		// if the glob file doesn't exist, make sure the glob_results file exists and is empty.
		if err := os.MkdirAll(filepath.Dir(finalOutFile), 0777); err != nil {
			return err
		}
		return os.WriteFile(finalOutFile+".glob_results", nil, 0666)
	} else if err != nil {
		return err
	}
	defer globsFile.Close()

	globsTimeBytes, err := os.ReadFile(finalOutFile + ".globs_time")
	if errors.Is(err, os.ErrNotExist) {
		globsTimeBytes = []byte("0")
	} else if err != nil {
		return err
	}

	globsTimeMicros, err := strconv.ParseInt(strings.TrimSpace(string(globsTimeBytes)), 10, 64)
	if err != nil {
		return err
	}
	globCheckStartTime := time.Now().UnixMicro()

	hasChangedGlobs, err := pathtools.CheckForChangedGlobs(pathtools.OsFs, globsFile, globsTimeMicros)
	if err != nil {
		fmt.Fprintf(os.Stdout, "\nGlobs changed, rerunning soong...\n")
		fmt.Fprintf(os.Stdout, "%s\n", err.Error())
	}

	if hasChangedGlobs {
		// Write the current time to the glob_results file. We just need
		// some unique value to trigger a rerun, it doesn't matter what it is.
		err = os.WriteFile(
			finalOutFile+".glob_results",
			[]byte(fmt.Sprintf("%d\n", globCheckStartTime)),
			0666,
		)
		if err != nil {
			return err
		}
	} else {
		// Update the globs_time file if there were no changed globs so that we don't
		// rerun globs in the future that we just saw didn't change.
		err = os.WriteFile(
			finalOutFile+".globs_time",
			[]byte(fmt.Sprintf("%d\n", globCheckStartTime)),
			0666,
		)
		if err != nil {
			return err
		}
	}
	return nil
}

// loadSoongBuildMetrics reads out/soong_build_metrics.pb if it was generated by soong_build and copies the
// events stored in it into the soong_ui trace to provide introspection into how long the different phases of
// soong_build are taking.
func loadSoongBuildMetrics(ctx Context, config Config, oldTimestamp time.Time) {
	soongBuildMetricsFile := config.SoongBuildMetrics()
	if metricsStat, err := os.Stat(soongBuildMetricsFile); err != nil {
		ctx.Verbosef("Failed to stat %s: %s", soongBuildMetricsFile, err)
		return
	} else if !metricsStat.ModTime().After(oldTimestamp) {
		ctx.Verbosef("%s timestamp not later after running soong, expected %s > %s",
			soongBuildMetricsFile, metricsStat.ModTime(), oldTimestamp)
		return
	}

	metricsData, err := os.ReadFile(soongBuildMetricsFile)
	if err != nil {
		ctx.Verbosef("Failed to read %s: %s", soongBuildMetricsFile, err)
		return
	}

	soongBuildMetrics := metrics_proto.SoongBuildMetrics{}
	err = proto.Unmarshal(metricsData, &soongBuildMetrics)
	if err != nil {
		ctx.Verbosef("Failed to unmarshal %s: %s", soongBuildMetricsFile, err)
		return
	}
	for _, event := range soongBuildMetrics.Events {
		desc := event.GetDescription()
		if dot := strings.LastIndexByte(desc, '.'); dot >= 0 {
			desc = desc[dot+1:]
		}
		ctx.Tracer.Complete(desc, getThreadID(),
			event.GetStartTime(), event.GetStartTime()+event.GetRealTime())
	}
	for _, event := range soongBuildMetrics.PerfCounters {
		timestamp := event.GetTime()
		for _, group := range event.Groups {
			counters := make([]tracer.Counter, 0, len(group.Counters))
			for _, counter := range group.Counters {
				counters = append(counters, tracer.Counter{
					Name:  counter.GetName(),
					Value: counter.GetValue(),
				})
			}
			ctx.Tracer.CountersAtTime(group.GetName(), getThreadID(), timestamp, counters)
		}
	}
}
