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
	x86RustFlags            = []string{}
	x86ArchFeatureRustFlags = map[string][]string{}
	x86LinkFlags            = []string{}

	x86ArchVariantRustFlags = map[string][]string{
		"":                            []string{},
		"alderlake":                   []string{"-C target-cpu=alderlake"},
		"atom":                        []string{"-C target-cpu=atom"},
		"broadwell":                   []string{"-C target-cpu=broadwell"},
		"goldmont":                    []string{"-C target-cpu=goldmont"},
		"goldmont-plus":               []string{"-C target-cpu=goldmont-plus"},
		"goldmont-without-sha-xsaves": []string{"-C target-cpu=goldmont", "-C target-feature=-sha,-xsaves"},
		"haswell":                     []string{"-C target-cpu=haswell"},
		"ivybridge":                   []string{"-C target-cpu=ivybridge"},
		"pantherlake":                 []string{"-C target-cpu=pantherlake"},
		"sandybridge":                 []string{"-C target-cpu=nehalem"},
		"silvermont":                  []string{"-C target-cpu=silvermont"},
		"skylake":                     []string{"-C target-cpu=skylake"},
		//TODO: Add target-cpu=stoneyridge when rustc supports it.
		"stoneyridge": []string{""},
		"tremont":     []string{"-C target-cpu=tremont"},
		// use prescott for x86_64, like cc/config/x86_device.go
		"x86_64": []string{"-C target-cpu=prescott"},
	}
)

func init() {
	registerToolchainFactory(android.Android, android.X86, x86ToolchainFactory)

	pctx.StaticVariable("X86ToolchainRustFlags", strings.Join(x86RustFlags, " "))
	pctx.StaticVariable("X86ToolchainLinkFlags", strings.Join(x86LinkFlags, " "))

	for variant, rustFlags := range x86ArchVariantRustFlags {
		pctx.StaticVariable("X86"+variant+"VariantRustFlags",
			strings.Join(rustFlags, " "))
	}

	pctx.StaticVariable("DEVICE_X86_RUSTC_FLAGS", strings.Join(x86RustFlags, " "))
}

type toolchainX86 struct {
	toolchain32Bit
	toolchainRustFlags []string
	cc_toolchain       cc_config.Toolchain
}

func (t *toolchainX86) RustTriple() string {
	return "i686-linux-android"
}

func (t *toolchainX86) ToolchainLinkFlags(ctx ToolchainFlagsContext) cc_config.FlagsWithDeps {
	// Prepend the lld flags from cc_config so we stay in sync with cc
	deviceGlobalLinkFlags := cc_config.FlagsWithDeps{
		Flags: []string{"${config.DeviceGlobalLinkFlags}"},
	}
	x86ToolchainLinkFlags := cc_config.FlagsWithDeps{
		Flags: []string{"${config.X86ToolchainLinkFlags}"},
	}
	ccFlags := t.cc_toolchain.Ldflags(ctx)
	for i, flag := range ccFlags.Flags {
		ccFlags.Flags[i] = strings.ReplaceAll(flag, "${config.", "${cc_config.")
	}
	return deviceGlobalLinkFlags.Append(ccFlags).Append(x86ToolchainLinkFlags)
}

func (t *toolchainX86) ToolchainRustFlags(ctx ToolchainFlagsContext) cc_config.FlagsWithDeps {
	return cc_config.FlagsWithDeps{
		Flags: t.toolchainRustFlags,
	}
}

func (t *toolchainX86) RustFlags() string {
	return "${config.X86ToolchainRustFlags}"
}

func (t *toolchainX86) Supported() bool {
	return true
}

func (toolchainX86) LibclangRuntimeLibraryArch() string {
	return "i686"
}

func x86ToolchainFactory(arch android.Arch) Toolchain {
	toolchainRustFlags := []string{
		"${config.X86ToolchainRustFlags}",
		"${config.X86" + arch.ArchVariant + "VariantRustFlags}",
	}

	toolchainRustFlags = append(toolchainRustFlags, deviceGlobalRustFlags...)

	for _, feature := range arch.ArchFeatures {
		toolchainRustFlags = append(toolchainRustFlags, x86ArchFeatureRustFlags[feature]...)
	}

	cc_toolchain := cc_config.FindToolchain(android.Android, arch, false)
	return &toolchainX86{
		toolchainRustFlags: toolchainRustFlags,
		cc_toolchain:       cc_toolchain,
	}
}
