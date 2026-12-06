// Copyright 2021 Google Inc. All rights reserved.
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
	"strings"

	"android/soong/android"
	"android/soong/cc/config"

	"github.com/google/blueprint"
)

// This flag needs to be in both CFlags and LdFlags to ensure correct symbol ordering
// TODO(yikong): -fsample-profile-use-profi is going to be the default in clang-r584948. Turn on the
// flag in advance to isolate the performance difference. Remove the flag once updated past r584948.
const afdoFlagsFormat = "-fprofile-sample-use=%s -fsample-profile-use-profi"

type AfdoProperties struct {
	// Afdo allows developers self-service enroll for
	// automatic feedback-directed optimization using profile data.
	Afdo bool

	AfdoDep bool `blueprint:"mutated"`
}

type afdo struct {
	Properties AfdoProperties
}

func (afdo *afdo) props() []interface{} {
	return []interface{}{&afdo.Properties}
}

func (afdo *afdo) begin(ctx BaseModuleContext) {
	// Disable on eng builds for faster build.
	if ctx.Config().Eng() {
		afdo.Properties.Afdo = false
	}
	// Disable for native coverage builds.
	if ctx.DeviceConfig().NativeCoverageEnabled() {
		afdo.Properties.Afdo = false
	}
}

// afdoEnabled returns true for binaries and shared libraries
// that set afdo prop to True.
func (afdo *afdo) afdoEnabled() bool {
	return afdo != nil && afdo.Properties.Afdo
}

func (afdo *afdo) isAfdoCompile(ctx ModuleContext) bool {
	info, ok := getFdoProfileInfoFromDep(ctx)
	return !ctx.Host() && (afdo.Properties.Afdo || afdo.Properties.AfdoDep) && ok && (info.Path != nil)
}

func getFdoProfileInfoFromDep(ctx ModuleContext) (FdoProfileInfo, bool) {
	fdoProfileDeps := ctx.GetDirectDepsProxyWithTag(FdoProfileTag)
	if len(fdoProfileDeps) > 0 {
		return android.OtherModuleProvider(ctx, fdoProfileDeps[0], FdoProfileProvider)
	}
	return FdoProfileInfo{}, false
}

func (afdo *afdo) flags(ctx ModuleContext, flags Flags) Flags {
	if ctx.Host() {
		return flags
	}

	if afdo.Properties.Afdo || afdo.Properties.AfdoDep {
		// Emit additional debug info for AutoFDO
		flags.Local.CFlags = flags.Local.CFlags.PrependNoDeps("-fdebug-info-for-profiling")
		// We use `-funique-internal-linkage-names` to associate profiles to the right internal
		// functions. This option should be used before generating a profile. Because a profile
		// generated for a binary without unique names doesn't work well building a binary with
		// unique names (they have different internal function names).
		// To avoid a chicken-and-egg problem, we enable `-funique-internal-linkage-names` when
		// `afdo=true`, whether a profile exists or not.
		// The profile can take effect in three steps:
		// 1. Add `afdo: true` in Android.bp, and build the binary.
		// 2. Collect an AutoFDO profile for the binary.
		// 3. Make the profile searchable by the build system. So it's used the next time the binary
		//	  is built.
		flags.Local.CFlags = flags.Local.CFlags.PrependNoDeps("-funique-internal-linkage-names")
		// Flags for Flow Sensitive AutoFDO
		flags.Local.CFlags = flags.Local.CFlags.PrependNoDeps("-mllvm", "-enable-fs-discriminator=true")
		flags.Local.LdFlags = flags.Local.LdFlags.PrependNoDeps("-Wl,-mllvm,-enable-fs-discriminator=true")
		// TODO(b/266595187): Remove the following feature once it is enabled in LLVM by default.
		flags.Local.CFlags = flags.Local.CFlags.PrependNoDeps("-mllvm", "-improved-fs-discriminator=true")
		flags.Local.LdFlags = flags.Local.LdFlags.PrependNoDeps("-Wl,-mllvm,-improved-fs-discriminator=true")
	}
	if fdoProfileInfo, ok := getFdoProfileInfoFromDep(ctx); ok && fdoProfileInfo.Path != nil {
		fdoProfilePath := fdoProfileInfo.Path
		// The flags are prepended to allow overriding.
		profileUseFlag := config.FlagsWithDeps{
			Flags: []string{fmt.Sprintf(afdoFlagsFormat, fdoProfilePath)},
			Deps:  []android.Path{fdoProfilePath},
		}
		if !fdoProfileInfo.IncompleteCoverage {
			profileUseFlag = profileUseFlag.AppendNoDeps(" -fprofile-sample-accurate")
		} else {
			profileUseFlag = profileUseFlag.AppendNoDeps(" -fno-profile-sample-accurate")
		}
		flags.Local.CFlags = flags.Local.CFlags.Prepend(profileUseFlag)
		// Salvage stale profile by fuzzy matching and use the remapped location for sample profile query.
		flags.Local.CFlags = flags.Local.CFlags.PrependNoDeps("-mllvm", "--salvage-stale-profile=true")
		flags.Local.CFlags = flags.Local.CFlags.PrependNoDeps("-mllvm", "--salvage-stale-profile-max-callsites=2000")
		// Salvage stale profile by fuzzy matching renamed functions.
		// FIXME(yikong): Disabled due to producing non-deterministic output when used along with
		// --salvage-stale-profile.
		// flags.Local.CFlags = append([]string{"-mllvm", "--salvage-unused-profile=true"}, flags.Local.CFlags...)
		flags.Local.LdFlags = flags.Local.LdFlags.PrependNoDeps("-Wl,-mllvm,-no-warn-sample-unused=true")
		flags.Local.LdFlags = flags.Local.LdFlags.Prepend(profileUseFlag)
		// Enable Machine Function Splitting on ARM64.
		if ctx.Config().GetBuildFlagBool("RELEASE_BUILD_AFDO_ENABLE_MFS") {
			if ctx.Arch().ArchType == android.Arm64 {
				flags.Local.CFlags = flags.Local.CFlags.PrependNoDeps("-fsplit-machine-functions")
				flags.Local.LdFlags = flags.Local.LdFlags.PrependNoDeps("-Wl,-mllvm,-enable-split-machine-functions")
			}
		}
		// Use extended TSP for basic block placement.
		if ctx.Config().GetBuildFlagBool("RELEASE_BUILD_AFDO_ENABLE_EXT_TSP") {
			if ctx.Arch().ArchType == android.Arm64 {
				flags.Local.CFlags = flags.Local.CFlags.PrependNoDeps("-mllvm", "-enable-ext-tsp-block-placement=1")
				flags.Local.LdFlags = flags.Local.LdFlags.PrependNoDeps("-Wl,-mllvm,-enable-ext-tsp-block-placement=1")
			}
		}
	}

	return flags
}

func (a *afdo) addDep(ctx android.BottomUpMutatorContext, fdoProfileTarget string) {
	if fdoProfileName, err := ctx.DeviceConfig().AfdoProfile(fdoProfileTarget); fdoProfileName != "" && err == nil {
		ctx.AddFarVariationDependencies(
			[]blueprint.Variation{
				{Mutator: "arch", Variation: ctx.Target().ArchVariation()},
				{Mutator: "os", Variation: "android"},
			},
			FdoProfileTag,
			fdoProfileName)
	}
}

func afdoPropagateViaDepTag(tag blueprint.DependencyTag) bool {
	libTag, isLibTag := tag.(libraryDependencyTag)
	// Do not recurse down non-static dependencies
	if isLibTag {
		return libTag.static()
	} else {
		return tag == objDepTag || tag == reuseObjTag || tag == staticVariantTag || tag == bundleDepTag
	}
}

// afdoTransitionMutator creates afdo variants of cc modules.
type afdoTransitionMutator struct{}

func (a *afdoTransitionMutator) Split(ctx android.BaseModuleContext) []string {
	return []string{""}
}

func (a *afdoTransitionMutator) SplitOnDemand(ctx android.BaseModuleContext) []string {
	return nil
}

func (a *afdoTransitionMutator) OutgoingTransition(ctx android.OutgoingTransitionContext, sourceVariation string) string {
	if ctx.Host() {
		return ""
	}

	if m, ok := ctx.Module().(*Module); ok && m.afdo != nil {
		if !afdoPropagateViaDepTag(ctx.DepTag()) {
			return ""
		}

		if sourceVariation != "" {
			return sourceVariation
		}

		if !m.afdo.afdoEnabled() {
			return ""
		}

		// TODO(b/324141705): this is designed to prevent propagating AFDO from static libraries that have afdo: true set, but
		//  it should be m.staticLibrary() so that static binaries use AFDO variants of dependencies.
		if m.static() {
			return ""
		}

		if m.bundleStatic() {
			return ""
		}

		return encodeTarget(ctx.Module().Name())
	}
	return ""
}

func (a *afdoTransitionMutator) IncomingTransition(ctx android.IncomingTransitionContext, incomingVariation string) string {
	if m, ok := ctx.Module().(*Module); ok && m.afdo != nil {
		return incomingVariation
	}
	return ""
}

func (a *afdoTransitionMutator) Mutate(ctx android.BottomUpMutatorContext, variation string) {
	if m, ok := ctx.Module().(*Module); ok && m.afdo != nil {
		if !m.Enabled(ctx) {
			return
		}
		if variation == "" {
			// The empty variation is either a module that has enabled AFDO for itself, or the non-AFDO
			// variant of a dependency.
			if m.afdo.afdoEnabled() && !m.staticLibrary() && !m.bundleStatic() && !m.Host() {
				m.afdo.addDep(ctx, ctx.ModuleName())
			}
		} else {
			// The non-empty variation is the AFDO variant of a dependency of a module that enabled AFDO
			// for itself.
			m.Properties.PreventInstall = true
			m.Properties.HideFromMake = true
			m.afdo.Properties.AfdoDep = true
			m.afdo.addDep(ctx, decodeTarget(variation))
		}
	}
}

// Encode target name to variation name.
func encodeTarget(target string) string {
	if target == "" {
		return ""
	}
	return "afdo-" + target
}

// Decode target name from variation name.
func decodeTarget(variation string) string {
	if variation == "" {
		return ""
	}
	return strings.TrimPrefix(variation, "afdo-")
}
