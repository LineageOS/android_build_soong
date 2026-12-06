//
// Copyright (C) 2021 The Android Open Source Project
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//

package rust

import (
	"path"
	"path/filepath"
	"reflect"
	"strings"
	"unicode"

	"android/soong/android"
	"android/soong/cc"
	"android/soong/rust/config"

	"github.com/google/blueprint/pathtools"
	"github.com/google/blueprint/proptools"
)

// This module is used to compile the rust toolchain libraries
// When RUST_PREBUILTS_VERSION is set, the library will generated
// from the given Rust version.
func init() {
	android.RegisterModuleType("rust_toolchain_library",
		rustToolchainLibraryFactory)
	android.RegisterModuleType("rust_toolchain_library_rlib",
		rustToolchainLibraryRlibFactory)
	android.RegisterModuleType("rust_toolchain_library_dylib",
		rustToolchainLibraryDylibFactory)
	android.RegisterModuleType("rust_stdlib_prebuilt_host",
		rustHostPrebuiltSysrootLibraryFactory)
	android.RegisterModuleType("cc_defaults_rust_static_std",
		ccDefaultsRustStaticStdFactory)
}

type stdlibPrebuiltConfig struct {
	platform string
	os       android.OsType
	arch     []android.ArchType
	triple   []string
}

// prebuiltStdlibConfigs stores metadata on where prebuilt stdlibs are stored for each
// possible build architecture.
var prebuiltStdlibConfigs = []stdlibPrebuiltConfig{
	{
		platform: "linux-x86",
		os:       android.Linux,
		arch:     []android.ArchType{android.X86_64, android.X86},
		triple:   []string{"x86_64-unknown-linux-gnu", "i686-unknown-linux-gnu"},
	},
	{
		platform: "linux-musl-x86",
		os:       android.LinuxMusl,
		arch:     []android.ArchType{android.X86_64, android.X86},
		triple:   []string{"x86_64-unknown-linux-musl", "i686-unknown-linux-musl"},
	},
	{
		platform: "linux-arm64",
		os:       android.LinuxMusl,
		arch:     []android.ArchType{android.Arm64},
		triple:   []string{"aarch64-unknown-linux-musl"},
	},
	{
		platform: "darwin",
		os:       android.Darwin,
		arch:     []android.ArchType{android.X86_64, android.Arm64},
		triple:   []string{"x86_64-apple-darwin", "aarch64-apple-darwin"},
	},
}

// prebuiltStdlibConfigByOsAndArch stores the same data as prebuiltStdlibConfigs indexed by os and arch
// for faster lookup.
var prebuiltStdlibConfigByOsAndArch = map[android.OsType]map[android.ArchType]stdlibPrebuiltConfig{}

func init() {
	// Initialize prebuiltStdlibConfigByOsAndArch with the data from prebuiltStdlibConfigs.
	for _, stdlib := range prebuiltStdlibConfigs {
		if prebuiltStdlibConfigByOsAndArch[stdlib.os] == nil {
			prebuiltStdlibConfigByOsAndArch[stdlib.os] = make(map[android.ArchType]stdlibPrebuiltConfig)
		}
		for _, arch := range stdlib.arch {
			prebuiltStdlibConfigByOsAndArch[stdlib.os][arch] = stdlib
		}
	}
}

type toolchainLibraryProperties struct {
	// path to the toolchain crate root, relative to the top of the toolchain source
	Toolchain_crate_root *string `android:"arch_variant"`
	// path to the rest of the toolchain srcs, relative to the top of the toolchain source
	Toolchain_srcs []string `android:"arch_variant"`
}

type toolchainLibraryDecorator struct {
	*libraryDecorator
	Properties toolchainLibraryProperties
}

// toolchainCrateRoot implements toolchainCompiler.
func (t *toolchainLibraryDecorator) toolchainCrateRoot() *string {
	return t.Properties.Toolchain_crate_root
}

// toolchainSrcs implements toolchainCompiler.
func (t *toolchainLibraryDecorator) toolchainSrcs() []string {
	return t.Properties.Toolchain_srcs
}

// rust_toolchain_library produces all rust variants.
func rustToolchainLibraryFactory() android.Module {
	module, library := NewRustLibrary(android.HostAndDeviceSupported)
	library.BuildOnlyRust()

	return initToolchainLibrary(module, library)
}

// rust_toolchain_library_dylib produces a dylib.
func rustToolchainLibraryDylibFactory() android.Module {
	module, library := NewRustLibrary(android.HostAndDeviceSupported)
	library.BuildOnlyDylib()

	return initToolchainLibrary(module, library)
}

// rust_toolchain_library_rlib produces an rlib.
func rustToolchainLibraryRlibFactory() android.Module {
	module, library := NewRustLibrary(android.HostAndDeviceSupported)
	library.BuildOnlyRlib()

	return initToolchainLibrary(module, library)
}

func initToolchainLibrary(module *Module, library *libraryDecorator) android.Module {
	toolchainLibrary := &toolchainLibraryDecorator{
		libraryDecorator: library,
	}
	module.compiler = toolchainLibrary
	module.AddProperties(&toolchainLibrary.Properties)
	android.AddLoadHook(module, rustSetToolchainSource)

	return module.Init()
}

type toolchainCompiler interface {
	toolchainCrateRoot() *string
	toolchainSrcs() []string
}

var _ toolchainCompiler = (*toolchainLibraryDecorator)(nil)

func rustSetToolchainSource(ctx android.LoadHookContext) {
	if toolchainLib, ok := ctx.Module().(*Module).compiler.(toolchainCompiler); ok {
		prefix := filepath.Join(GetRustPrebuiltVersion(ctx))
		versionedCrateRoot := path.Join(prefix, android.String(toolchainLib.toolchainCrateRoot()))
		versionedSrcs := make([]string, len(toolchainLib.toolchainSrcs()))
		for i, src := range toolchainLib.toolchainSrcs() {
			versionedSrcs[i] = path.Join(prefix, src)
		}

		type props struct {
			Crate_root *string
			Srcs       []string
		}
		p := &props{}
		p.Crate_root = &versionedCrateRoot
		p.Srcs = versionedSrcs
		ctx.AppendProperties(p)
	} else {
		ctx.ModuleErrorf("Called rustSetToolchainSource on a non-Toolchain Module.")
	}
}

// GetRustPrebuiltVersion returns the RUST_PREBUILTS_VERSION env var, or the default version if it is not defined.
func GetRustPrebuiltVersion(ctx android.LoadHookContext) string {
	return ctx.Config().GetenvWithDefault("RUST_PREBUILTS_VERSION", config.RustDefaultVersion)
}

type hostPrebuiltTargetProps struct {
	Suffix *string
	Dylib  struct {
		Srcs []string
	}
	Rlib struct {
		Srcs []string
	}
	Link_dirs          []string
	Enabled            *bool
	Force_use_prebuilt *bool
}

type hostPrebuiltProps struct {
	Name    *string
	Enabled *bool
	Target  struct {
		Linux_glibc_x86_64 hostPrebuiltTargetProps
		Linux_glibc_x86    hostPrebuiltTargetProps
		Linux_musl_x86_64  hostPrebuiltTargetProps
		Linux_musl_x86     hostPrebuiltTargetProps
		Linux_musl_arm64   hostPrebuiltTargetProps
		Darwin_arm64       hostPrebuiltTargetProps
		Darwin_x86_64      hostPrebuiltTargetProps
	}
}

// rust_stdlib_prebuilt_host defines a module that will point to the prebuilt stdlib crates that match
// toolchain for the build architecture.
func rustHostPrebuiltSysrootLibraryFactory() android.Module {
	module, _ := NewPrebuiltLibrary(android.HostSupported)
	android.AddLoadHook(module, constructLibProps( /*rlib=*/ true /*solib=*/, true))
	return module.Init()
}

func constructLibProps(rlib, solib bool) func(ctx android.LoadHookContext) {
	return func(ctx android.LoadHookContext) {
		rustDir := path.Join(GetRustPrebuiltVersion(ctx), "lib", "rustlib")
		name := android.RemoveOptionalPrebuiltPrefix(ctx.ModuleName())
		_, platform := filepath.Split(ctx.ModuleDir())
		name = strings.Replace(name, ".rust_sysroot", "", -1)
		name = strings.Replace(name, "."+platform, "", -1)

		p := hostPrebuiltProps{}
		p.Enabled = proptools.BoolPtr(false)

		for _, stdlib := range prebuiltStdlibConfigs {
			if platform == stdlib.platform {
				for i := range stdlib.arch {
					props := targetPropsByOsAndArch[hostPrebuiltProps, hostPrebuiltTargetProps](&p, stdlib.os, stdlib.arch[i])
					props.addPrebuiltToTarget(ctx, name, rustDir, platform, stdlib.triple[i], rlib, solib)
				}
			}
		}

		ctx.AppendProperties(&p)
	}
}

func (target *hostPrebuiltTargetProps) addPrebuiltToTarget(ctx android.LoadHookContext, libName, rustDir, platform, arch string, rlib, solib bool) {
	dir := path.Join(rustDir, arch, "lib")
	target.Link_dirs = []string{dir}
	target.Enabled = proptools.BoolPtr(true)
	target.Force_use_prebuilt = proptools.BoolPtr(true)
	if rlib {
		rlib, suffix := getPrebuilt(ctx, dir, libName, ".rlib")
		if rlib != "" {
			target.Rlib.Srcs = []string{rlib}
			target.Suffix = proptools.StringPtr(suffix)
		} else {
			target.Enabled = proptools.BoolPtr(false)
		}
	}
	if solib {
		// The suffixes are the same between the dylib and the rlib,
		// so it's okay if we overwrite the rlib suffix
		var soSuffix string
		if strings.Contains(platform, "darwin") {
			soSuffix = ".dylib"
		} else {
			soSuffix = ".so"
		}
		dylib, suffix := getPrebuilt(ctx, dir, libName, soSuffix)
		if dylib != "" {
			target.Dylib.Srcs = []string{dylib}
			target.Suffix = proptools.StringPtr(suffix)
		} else {
			target.Enabled = proptools.BoolPtr(false)
		}
	}
}

// cc_defaults_rust_static_std defines a cc_defaults module that contains the correct whole_static_libs properties
// for each possible architecture in order to statically include the rust libstd into a cc module.  When a module's
// os and architecture matches the build os and architecture it must use the prebuilt libstd included with the
// toolchain, otherwise it must use the libstd built from source.
func ccDefaultsRustStaticStdFactory() android.Module {
	module := cc.DefaultsFactory()
	android.AddLoadHook(module, ccDefaultsRustStaticStdHook)
	return module
}

func ccDefaultsRustStaticStdHook(ctx android.LoadHookContext) {
	type targetProps struct {
		Whole_static_libs []string
	}
	type props struct {
		Target struct {
			Android            targetProps
			Linux_glibc_x86_64 targetProps
			Linux_glibc_x86    targetProps
			Linux_musl_x86_64  targetProps
			Linux_musl_x86     targetProps
			Linux_musl_arm64   targetProps
			Darwin_arm64       targetProps
			Darwin_x86_64      targetProps
		}
	}

	p := props{}

	for _, stdlibConfig := range prebuiltStdlibConfigs {
		for i := range stdlibConfig.arch {
			stdlib := stdlibModuleName(stdlibConfig.os, stdlibConfig.arch[i],
				ctx.Config().BuildOS, ctx.Config().BuildArch, "libstd")
			targetProps := targetPropsByOsAndArch[props, targetProps](&p, stdlibConfig.os, stdlibConfig.arch[i])
			targetProps.Whole_static_libs = []string{stdlib}
		}
	}

	// Android always uses the standard library built from source
	p.Target.Android.Whole_static_libs = []string{"libstd"}

	ctx.AppendProperties(&p)
}

// stdlibModuleName returns the name of the stdlib module that should be used for the given module os and arch.
func stdlibModuleName(moduleOs android.OsType, moduleArch android.ArchType,
	buildOs android.OsType, buildArch android.ArchType, stdlib string) string {
	prebuiltStdlibConfig := prebuiltStdlibConfigByOsAndArch[moduleOs][moduleArch]
	if prebuiltStdlibConfig.platform != "" &&
		buildOs == prebuiltStdlibConfig.os &&
		buildArch == prebuiltStdlibConfig.arch[0] {
		return strings.TrimPrefix(stdlib, "prebuilt_") + "." + prebuiltStdlibConfig.platform
	}
	return stdlib
}

// getPrebuilt returns the module relative Rust library path and the suffix hash.
func getPrebuilt(ctx android.LoadHookContext, dir, lib, extension string) (string, string) {
	globPath := path.Join(ctx.ModuleDir(), dir, lib) + "-*" + extension
	libMatches := ctx.GlobPaths(pathtools.GlobArgs{Pattern: globPath})

	if len(libMatches) > 1 {
		ctx.ModuleErrorf("Unexpected number of matches for prebuilt libraries at path %q, found %d matches", globPath, len(libMatches))
		return "", ""
	} else if len(libMatches) == 0 {
		// On the main-plus-rust branch when testing prerelease rust toolchains only the linux-x86
		// toolchain exists at the version specified by RUST_PREBUILTS_VERSION, so don't treat missing
		// prebuilts as an error.
		return "", ""
	}

	// Collect the suffix by trimming the extension from the Base, then removing the library name and hyphen.
	suffix := strings.TrimSuffix(libMatches[0].Base(), extension)[len(lib)+1:]

	// Get the relative path from the match by trimming out the module directory.
	relPath := strings.TrimPrefix(libMatches[0].String(), ctx.ModuleDir()+"/")

	return relPath, suffix
}

// targetPropsByOsAndArch takes a pointer to a struct with a Target field and returns a pointer to
// a field inside the Target struct with name is Os_arch.
func targetPropsByOsAndArch[T, U any](p *T, os android.OsType, arch android.ArchType) *U {
	target := reflect.ValueOf(p).Elem().FieldByName("Target")
	fieldName := os.String() + "_" + arch.String()
	fieldName = string(unicode.ToUpper(rune(fieldName[0]))) + fieldName[1:]
	field := target.FieldByName(fieldName)
	if !field.IsValid() {
		return nil
	}
	return field.Addr().Interface().(*U)
}
