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

package cc

import (
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"android/soong/android"

	"github.com/google/blueprint"
	"github.com/google/blueprint/pathtools"
)

//go:generate go run ../../blueprint/gobtools/codegen

type lsdumpTag string

const (
	apexLsdumpTag     lsdumpTag = "APEX"
	llndkLsdumpTag    lsdumpTag = "LLNDK"
	platformLsdumpTag lsdumpTag = "PLATFORM"
	productLsdumpTag  lsdumpTag = "PRODUCT"
	vendorLsdumpTag   lsdumpTag = "VENDOR"
)

// Return the prebuilt ABI dump directory for a tag; an empty string for an opt-in dump.
func (tag *lsdumpTag) dirName() string {
	switch *tag {
	case apexLsdumpTag:
		return "platform"
	case llndkLsdumpTag:
		return "vndk"
	default:
		return ""
	}
}

// @auto-generate: gob
type taggedLsDump struct {
	tag      lsdumpTag
	dumpFile android.Path
}

// @auto-generate: gob
type TaggedLsDumpsInfo []taggedLsDump

var TaggedLsDumpsInfoProvider = blueprint.NewProvider[TaggedLsDumpsInfo]()

// Properties for ABI compatibility checker in Android.bp.
type HeaderAbiCheckerProperties struct {
	// Enable ABI checks (even if this is not an LLNDK/VNDK lib)
	Enabled *bool

	// Path to a symbol file that specifies the symbols to be included in the generated
	// ABI dump file
	Symbol_file *string `android:"path"`

	// Symbol versions that should be ignored from the symbol file
	Exclude_symbol_versions []string

	// Symbol tags that should be ignored from the symbol file
	Exclude_symbol_tags []string

	// Run checks on all APIs (in addition to the ones referred by
	// one of exported ELF symbols.)
	Check_all_apis *bool

	// Extra flags passed to header-abi-diff
	Diff_flags []string

	// Opt-in reference dump directories
	Ref_dump_dirs []string
}

func (props *HeaderAbiCheckerProperties) enabled() bool {
	return Bool(props.Enabled)
}

func (props *HeaderAbiCheckerProperties) explicitlyDisabled() bool {
	return !BoolDefault(props.Enabled, true)
}

type SAbiProperties struct {
	// Whether ABI dump should be created for this module.
	// Set by `sabiTransitionMutator` if this module is a shared library that needs ABI check,
	// or a static library that is depended on by an ABI checked library.
	ShouldCreateSourceAbiDump bool `blueprint:"mutated"`

	// Include directories that may contain ABI information exported by a library.
	// These directories are passed to the header-abi-dumper.
	ReexportedIncludes       []string `blueprint:"mutated"`
	ReexportedSystemIncludes []string `blueprint:"mutated"`
}

type sabi struct {
	Properties SAbiProperties
}

func (sabi *sabi) props() []interface{} {
	return []interface{}{&sabi.Properties}
}

func (sabi *sabi) flags(ctx ModuleContext, flags Flags) Flags {
	flags.Local.ToolingCFlags = flags.Local.CFlags
	flags.Global.ToolingCFlags = flags.Global.CFlags
	flags.Local.ToolingCppFlags = flags.Local.CppFlags
	flags.Global.ToolingCppFlags = flags.Global.CppFlags
	return flags
}

// Returns true if ABI dump should be created for this library, either because library is ABI
// checked or is depended on by an ABI checked library.
// Could be called as a nil receiver.
func (sabi *sabi) shouldCreateSourceAbiDump() bool {
	return sabi != nil && sabi.Properties.ShouldCreateSourceAbiDump
}

// Returns a slice of strings that represent the ABI dumps generated for this module.
func classifySourceAbiDump(m VersionedLinkableInterface) []lsdumpTag {
	result := []lsdumpTag{}
	headerAbiChecker := m.GetHeaderAbiCheckerProperties()
	if headerAbiChecker.explicitlyDisabled() {
		return result
	}
	if !m.InProduct() && !m.InVendor() {
		if m.IsImplementationForLLNDKPublic() {
			result = append(result, llndkLsdumpTag)
		}
		if m.HasStubsVariants() {
			result = append(result, apexLsdumpTag)
		}
		if headerAbiChecker.enabled() {
			result = append(result, platformLsdumpTag)
		}
	} else if headerAbiChecker.enabled() {
		if m.InProduct() {
			result = append(result, productLsdumpTag)
		}
		if m.InVendor() {
			result = append(result, vendorLsdumpTag)
		}
	}
	return result
}

type shouldCreateAbiDumpContext interface {
	android.ModuleProviderContext
	Module() android.Module
	Config() android.Config
}

var _ shouldCreateAbiDumpContext = android.ModuleContext(nil)
var _ shouldCreateAbiDumpContext = android.OutgoingTransitionContext(nil)

// Called from sabiTransitionMutator to check whether ABI dumps should be created for this module.
// ctx should be wrapping a native library type module.
func shouldCreateSourceAbiDumpForLibrary(ctx shouldCreateAbiDumpContext) bool {
	m, ok := ctx.Module().(VersionedLinkableInterface)
	if !ok {
		return false
	}

	if !m.CcLibrary() {
		return false
	}

	// Only generate ABI dump for device modules.
	if !m.Device() {
		return false
	}

	// Don't create ABI dump for static libraries
	// The sabi variant will be propagated to dependencies of ABI checked libraries.
	// We don't exclude Rust libraries here because they may be whole-static'd by
	// CC libraries. Because they don't provide object files for the CC library
	// to produce ABI dumps for, they need to provide their own ABI dump files.
	if m.Static() && !m.RustLibraryInterface() {
		return false
	}

	// Module is shared library type.

	// Don't check uninstallable modules.
	if m.IsHideFromMake() {
		return false
	}

	// Don't check ramdisk or recovery variants. Only check core, vendor or product variants.
	if m.InRamdisk() || m.InVendorRamdisk() || m.InOtaRecoveryRamdisk() || m.InRecovery() {
		return false
	}

	// Don't create ABI dump for prebuilts.
	if m.IsPrebuilt() || m.IsSnapshotPrebuilt() {
		return false
	}

	// Coverage builds have extra symbols.
	if m.IsCoverageVariant() {
		return false
	}

	// Some sanitizer variants may have different ABI.
	if s, ok := m.(PlatformSanitizeable); ok {
		if !s.IsSanitizerProductionSafe() {
			return false
		}
	}

	// Don't create ABI dump for stubs.
	if m.IsNDKStubLibrary() || m.IsLlndk() || m.IsStubs() {
		return false
	}

	apexInfo, _ := android.ModuleProvider(ctx, android.ApexInfoProvider)
	if apexInfo.IsForPlatform() {
		// Bionic libraries that are installed to the bootstrap directory are not ABI checked.
		// Only the runtime APEX variants, which are the implementation libraries of bionic NDK stubs,
		// are checked.
		if InstallToBootstrap(m.BaseModuleName(), ctx.Config()) {
			return false
		}
	} else {
		// Don't create ABI dump if this library is for APEX but isn't exported.
		if !m.HasStubsVariants() {
			return false
		}
	}
	return len(classifySourceAbiDump(m)) > 0
}

// Mark the direct and transitive dependencies of libraries that need ABI check, so that ABI dumps
// of their dependencies would be generated.
type sabiTransitionMutator struct{}

func (s *sabiTransitionMutator) Split(ctx android.BaseModuleContext) []string {
	return []string{""}
}

func (s *sabiTransitionMutator) SplitOnDemand(ctx android.BaseModuleContext) []string {
	return nil
}

func (s *sabiTransitionMutator) OutgoingTransition(ctx android.OutgoingTransitionContext, sourceVariation string) string {
	// Escape hatch to not check any ABI dump.
	if ctx.Config().IsEnvTrue("SKIP_ABI_CHECKS") {
		return ""
	}

	// Only create ABI dump for native shared libraries and their static library dependencies.
	if m, ok := ctx.Module().(VersionedLinkableInterface); ok && m.SabiProperties() != nil {
		if shouldCreateSourceAbiDumpForLibrary(ctx) {
			if IsStaticDepTag(ctx.DepTag()) || ctx.DepTag() == reuseObjTag {
				return "sabi"
			}
		} else if sourceVariation == "sabi" {
			if IsWholeStaticLib(ctx.DepTag()) || ctx.DepTag() == reuseObjTag {
				return "sabi"
			}
		}
	}

	return ""
}

func (s *sabiTransitionMutator) IncomingTransition(ctx android.IncomingTransitionContext, incomingVariation string) string {
	if incomingVariation == "" {
		return ""
	}

	if incomingVariation == "sabi" {
		if m, ok := ctx.Module().(VersionedLinkableInterface); ok && m.SabiProperties() != nil {
			return "sabi"
		}
	}

	return ""
}

func (s *sabiTransitionMutator) Mutate(ctx android.BottomUpMutatorContext, variation string) {
	if m, ok := ctx.Module().(VersionedLinkableInterface); ok && m.SabiProperties() != nil {
		if variation == "sabi" {
			m.SetShouldCreateSourceAbiDump()
			m.HideFromMake()
			m.SetPreventInstall()
		} else if shouldCreateSourceAbiDumpForLibrary(ctx) {
			// Escape hatch to not check any ABI dump.
			if !ctx.Config().IsEnvTrue("SKIP_ABI_CHECKS") {
				m.SetShouldCreateSourceAbiDump()
			}
		}
	}
}

func checkAbiDumpList(ctx android.SingletonContext, stubLibraries []string) {
	lsdumpPaths := TaggedLsDumpsInfo{}
	ctx.VisitAllModuleProxies(func(module android.ModuleProxy) {
		if lsDumps, ok := android.OtherModuleProvider(ctx, module, TaggedLsDumpsInfoProvider); ok {
			lsdumpPaths = append(lsdumpPaths, lsDumps...)
		}
	})
	// Need to sort lsdumpPaths because many threads add to it in a random order
	sort.Slice(lsdumpPaths, func(i, j int) bool {
		tagCompare := strings.Compare(string(lsdumpPaths[i].tag), string(lsdumpPaths[j].tag))
		if tagCompare < 0 {
			return true
		}
		if tagCompare > 0 {
			return false
		}
		return lsdumpPaths[i].dumpFile.String() < lsdumpPaths[j].dumpFile.String()
	})

	// create_reference_dumps.py expects this file in this location.
	lsdumpPathsFile := android.PathForOutput(ctx, "lsdump_paths.txt")
	var lsdumpPathsFileContent strings.Builder
	for _, lsdump := range lsdumpPaths {
		lsdumpPathsFileContent.WriteString(string(lsdump.tag))
		lsdumpPathsFileContent.WriteString(": ")
		lsdumpPathsFileContent.WriteString(lsdump.dumpFile.String())
		lsdumpPathsFileContent.WriteString("\n")
	}
	android.WriteFileRuleVerbatim(ctx, lsdumpPathsFile, lsdumpPathsFileContent.String())

	ctx.Phony("findlsdumps_APEX", lsdumpPathsFile)
	ctx.Phony("findlsdumps_LLNDK", lsdumpPathsFile)
	ctx.Phony("findlsdumps_PLATFORM", lsdumpPathsFile)
	for _, lsdump := range lsdumpPaths {
		ctx.Phony("findlsdumps", lsdump.dumpFile)
		switch lsdump.tag {
		case apexLsdumpTag:
			ctx.Phony("findlsdumps_APEX", lsdump.dumpFile)
		case llndkLsdumpTag:
			ctx.Phony("findlsdumps_LLNDK", lsdump.dumpFile)
		case platformLsdumpTag:
			ctx.Phony("findlsdumps_PLATFORM", lsdump.dumpFile)
		}
	}

	// Check that all ABI reference dumps have corresponding APEX/LLNDK/PLATFORM libraries.
	// Check for superfluous lsdump files. Since lsdumpPaths only covers the
	// libraries that can be built from source in the current build, and prebuilts of
	// Mainline modules may be in use, we also allow the libs in stubLibraries for
	// platform ABIs.
	// In addition, libRS is allowed because it's disabled for RISC-V.

	// Ignore the lack of RELEASE_BOARD_API_LEVEL and use an empty string instead in that case,
	// as make did.
	boardApiLevel, _ := ctx.Config().GetBuildFlag("RELEASE_BOARD_API_LEVEL")
	vndkAbiDumpDir := "prebuilts/abi-dumps/vndk/" + boardApiLevel
	var platformAbiDumpDir string
	if ctx.Config().PlatformSdkCodename() == "REL" {
		platformAbiDumpDir = "prebuilts/abi-dumps/platform/" + ctx.Config().PlatformSdkVersion().String()
	} else {
		platformAbiDumpDir = "prebuilts/abi-dumps/platform/current"
	}

	vndkAbiDumps, err := ctx.Glob(pathtools.GlobArgs{Pattern: vndkAbiDumpDir + "/**/*.so.lsdump"})
	if err != nil {
		ctx.Errorf("%s", err)
	}
	platformAbiDumps, err := ctx.Glob(pathtools.GlobArgs{Pattern: platformAbiDumpDir + "/**/*.so.lsdump"})
	if err != nil {
		ctx.Errorf("%s", err)
	}
	vndkAbiDumpNames := make([]string, 0, len(vndkAbiDumps))
	for _, vndkAbiDump := range vndkAbiDumps {
		vndkAbiDumpNames = append(vndkAbiDumpNames, filepath.Base(vndkAbiDump))
	}
	platformAbiDumpNames := make([]string, 0, len(platformAbiDumps))
	for _, platformAbiDump := range platformAbiDumps {
		platformAbiDumpNames = append(platformAbiDumpNames, filepath.Base(platformAbiDump))
	}

	replacer := strings.NewReplacer(
		".so.apex.lsdump", ".so.lsdump", ".so.llndk.lsdump", ".so.lsdump")
	abiDumpNames := func(tags []lsdumpTag) map[string]bool {
		result := make(map[string]bool)
		for _, lsdump := range lsdumpPaths {
			if slices.Contains(tags, lsdump.tag) {
				name := lsdump.dumpFile.Base()
				result[replacer.Replace(name)] = true
			}
		}
		result["libRS.so.lsdump"] = true
		return result
	}

	getAddedAbiDumps := func(tags []lsdumpTag, toFilter []string) []string {
		toRemove := abiDumpNames(tags)
		return android.FilterListPred(toFilter, func(s string) bool {
			_, ok := toRemove[s]
			return !ok
		})
	}

	var errorMsg string
	addedVndkAbiDumps := getAddedAbiDumps([]lsdumpTag{llndkLsdumpTag}, vndkAbiDumpNames)
	if len(addedVndkAbiDumps) > 0 {
		errorMsg += fmt.Sprintf("Found unexpected ABI reference dump files under %s. It is caused by mismatch between Android.bp and the dump files. Run `find ${ANDROID_BUILD_TOP}/%s '(' -name %s ')' -delete` to delete the dump files.\n", vndkAbiDumpDir, vndkAbiDumpDir, strings.Join(addedVndkAbiDumps, " -or -name "))
	}

	// TODO(b/314010764): Remove LLNDK tag after PLATFORM_SDK_VERSION is upgraded to 35.
	addedPlatformAbiDumps := getAddedAbiDumps([]lsdumpTag{apexLsdumpTag, llndkLsdumpTag, platformLsdumpTag}, platformAbiDumpNames)
	stubLibrariesMap := make(map[string]bool)
	for _, s := range stubLibraries {
		stubLibrariesMap[s+".lsdump"] = true
	}
	addedPlatformAbiDumps = android.FilterListPred(addedPlatformAbiDumps, func(s string) bool {
		_, ok := stubLibrariesMap[s]
		return !ok
	})
	if len(addedPlatformAbiDumps) > 0 {
		errorMsg += fmt.Sprintf("Found unexpected ABI reference dump files under %s. It is caused by mismatch between Android.bp and the dump files. Run `find ${ANDROID_BUILD_TOP}/%s '(' -name %s ')' -delete` to delete the dump files.\n", platformAbiDumpDir, platformAbiDumpDir, strings.Join(addedPlatformAbiDumps, " -or -name "))
	}

	checkAbiDumpListTimestamp := android.PathForOutput(ctx, "check-abi-dump-list-timestamp")
	if len(errorMsg) > 0 {
		android.ErrorRule(ctx, checkAbiDumpListTimestamp, errorMsg)
	} else {
		ctx.Build(pctx, android.BuildParams{
			Rule:   android.TouchRule,
			Output: checkAbiDumpListTimestamp,
		})
	}

	ctx.Phony("check-abi-dump-list", checkAbiDumpListTimestamp)

	// The ABI tool does not support sanitizer and coverage builds.
	if !ctx.DeviceConfig().ClangCoverageEnabled() && !ctx.Config().IsEnvTrue("SKIP_ABI_CHECKS") && len(ctx.Config().SanitizeDevice()) == 0 {
		ctx.Phony("droidcore", checkAbiDumpListTimestamp)
	}
}
