// Copyright 2019 The Android Open Source Project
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

package config

import (
	"strings"

	"android/soong/android"

	cc_config "android/soong/cc/config"
)

var (
	ArmRustFlags            = []string{}
	ArmArchFeatureRustFlags = map[string][]string{}
	ArmLinkFlags            = []string{}

	ArmArchVariantRustFlags = map[string][]string{
		"armv7-a":      []string{},
		"armv7-a-neon": []string{},
		"armv8-a":      []string{},
		"armv8-2a":     []string{},
	}
)

func init() {
	registerToolchainFactory(android.Android, android.Arm, ArmToolchainFactory)

	pctx.StaticVariable("ArmToolchainRustFlags", strings.Join(ArmRustFlags, " "))
	pctx.StaticVariable("ArmToolchainLinkFlags", strings.Join(ArmLinkFlags, " "))

	for variant, rustFlags := range ArmArchVariantRustFlags {
		pctx.StaticVariable("Arm"+variant+"VariantRustFlags",
			strings.Join(rustFlags, " "))
	}

	pctx.StaticVariable("DEVICE_ARM_RUSTC_FLAGS", strings.Join(ArmRustFlags, " "))
}

type toolchainArm struct {
	toolchain32Bit
	toolchainRustFlags []string
	cc_toolchain       cc_config.Toolchain
}

func (t *toolchainArm) RustTriple() string {
	return "armv7-linux-androideabi"
}

func (t *toolchainArm) ToolchainLinkFlags(ctx ToolchainFlagsContext) cc_config.FlagsWithDeps {
	// Prepend the lld flags from cc_config so we stay in sync with cc
	globalFlags := cc_config.FlagsWithDeps{
		Flags: []string{"${config.DeviceGlobalLinkFlags}"},
	}
	armToolchainFlags := cc_config.FlagsWithDeps{
		Flags: []string{"${config.ArmToolchainLinkFlags}"},
	}
	ccFlags := t.cc_toolchain.Ldflags(ctx)
	for i, flag := range ccFlags.Flags {
		ccFlags.Flags[i] = strings.ReplaceAll(flag, "${config.", "${cc_config.")
	}
	return globalFlags.Append(ccFlags).Append(armToolchainFlags)
}

func (t *toolchainArm) ToolchainRustFlags(ctx ToolchainFlagsContext) cc_config.FlagsWithDeps {
	return cc_config.FlagsWithDeps{
		Flags: t.toolchainRustFlags,
	}
}

func (t *toolchainArm) RustFlags() string {
	return "${config.ArmToolchainRustFlags}"
}

func (t *toolchainArm) Supported() bool {
	return true
}

func (toolchainArm) LibclangRuntimeLibraryArch() string {
	return "arm"
}

func ArmToolchainFactory(arch android.Arch) Toolchain {
	toolchainRustFlags := []string{
		"${config.ArmToolchainRustFlags}",
		"${config.Arm" + arch.ArchVariant + "VariantRustFlags}",
	}

	toolchainRustFlags = append(toolchainRustFlags, deviceGlobalRustFlags...)

	for _, feature := range arch.ArchFeatures {
		toolchainRustFlags = append(toolchainRustFlags, ArmArchFeatureRustFlags[feature]...)
	}

	cc_toolchain := cc_config.FindToolchain(android.Android, arch, false)
	return &toolchainArm{
		toolchainRustFlags: toolchainRustFlags,
		cc_toolchain:       cc_toolchain,
	}
}
