// Copyright 2016 Google Inc. All rights reserved.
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
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"android/soong/android"
	"android/soong/cc/config"

	"github.com/google/blueprint"
	"github.com/google/blueprint/depset"
	"github.com/google/blueprint/pathtools"
	"github.com/google/blueprint/proptools"
)

//go:generate go run ../../blueprint/gobtools/codegen

// LibraryProperties is a collection of properties shared by cc library rules/cc.
type LibraryProperties struct {
	// local file name to pass to the linker as -exported_symbols_list
	Exported_symbols_list *string `android:"path,arch_variant"`
	// local file name to pass to the linker as -unexported_symbols_list
	Unexported_symbols_list *string `android:"path,arch_variant"`
	// local file name to pass to the linker as -force_symbols_not_weak_list
	Force_symbols_not_weak_list *string `android:"path,arch_variant"`
	// local file name to pass to the linker as -force_symbols_weak_list
	Force_symbols_weak_list *string `android:"path,arch_variant"`

	// rename host libraries to prevent overlap with system installed libraries
	Unique_host_soname *bool

	Aidl struct {
		// export headers generated from .aidl sources
		Export_aidl_headers *bool
	}

	Proto struct {
		// export headers generated from .proto sources
		Export_proto_headers *bool
	}

	Sysprop struct {
		// Whether platform owns this sysprop library.
		Platform *bool
	} `blueprint:"mutated"`

	// Static_ndk_lib is true if the static variant of the library is intended for NDK use.
	Static_ndk_lib *bool

	// Force_rust_staticlib will force generation of the Rust staticlib with all Rust
	// dependencies and whole-archive it into the staticlib. This should only be set
	// for static libraries that are intended for use outside of Soong and should not
	// be set on static libraries used within Soong.
	Force_rust_staticlib *bool

	// Generate stubs to make this library accessible to APEXes.
	Stubs StubsProperties `android:"arch_variant"`

	// set the name of the output
	Stem *string `android:"arch_variant"`

	// set suffix of the name of the output
	Suffix *string `android:"arch_variant"`

	// Properties for ABI compatibility checker.
	Header_abi_checker HeaderAbiCheckerProperties

	// In cases where a CC library is simply a wrapper for a Rust FFI static library,
	// indicate that the SABI dumps from the static library should be used.
	Use_whole_static_sabidumps *bool

	Target struct {
		Vendor, Product struct {
			// set suffix of the name of the output
			Suffix *string `android:"arch_variant"`

			Header_abi_checker HeaderAbiCheckerProperties

			// Disable stubs for vendor/product variants
			// This is a workaround to keep `stubs` only for "core" variant (not product/vendor).
			// It would be nice if we could put `stubs` into a `target: { core: {} }`
			// block but it's not supported in soong yet. This could be removed/simplified once we have
			// a better syntax.
			No_stubs bool
		}

		Platform struct {
			Header_abi_checker HeaderAbiCheckerProperties
		}
	}

	// Names of modules to be overridden. Listed modules can only be other shared libraries
	// (in Make or Soong).
	// This does not completely prevent installation of the overridden libraries, but if both
	// binaries would be installed by default (in PRODUCT_PACKAGES) the other library will be removed
	// from PRODUCT_PACKAGES.
	Overrides []string

	// Inject boringssl hash into the shared library.  This is only intended for use by external/boringssl.
	Inject_bssl_hash *bool `android:"arch_variant"`

	// If this is an LLNDK library, properties to describe the LLNDK stubs.  Will be copied from
	// the module pointed to by llndk_stubs if it is set.
	Llndk LlndkLibraryProperties `android:"arch_variant"`

	// If this is a vendor public library, properties to describe the vendor public library stubs.
	Vendor_public_library vendorPublicLibraryProperties
}

type StubsProperties struct {
	// Relative path to the symbol map. The symbol map provides the list of
	// symbols that are exported for stubs variant of this library.
	Symbol_file *string `android:"path,arch_variant"`

	// List versions to generate stubs libs for. The version name "current" is always
	// implicitly added.
	Versions []string

	// Whether to not require the implementation of the library to be installed if a
	// client of the stubs is installed. Defaults to true; set to false if the
	// implementation is made available by some other means, e.g. in a Microdroid
	// virtual machine.
	Implementation_installable *bool
}

// StaticProperties is a properties stanza to affect only attributes of the "static" variants of a
// library module.
type StaticProperties struct {
	Static StaticOrSharedProperties `android:"arch_variant"`
}

// SharedProperties is a properties stanza to affect only attributes of the "shared" variants of a
// library module.
type SharedProperties struct {
	Shared StaticOrSharedProperties `android:"arch_variant"`
}

// StaticOrSharedProperties is an embedded struct representing properties to affect attributes of
// either only the "static" variants or only the "shared" variants of a library module. These override
// the base properties of the same name.
// Use `StaticProperties` or `SharedProperties`, depending on which variant is needed.
// `StaticOrSharedProperties` exists only to avoid duplication.
type StaticOrSharedProperties struct {
	Srcs proptools.Configurable[[]string] `android:"path,arch_variant"`

	Tidy_disabled_srcs []string `android:"path,arch_variant"`

	Tidy_timeout_srcs []string `android:"path,arch_variant"`

	Sanitized Sanitized `android:"arch_variant"`

	Cflags proptools.Configurable[[]string] `android:"arch_variant"`

	Enabled            *bool                            `android:"arch_variant"`
	Whole_static_libs  proptools.Configurable[[]string] `android:"arch_variant"`
	Static_libs        proptools.Configurable[[]string] `android:"arch_variant"`
	Shared_libs        proptools.Configurable[[]string] `android:"arch_variant"`
	System_shared_libs []string                         `android:"arch_variant"`

	Export_shared_lib_headers []string `android:"arch_variant"`
	Export_static_lib_headers []string `android:"arch_variant"`

	Apex_available []string `android:"arch_variant"`

	Installable *bool `android:"arch_variant"`
}

type LibraryMutatedProperties struct {
	// Build a static variant
	BuildStatic bool `blueprint:"mutated"`
	// Build a shared variant
	BuildShared bool `blueprint:"mutated"`
	// This variant is shared
	VariantIsShared bool `blueprint:"mutated"`
	// This variant is static
	VariantIsStatic bool `blueprint:"mutated"`

	// This variant is for cc_library_bundle bundling
	VariantIsBundleStatic bool `blueprint:"mutated"`

	// This variant is a stubs lib
	BuildStubs bool `blueprint:"mutated"`
	// This variant is the latest version
	IsLatestVersion bool `blueprint:"mutated"`
	// Version of the stubs lib
	StubsVersion string `blueprint:"mutated"`
	// List of all stubs versions associated with an implementation lib
	AllStubsVersions []string `blueprint:"mutated"`
}

type FlagExporterProperties struct {
	// list of directories relative to the Blueprints file that will
	// be added to the include path (using -I) for this module and any module that links
	// against this module.  Directories listed in export_include_dirs do not need to be
	// listed in local_include_dirs.
	Export_include_dirs proptools.Configurable[[]string] `android:"arch_variant,variant_prepend"`

	// Extra dependencies to export along with the include dirs. Use if the include dirs
	// contains files that don't end in .h or .inc.
	Extra_export_include_dirs_deps proptools.Configurable[[]string] `android:"path"`

	// list of directories that will be added to the system include path
	// using -isystem for this module and any module that links against this module.
	Export_system_include_dirs []string `android:"arch_variant,variant_prepend"`

	// list of plain cc flags to be used for any module that links against this module.
	Export_cflags proptools.Configurable[[]string] `android:"arch_variant"`

	Target struct {
		Vendor, Product struct {
			// list of exported include directories, like
			// export_include_dirs, that will be applied to
			// vendor or product variant of this library.
			// This will overwrite any other declarations.
			Override_export_include_dirs []string
		}
	}
}

func init() {
	RegisterLibraryBuildComponents(android.InitRegistrationContext)

	android.AddMandatoryTargets("bssl_inject_hash")
}

func RegisterLibraryBuildComponents(ctx android.RegistrationContext) {
	ctx.RegisterModuleType("cc_library_static", LibraryStaticFactory)
	ctx.RegisterModuleType("cc_rustlibs_for_make", LibraryMakeRustlibsFactory)
	ctx.RegisterModuleType("cc_library_shared", LibrarySharedFactory)
	ctx.RegisterModuleType("cc_library", LibraryFactory)
	ctx.RegisterModuleType("cc_library_host_static", LibraryHostStaticFactory)
	ctx.RegisterModuleType("cc_library_host_shared", LibraryHostSharedFactory)
	ctx.RegisterModuleType("cc_library_bundle", bundleLibraryFactory)
}

// cc_library creates both static and/or shared libraries for a device and/or
// host. By default, a cc_library has a single variant that targets the device.
// Specifying `host_supported: true` also creates a library that targets the
// host.
func LibraryFactory() android.Module {
	module, _ := NewLibrary(android.HostAndDeviceSupported)
	// Can be used as both a static and a shared library.
	module.sdkMemberTypes = []android.SdkMemberType{
		sharedLibrarySdkMemberType,
		staticLibrarySdkMemberType,
		staticAndSharedLibrarySdkMemberType,
	}
	return module.Init()
}

// cc_library_static creates a static library for a device and/or host binary.
func LibraryStaticFactory() android.Module {
	module, library := NewLibrary(android.HostAndDeviceSupported)
	library.BuildOnlyStatic()
	module.sdkMemberTypes = []android.SdkMemberType{staticLibrarySdkMemberType}
	return module.Init()
}

// cc_rustlibs_for_make creates a static library which bundles together rust_ffi_static
// deps for Make. This should not be depended on in Soong, and is probably not the
// module you need unless you are sure of what you're doing. These should only
// be declared as dependencies in Make. To ensure inclusion, rust_ffi_static modules
// should be declared in the whole_static_libs property.
func LibraryMakeRustlibsFactory() android.Module {
	module, library := NewLibrary(android.HostAndDeviceSupported)
	library.BuildOnlyStatic()
	library.wideStaticlibForMake = true
	module.sdkMemberTypes = []android.SdkMemberType{staticLibrarySdkMemberType}
	return module.Init()
}

// cc_library_shared creates a shared library for a device and/or host.
func LibrarySharedFactory() android.Module {
	module, library := NewLibrary(android.HostAndDeviceSupported)
	library.BuildOnlyShared()
	module.sdkMemberTypes = []android.SdkMemberType{sharedLibrarySdkMemberType}
	return module.Init()
}

// cc_library_host_static creates a static library that is linkable to a host
// binary.
func LibraryHostStaticFactory() android.Module {
	module, library := NewLibrary(android.HostSupported)
	library.BuildOnlyStatic()
	module.sdkMemberTypes = []android.SdkMemberType{staticLibrarySdkMemberType}
	return module.Init()
}

// cc_library_host_shared creates a shared library that is usable on a host.
func LibraryHostSharedFactory() android.Module {
	module, library := NewLibrary(android.HostSupported)
	library.BuildOnlyShared()
	module.sdkMemberTypes = []android.SdkMemberType{sharedLibrarySdkMemberType}
	return module.Init()
}

type bundleRootModuleProperties struct {
	// Root_modules specifies seed entry point modules.
	Root_modules proptools.Configurable[[]string]
	// Exclude_root_modules specifies excluded entry point modules.
	Exclude_root_modules proptools.Configurable[[]string]
}

type BundleProperties struct {
	// Root_modules specifies the seed entry point modules (e.g., binaries or libraries)
	// whose transitive shared library dependencies will be automatically collected for bundling.
	Root_modules proptools.Configurable[[]string] `android:"arch_variant"`
	// Bundled_libs is a list of individual libraries that should be aggregated into this bundle.
	Bundled_libs proptools.Configurable[[]string] `android:"arch_variant"`
	// Exclude_root_modules is a list of entry point modules which should not rely on the bundle,
	// whose transitive shared library dependencies will be automatically discarded from bundling.
	Exclude_root_modules proptools.Configurable[[]string] `android:"arch_variant"`
	// Exclude_bundled_libs is a list of individual libraries that should be excluded from this bundle.
	Exclude_bundled_libs proptools.Configurable[[]string] `android:"arch_variant"`
	// Exclude_apex_deps automatically excludes libraries that depend on APEX libraries (excluding bootstrap bionic libraries).
	Exclude_apex_deps proptools.Configurable[bool] `android:"arch_variant"`

	// Multilib properties allow specifying root modules targeting specific multilib architectures.
	Multilib struct {
		// First specifies root modules that apply only to the primary architecture of the device
		// (e.g. 64-bit on 64-bit devices, or 32-bit on 32-bit devices).
		First bundleRootModuleProperties `android:"arch_variant"`

		// Prefer32 specifies root modules that apply to 32-bit architecture if supported, or 64-bit if 32-bit is not supported.
		// Add modules that specify `compile_multilib: "prefer32"` in this list.
		Prefer32 bundleRootModuleProperties `android:"arch_variant"`
	} `android:"arch_variant"`
}

// bundleLibraryDecorator is a decorator for cc_library that supports bundling multiple libraries
// into a single shared library to reduce ELF overhead and maximize ICF folding.
type bundleLibraryDecorator struct {
	*libraryDecorator
	BundleProperties BundleProperties
	bundledLibNames  []string
}

type bundleRootDependencyTag struct {
	blueprint.BaseDependencyTag
	// To distinguish root_modules and exclude_root_modules
	name string
}

// Bundles should remain as "platform" available even when root_modules/exclude_modules contain APEX libs,
// which can be simply ignored.
func (b bundleRootDependencyTag) ExcludeFromApexContents() {}

var _ android.ExcludeFromApexContentsTag = bundleRootDependencyTag{}

// Used by cc_library_bundle.root_modules
var bundleRootDepTag = bundleRootDependencyTag{name: "include"}

// Used by cc_library_bundle.exclude_root_modules
var bundleExcludeRootDepTag = bundleRootDependencyTag{name: "exclude"}

// linkerDeps of bundleLibraryDecorator adds the dependency from the bundle lib to the root modules.
// Later, bundleDepsMutator traverse the transitive shared library dependencies from the root modules.
func (bundle *bundleLibraryDecorator) linkerDeps(ctx DepsContext, deps Deps) Deps {
	// Bundle doesn't work with make yet.
	if !ctx.Config().UseSoongSystemImage() && ctx.Config().KatiEnabled() {
		return bundle.libraryDecorator.linkerDeps(ctx, deps)
	}

	variations := append(ctx.Target().Variations(), ctx.Module().ImageVariation())
	includeRoots := bundle.BundleProperties.Root_modules.GetOrDefault(ctx, nil)
	excludeRoots := bundle.BundleProperties.Exclude_root_modules.GetOrDefault(ctx, nil)

	isFirst := ctx.Target().Arch.ArchType == ctx.Config().AndroidFirstDeviceTarget.Arch.ArchType
	if isFirst {
		includeRoots = append(includeRoots, bundle.BundleProperties.Multilib.First.Root_modules.GetOrDefault(ctx, nil)...)
		excludeRoots = append(excludeRoots, bundle.BundleProperties.Multilib.First.Exclude_root_modules.GetOrDefault(ctx, nil)...)
	}

	if ctx.Config().IgnorePrefer32OnDevice() {
		// "prefer32" is treated like "first" if IgnorePrefer32OnDevice
		if isFirst {
			includeRoots = append(includeRoots, bundle.BundleProperties.Multilib.Prefer32.Root_modules.GetOrDefault(ctx, nil)...)
			excludeRoots = append(excludeRoots, bundle.BundleProperties.Multilib.Prefer32.Exclude_root_modules.GetOrDefault(ctx, nil)...)
		}
	} else {
		// "prefer32" works with "lib32" if it exists, "lib64" otherwise.
		hasLib32 := len(android.FirstTarget(ctx.Config().Targets[android.Android], "lib32")) > 0
		if (hasLib32 && ctx.Target().Arch.ArchType.Multilib == "lib32") || (!hasLib32 && ctx.Target().Arch.ArchType.Multilib == "lib64") {
			includeRoots = append(includeRoots, bundle.BundleProperties.Multilib.Prefer32.Root_modules.GetOrDefault(ctx, nil)...)
			excludeRoots = append(excludeRoots, bundle.BundleProperties.Multilib.Prefer32.Exclude_root_modules.GetOrDefault(ctx, nil)...)
		}
	}

	includeRoots = android.FirstUniqueStrings(includeRoots)
	excludeRoots = android.FirstUniqueStrings(excludeRoots)

	for _, root := range android.RemoveListFromList(includeRoots, excludeRoots) {
		if ctx.OtherModuleExists(root) {
			ctx.AddFarVariationDependencies(variations, bundleRootDepTag, root)
		}
	}
	for _, root := range excludeRoots {
		if ctx.OtherModuleExists(root) {
			ctx.AddFarVariationDependencies(variations, bundleExcludeRootDepTag, root)
		}
	}
	return bundle.libraryDecorator.linkerDeps(ctx, deps)
}

func moduleDir(p android.Path) string {
	return filepath.Dir(filepath.Dir(p.String()))
}

func (bundle *bundleLibraryDecorator) link(ctx ModuleContext,
	flags Flags, deps PathDeps, objs Objects) android.Path {

	// 0. Collect .a for whole-archiving and .so for linking from bundled libs
	depsSharedLibsBuilder := depset.NewBuilder[android.Path](depset.POSTORDER)
	depsSharedLibsBuilder.Direct(deps.SharedLibs...)
	ctx.VisitDirectDepsProxyWithTag(bundleDepTag, func(dep android.ModuleProxy) {
		if info, ok := android.OtherModuleProvider(ctx, dep, LinkableInfoProvider); ok {
			if info.RelativeInstallPath != "" {
				ctx.OtherModulePropertyErrorf(dep,
					"relative_install_path",
					"bundled library %q cannot have relative_install_path",
					ctx.OtherModuleName(dep))
			}
		}
		// Bundled lib should provide .a file via StaticLibraryInfoProvider
		if info, ok := android.OtherModuleProvider(ctx, dep, StaticLibraryInfoProvider); ok && info.StaticLibrary != nil {
			deps.WholeStaticLibs = append(deps.WholeStaticLibs, info.StaticLibrary)
		} else {
			ctx.ModuleErrorf("bundled library %q must provide .a file", dep)
		}

		// Bundled lib should provide .so dependencies via SharedLibraryInfoProvider
		if info, ok := android.OtherModuleProvider(ctx, dep, SharedLibraryInfoProvider); ok {
			bundle.bundledLibNames = append(bundle.bundledLibNames, info.SharedLibrary.Base())
			depsSharedLibsBuilder.Transitive(info.DepsSharedLibs)
		} else {
			ctx.ModuleErrorf("bundled library %q must provide .so file", dep)
		}
	})
	slices.Sort(bundle.bundledLibNames)

	// 1. Collect Transitive Whole Paths from bundled static libs.
	// We need to find all static libraries (.a) that are ALREADY transitively
	// whole-archived (merged) inside other bundled libraries.
	transitiveWholeLibs := collectTransitiveWholeStaticLibs(ctx)
	transitiveWholePaths := depset.New(depset.POSTORDER, nil, transitiveWholeLibs).ToList()

	// 2. Filter and Omit (Deduplication)
	// If 'libfoo' and 'libbar' are both in 'bundled_libs', and 'libfoo' already
	// whole-archives 'libbar' (libfoo.a contains libbar.a's objects), then linking
	// both libfoo.a and libbar.a with --whole-archive will cause duplicate symbol
	// errors in the linker.
	//
	// By filtering out 'transitiveWholePaths' (which contains libbar.a since it is
	// transitively whole-archived by libfoo.a) from the bundle's direct 'deps.WholeStaticLibs'
	// (which has [libfoo.a, libbar.a]), we safely omit libbar.a. The linker will
	// still get libbar's symbols because they are already physically inside libfoo.a.
	originalWholeLibs := deps.WholeStaticLibs
	// We cannot use android.FilterPathList here because the paths to the same logical
	// static library can be different:
	// - The direct dependency in deps.WholeStaticLibs is the static library
	//   generated by the shared_bundle variant (e.g., '_shared_bundle/libbar.a').
	// - The transitive dependency in transitiveWholePaths is the standard static library
	//   generated by the static variant (e.g., '_static/libbar.a').
	// Comparing the full paths will fail to match them, so we must compare their base filenames.
	deps.WholeStaticLibs, _ = android.FilterPathListPredicate(deps.WholeStaticLibs, func(path android.Path) bool {
		libBase := path.Base()
		for _, transitiveLib := range transitiveWholePaths {
			if transitiveLib.Base() == libBase && moduleDir(transitiveLib) == moduleDir(path) {
				return true
			}
		}
		return false
	})

	deps.SharedLibs, _ = android.FilterPathListPredicate(
		depsSharedLibsBuilder.Build().ToList(),
		func(path android.Path) bool {
			return android.InList(path.Base(), bundle.bundledLibNames)
		})
	deps.SharedLibsDeps = append(deps.SharedLibsDeps, deps.SharedLibs...)

	// 3. Collect and Link Transitive Static Libraries (Promoting them to normal StaticLibs)
	// If a bundled library 'libfoo' depends on a normal static library 'libbar' (static_libs),
	// 'libfoo.a' does NOT contain 'libbar.a''s objects. To prevent undefined reference errors,
	// the bundle must link 'libbar.a' dynamically/normally.
	//
	// We collect all transitive static libraries from direct whole static dependencies,
	// exclude the ones that are already whole-archived (directly or transitively via originalWholeLibs),
	// and append the remainder to deps.StaticLibs.
	transitiveStaticLibs := collectTransitiveStaticLibs(ctx)
	allTransitiveStaticLibs := depset.New(depset.TOPOLOGICAL, nil, transitiveStaticLibs).ToList()
	// Omit the ones that are already whole-archived in the bundle (either directly or transitively)
	remainingStaticLibs, _ := android.FilterPathListPredicate(allTransitiveStaticLibs, func(path android.Path) bool {
		libBase := path.Base()
		for _, wholeLib := range originalWholeLibs {
			if wholeLib.Base() == libBase && moduleDir(wholeLib) == moduleDir(path) {
				return true
			}
		}
		return false
	})

	// CRITICAL SAFETY: We must NEVER statically link low-level runtime/STL libraries
	// (like libc++_static, libunwind, libgcc) into the bundle. Doing so would cause
	// duplicate runtime symbols (ODR violations) in processes that load both the bundle
	// and the system shared libc++.so dynamically, leading to std::bad_cast boot crashes.
	var cleanRemainingStaticLibs android.Paths
	for _, lib := range remainingStaticLibs {
		name := lib.Base()
		if name == "libc++_static.a" || name == "libunwind.a" {
			continue
		}
		cleanRemainingStaticLibs = append(cleanRemainingStaticLibs, lib)
	}
	deps.StaticLibs = append(deps.StaticLibs, android.FirstUniquePaths(cleanRemainingStaticLibs)...)

	content := strings.Join(bundle.bundledLibNames, "\n")
	listFile := android.PathForModuleOut(ctx, "bundled_libs.txt")
	android.WriteFileRule(ctx, listFile, content)
	ctx.ModulePhonyFiles(listFile)

	return bundle.libraryDecorator.link(ctx, flags, deps, objs)
}

// Installs the bundle along with the symlinks to the bundled libraries.
func (bundle *bundleLibraryDecorator) install(ctx ModuleContext, file android.Path) {
	// Skip install if bundle is empty.
	if len(bundle.bundledLibNames) == 0 {
		if c, ok := ctx.Module().(*Module); ok {
			c.SkipInstall()
		}
		return
	}
	// Bundled libraries are overridden by the symlinks that point to the bundle
	for _, symlink := range bundle.bundledLibNames {
		ctx.PackageAbsoluteSymlinkWithHighPriority(bundle.baseInstaller.installDir(ctx), symlink, file.Base())
	}

	bundle.baseInstaller.install(ctx, file)
}

// bundleLibraryFactory creates a cc_library_bundle module.
// A cc_library_bundle is a specialized shared library that aggregates multiple libraries
// (specified in bundled_libs) for the core platform image. Consumers of the bundled
// libraries will automatically be redirected to link against the bundle instead.
func bundleLibraryFactory() android.Module {
	module, library := NewLibrary(android.DeviceSupported)
	library.BuildOnlyShared()
	library.skipFlagExporter = true
	bundle := &bundleLibraryDecorator{
		libraryDecorator: library,
	}
	module.linker = bundle
	module.installer = bundle
	module.AddProperties(&bundle.BundleProperties)

	return module.Init()
}

type bundleDependencyTag struct {
	blueprint.BaseDependencyTag
}

// Used by cc_library_bundle.bundled_libs
var bundleDepTag = bundleDependencyTag{}

type bundleSharedDependencyTag struct {
	blueprint.BaseDependencyTag
	android.InstallAlwaysNeededDependencyTag
}

// Used by cc_library_bundle for automatically propagated `shared_libs` of bundled libraries.
var bundleSharedDepTag = bundleSharedDependencyTag{}

// Skip the visibility check because this dependency is synthetic and not mentioned in blueprints.
func (bundleSharedDependencyTag) ExcludeFromVisibilityEnforcement() {}

// TransitiveSharedLibsInfo carries aggregated information about transitive shared libraries
// and stub libraries collected during bottom-up dependency graph traversal.
// @auto-generate: gob
type TransitiveSharedLibsInfo struct {
	// SharedLibs is the set of all transitive C++ shared library names aggregated from dependency trees.
	SharedLibs depset.DepSet[string]
	// StubLibs is the set of NDK, LLNDK, and APEX stub library names that must not be merged into the bundle binary.
	StubLibs depset.DepSet[string]
	// ApexDependentLibs is the set of libraries that directly or indirectly depend on an APEX library (excluding bionic).
	ApexDependentLibs depset.DepSet[string]
	// IsApexLibrary indicates whether this library is an APEX-provided library.
	IsApexLibrary bool
}

var TransitiveSharedLibsInfoProvider = blueprint.NewMutatorProvider[TransitiveSharedLibsInfo]("bundle_deps")

// bundleDepsMutator is a bottom-up mutator that traverses the C++ shared dependency graph.
// For standard platform CC modules, it aggregates transitive shared library names and identifies
// NDK/LLNDK/APEX stub libraries. For bundle modules (bundleLibraryDecorator), it uses this aggregated
// information to automatically collect and add dependencies on all transitive shared libraries,
// while filtering out stubs and denied libraries.
func bundleDepsMutator(ctx android.BottomUpMutatorContext) {
	if !ctx.Module().Enabled(ctx) {
		return
	}
	if c, ok := ctx.Module().(*Module); ok && c.ImageVariation().Variation == android.CoreVariation {
		if b, ok := c.linker.(*bundleLibraryDecorator); ok {
			// Bundle doesn't work with make yet.
			if !ctx.Config().UseSoongSystemImage() && ctx.Config().KatiEnabled() {
				return
			}
			// Calculate final bundle dependencies:
			//   + Explicitly added bundled_libs
			//   + Transitive shared_libs aggregated from root_modules
			//   - Explicitly excluded libraries (exclude_bundled_libs)
			//   - Transitive shared_libs aggregated from exclude_root_modules
			//   - Dynamically discovered NDK/LLNDK/APEX stub libraries
			includeLibsBuilder := depset.NewBuilder[string](depset.POSTORDER)
			includeLibsBuilder.DirectSlice(b.BundleProperties.Bundled_libs.GetOrDefault(ctx, nil))
			excludeLibsBuilder := depset.NewBuilder[string](depset.POSTORDER)
			excludeLibsBuilder.DirectSlice(b.BundleProperties.Exclude_bundled_libs.GetOrDefault(ctx, nil))
			apexDependentLibsBuilder := depset.NewBuilder[string](depset.POSTORDER)
			ctx.VisitDirectDepsProxy(func(proxy android.ModuleProxy) {
				depTag := ctx.OtherModuleDependencyTag(proxy)
				if bundleRootDepTag == depTag {
					info := android.OtherModuleProviderOrDefault(ctx, proxy, TransitiveSharedLibsInfoProvider)
					includeLibsBuilder.Transitive(info.SharedLibs)
					excludeLibsBuilder.Transitive(info.StubLibs)
					apexDependentLibsBuilder.Transitive(info.ApexDependentLibs)
				} else if bundleExcludeRootDepTag == depTag {
					info := android.OtherModuleProviderOrDefault(ctx, proxy, TransitiveSharedLibsInfoProvider)
					excludeLibsBuilder.Transitive(info.SharedLibs)
				}
			})

			includeLibs := includeLibsBuilder.Build()
			excludeLibs := excludeLibsBuilder.Build()
			bundledLibs := includeLibs.SetMinus(excludeLibs)

			if b.BundleProperties.Exclude_apex_deps.GetOrDefault(ctx, false) {
				bundledLibs = bundledLibs.SetMinus(apexDependentLibsBuilder.Build())
			}

			// Add final collected bundle dependencies with bundleDepTag
			ctx.AddDependency(ctx.Module(), bundleDepTag, bundledLibs.ToList()...)

			// Calculate external shared libraries that are not bundled but must be installed on device
			externalLibs := includeLibs.SetMinus(bundledLibs)
			// Add install-needed dependencies for unbundled external shared libraries
			ctx.AddDependency(ctx.Module(), bundleSharedDepTag, externalLibs.ToList()...)
		} else {
			isBinary := c.Binary()
			isShared := c.CcLibraryInterface() && c.Shared()
			if !isBinary && !isShared {
				return
			}

			// Filter out APEX variants to ensure we only aggregate platform-native dependencies
			if c.NotInPlatform() && !InstallToBootstrap(ctx.ModuleName(), ctx.Config()) {
				android.SetProvider(ctx, TransitiveSharedLibsInfoProvider, TransitiveSharedLibsInfo{
					IsApexLibrary: true,
				})
				return
			}

			sharedLibsBuilder := depset.NewBuilder[string](depset.POSTORDER)
			stubLibsBuilder := depset.NewBuilder[string](depset.POSTORDER)
			apexDependentLibsBuilder := depset.NewBuilder[string](depset.POSTORDER)
			if isShared {
				sharedLibsBuilder.Direct(ctx.ModuleName())
			}
			// Automatically register NDK, LLNDK, and Stubs variants as non-bundleable stub libraries
			if c.HasStubsVariants() || c.HasLlndkStubs() {
				stubLibsBuilder.Direct(ctx.ModuleName())
			}

			hasApexDependency := false

			// Recursively gather transitive shared dependencies and stub info from direct shared deps
			ctx.VisitDirectDepsProxy(func(proxy android.ModuleProxy) {
				dep := ctx.OtherModuleDependencyTag(proxy)
				if IsSharedDepTag(dep) {
					info := android.OtherModuleProviderOrDefault(ctx, proxy, TransitiveSharedLibsInfoProvider)
					sharedLibsBuilder.Transitive(info.SharedLibs)
					stubLibsBuilder.Transitive(info.StubLibs)
					apexDependentLibsBuilder.Transitive(info.ApexDependentLibs)
					hasApexDependency = hasApexDependency || !info.ApexDependentLibs.IsEmpty() || info.IsApexLibrary
				}
			})

			if hasApexDependency && isShared {
				apexDependentLibsBuilder.Direct(ctx.ModuleName())
			}

			android.SetProvider(ctx, TransitiveSharedLibsInfoProvider, TransitiveSharedLibsInfo{
				SharedLibs:        sharedLibsBuilder.Build(),
				StubLibs:          stubLibsBuilder.Build(),
				ApexDependentLibs: apexDependentLibsBuilder.Build(),
			})
		}
	}
}

type bundleTransitionMutator struct{}

func (*bundleTransitionMutator) Split(ctx android.BaseModuleContext) []string {
	return []string{""}
}

func (*bundleTransitionMutator) SplitOnDemand(ctx android.BaseModuleContext) []string {
	return nil
}

func (*bundleTransitionMutator) IncomingTransition(ctx android.IncomingTransitionContext, incomingVariation string) string {
	return incomingVariation
}

func (*bundleTransitionMutator) OutgoingTransition(ctx android.OutgoingTransitionContext, sourceVariation string) string {
	if ctx.DepTag() == bundleDepTag {
		return "bundle"
	}
	return ""
}

func (mutator *bundleTransitionMutator) Mutate(ctx android.BottomUpMutatorContext, variation string) {
	c, ok := ctx.Module().(*Module)
	if !ok {
		return
	}

	if !ctx.Device() {
		return
	}
	if ctx.Target().NativeBridge == android.NativeBridgeEnabled {
		return
	}
	if ctx.Module().ImageVariation().Variation != android.CoreVariation {
		return
	}
	libDec, ok := c.linker.(*libraryDecorator)
	if !ok {
		return
	}
	if !libDec.shared() {
		return
	}

	if variation != "" {
		libDec.MutatedProperties.VariantIsBundleStatic = true
		c.SetPreventInstall()
		c.SetHideFromMake()
	}
}

func (library *libraryDecorator) bundleStatic() bool {
	return library.MutatedProperties.VariantIsBundleStatic
}

// flagExporter is a separated portion of libraryDecorator pertaining to exported
// include paths and flags. Keeping this dependency-related information separate
// from the rest of library information is helpful in keeping data more structured
// and explicit.
type flagExporter struct {
	Properties FlagExporterProperties

	dirs         android.Paths // Include directories to be included with -I
	systemDirs   android.Paths // System include directories to be included with -isystem
	flags        []string      // Exported raw flags.
	deps         android.Paths
	headers      android.Paths
	rustRlibDeps []RustRlibDep
}

// exportedIncludes returns the effective include paths for this module and
// any module that links against this module. This is obtained from
// the export_include_dirs property in the appropriate target stanza.
func (f *flagExporter) exportedIncludes(ctx ModuleContext) (android.Paths, android.Paths) {
	dirs := func() android.Paths {
		if ctx.inVendor() && f.Properties.Target.Vendor.Override_export_include_dirs != nil {
			return android.PathsForModuleSrc(ctx, f.Properties.Target.Vendor.Override_export_include_dirs)
		}
		if ctx.inProduct() && f.Properties.Target.Product.Override_export_include_dirs != nil {
			return android.PathsForModuleSrc(ctx, f.Properties.Target.Product.Override_export_include_dirs)
		}
		return android.PathsForModuleSrc(ctx, f.Properties.Export_include_dirs.GetOrDefault(ctx, nil))
	}()

	extraDeps := android.PathsForModuleSrc(ctx, f.Properties.Extra_export_include_dirs_deps.GetOrDefault(ctx, nil))
	for _, dep := range extraDeps {
		found := false
		for _, dir := range dirs {
			if android.IsAncestor(dir.String(), dep.String()) {
				found = true
				break
			}
		}
		if !found {
			ctx.PropertyErrorf("extra_export_include_dirs_deps", "%s must be a subdirectory of one of the export_include_dirs", dep)
		}
	}

	return dirs, extraDeps
}

func (f *flagExporter) exportedSystemIncludes(ctx ModuleContext) android.Paths {
	return android.PathsForModuleSrc(ctx, f.Properties.Export_system_include_dirs)
}

// exportIncludes registers the include directories and system include directories to be exported
// transitively to modules depending on this module.
func (f *flagExporter) exportIncludes(ctx ModuleContext) {
	expIncludes, deps := f.exportedIncludes(ctx)
	f.dirs = append(f.dirs, expIncludes...)
	f.reexportDeps(deps...)
	for _, dir := range expIncludes {
		f.reexportDeps(config.CCIncludeDirPhony(ctx, dir.String()))
	}
	expSystemIncludes := f.exportedSystemIncludes(ctx)
	f.systemDirs = append(f.systemDirs, expSystemIncludes...)
	for _, dir := range expSystemIncludes {
		f.reexportDeps(config.CCIncludeDirPhony(ctx, dir.String()))
	}
}

func (f *flagExporter) exportExtraFlags(ctx ModuleContext) {
	f.flags = append(f.flags, f.Properties.Export_cflags.GetOrDefault(ctx, nil)...)
}

// exportIncludesAsSystem registers the include directories and system include directories to be
// exported transitively both as system include directories to modules depending on this module.
func (f *flagExporter) exportIncludesAsSystem(ctx ModuleContext) {
	// all dirs are force exported as system
	expIncludes, deps := f.exportedIncludes(ctx)
	f.systemDirs = append(f.systemDirs, expIncludes...)
	f.reexportDeps(deps...)
	for _, dir := range expIncludes {
		f.reexportDeps(config.CCIncludeDirPhony(ctx, dir.String()))
	}
	expSystemIncludes := f.exportedSystemIncludes(ctx)
	f.systemDirs = append(f.systemDirs, expSystemIncludes...)
	for _, dir := range expSystemIncludes {
		f.reexportDeps(config.CCIncludeDirPhony(ctx, dir.String()))
	}
}

// reexportDirs registers the given directories as include directories to be exported transitively
// to modules depending on this module.
func (f *flagExporter) reexportDirs(dirs ...android.Path) {
	f.dirs = append(f.dirs, dirs...)
}

// reexportSystemDirs registers the given directories as system include directories
// to be exported transitively to modules depending on this module.
func (f *flagExporter) reexportSystemDirs(dirs ...android.Path) {
	f.systemDirs = append(f.systemDirs, dirs...)
}

// reexportFlags registers the flags to be exported transitively to modules depending on this
// module.
func (f *flagExporter) reexportFlags(flags ...string) {
	if android.PrefixInList(flags, "-I") || android.PrefixInList(flags, "-isystem") {
		panic(fmt.Errorf("Exporting invalid flag %q: "+
			"use reexportDirs or reexportSystemDirs to export directories", flag))
	}
	f.flags = append(f.flags, flags...)
}

func (f *flagExporter) reexportDeps(deps ...android.Path) {
	f.deps = append(f.deps, deps...)
}

func (f *flagExporter) reexportRustStaticDeps(deps ...RustRlibDep) {
	f.rustRlibDeps = append(f.rustRlibDeps, deps...)
}

// addExportedGeneratedHeaders does nothing but collects generated header files.
// This can be differ to exportedDeps which may contain phony files to minimize ninja.
func (f *flagExporter) addExportedGeneratedHeaders(headers ...android.Path) {
	f.headers = append(f.headers, headers...)
}

func (f *flagExporter) setProvider(ctx android.ModuleContext) {
	android.SetProvider(ctx, FlagExporterInfoProvider, FlagExporterInfo{
		// Comes from Export_include_dirs property, and those of exported transitive deps
		IncludeDirs: android.FirstUniquePaths(f.dirs),
		// Comes from Export_system_include_dirs property, and those of exported transitive deps
		SystemIncludeDirs: android.FirstUniquePaths(f.systemDirs),
		// Used in very few places as a one-off way of adding extra defines.
		Flags: f.flags,
		// Used sparingly, for extra files that need to be explicitly exported to dependers,
		// or for phony files to minimize ninja.
		Deps: f.deps,
		// Used for exporting rlib deps of static libraries to dependents.
		RustRlibDeps: f.rustRlibDeps,
		// For exported generated headers, such as exported aidl headers, proto headers, or
		// sysprop headers.
		GeneratedHeaders: f.headers,
	})
}

// libraryDecorator wraps baseCompiler, baseLinker and baseInstaller to provide library-specific
// functionality: static vs. shared linkage, reusing object files for shared libraries
type libraryDecorator struct {
	Properties        LibraryProperties
	StaticProperties  StaticProperties
	SharedProperties  SharedProperties
	MutatedProperties LibraryMutatedProperties

	// For reusing static library objects for shared library
	reuseObjects Objects

	// table-of-contents file to optimize out relinking when possible
	tocFile android.OptionalPath

	flagExporter
	flagExporterInfo *FlagExporterInfo
	stripper         Stripper
	skipFlagExporter bool

	// For whole_static_libs
	objects                      Objects
	wholeStaticLibsFromPrebuilts android.Paths

	// Uses the module's name if empty, but can be overridden. Does not include
	// shlib suffix.
	libName string

	sabi *sabi

	// Output archive of gcno coverage information files
	coverageOutputFile android.OptionalPath

	// Source Abi Diff
	sAbiDiff android.Paths

	// Location of the static library in the sysroot. Empty if the library is
	// not included in the NDK.
	ndkSysrootPath android.Path

	// Location of the linked, unstripped library for shared libraries
	unstrippedOutputFile android.Path
	// Location of the linked, stripped library for shared libraries, strip: "all"
	strippedAllOutputFile android.Path

	// Location of the file that should be copied to dist dir when no explicit tag is requested
	defaultDistFile android.Path

	versionScriptPath android.OptionalPath

	postInstallCmds []string

	skipAPIDefine bool

	// Decorated interfaces
	*baseCompiler
	*baseLinker
	*baseInstaller

	apiListCoverageXmlPath android.ModuleOutPath

	// Path to the file containing the APIs exported by this library
	stubsSymbolFilePath android.Path

	// Forces production of the generated Rust staticlib for cc_library_static.
	// Intended to be used to provide these generated staticlibs for Make.
	wideStaticlibForMake bool

	lfiInfo lfiInfo
}

// linkerProps returns the list of properties structs relevant for this library. (For example, if
// the library is cc_shared_library, then static-library properties are omitted.)
func (library *libraryDecorator) linkerProps() []interface{} {
	var props []interface{}
	props = append(props, library.baseLinker.linkerProps()...)
	props = append(props,
		&library.Properties,
		&library.MutatedProperties,
		&library.flagExporter.Properties,
		&library.stripper.StripProperties)

	if library.MutatedProperties.BuildShared {
		props = append(props, &library.SharedProperties)
	}
	if library.MutatedProperties.BuildStatic {
		props = append(props, &library.StaticProperties)
	}

	return props
}

func CommonLibraryLinkerFlags(ctx android.ModuleContext, flags Flags,
	toolchain config.Toolchain, libName string) Flags {

	mod, ok := ctx.Module().(LinkableInterface)

	if !ok {
		ctx.ModuleErrorf("trying to add linker flags to a non-LinkableInterface module.")
		return flags
	}

	// MinGW spits out warnings about -fPIC even for -fpie?!) being ignored because
	// all code is position independent, and then those warnings get promoted to
	// errors.
	if !ctx.Windows() {
		flags.Global.CFlags = flags.Global.CFlags.AppendNoDeps("-fPIC")
	}
	if mod.Shared() {
		var f []string
		if toolchain.Bionic() {
			f = append(f,
				"-nostdlib",
				"-Wl,--gc-sections",
			)
		}
		if ctx.Darwin() {
			f = append(f,
				"-dynamiclib",
				"-install_name @rpath/"+libName+toolchain.ShlibSuffix(),
			)
			if ctx.Arch().ArchType == android.X86 {
				f = append(f,
					"-read_only_relocs suppress",
				)
			}
		} else {
			f = append(f, "-shared")
			if !ctx.Windows() {
				f = append(f, "-Wl,-soname,"+libName+toolchain.ShlibSuffix())
			}
		}
		flags.Global.LdFlags = flags.Global.LdFlags.AppendNoDeps(f...)
	}

	return flags
}

// linkerFlags takes a Flags struct and augments it to contain linker flags that are defined by this
// library, or that are implied by attributes of this library (such as whether this library is a
// shared library).
func (library *libraryDecorator) linkerFlags(ctx ModuleContext, flags Flags) Flags {
	flags = library.baseLinker.linkerFlags(ctx, flags)
	flags = CommonLibraryLinkerFlags(ctx, flags, ctx.toolchain(), library.getLibName(ctx))
	if library.static() {
		flags.Local.CFlags = flags.Local.CFlags.AppendNoDeps(library.StaticProperties.Static.Cflags.GetOrDefault(ctx, nil)...)
	} else if library.shared() {
		flags.Local.CFlags = flags.Local.CFlags.AppendNoDeps(library.SharedProperties.Shared.Cflags.GetOrDefault(ctx, nil)...)
	}

	return flags
}

// compilerFlags takes a Flags and augments it to contain compile flags from global values,
// per-target values, module type values, per-module Blueprints properties, extra flags from
// `flags`, and generated sources from `deps`.
func (library *libraryDecorator) compilerFlags(ctx ModuleContext, flags Flags, deps PathDeps) Flags {
	exportIncludeDirs, exportedDeps := library.flagExporter.exportedIncludes(ctx)
	if len(exportIncludeDirs) > 0 {
		f := IncludeDirsToFlags(ctx, exportIncludeDirs.Strings(), IncludeDirTypeRegular)
		flags.Local.CommonFlags = flags.Local.CommonFlags.Append(f)
		flags.Local.CommonFlags.Deps = append(flags.Local.CommonFlags.Deps, exportedDeps...)
		flags.Local.YasmFlags = flags.Local.YasmFlags.Append(f)
		flags.Local.YasmFlags.Deps = append(flags.Local.YasmFlags.Deps, exportedDeps...)
	}

	flags = library.baseCompiler.compilerFlags(ctx, flags, deps)
	if ctx.IsLlndk() {
		// LLNDK libraries ignore most of the properties on the cc_library and use the
		// LLNDK-specific properties instead.
		// Wipe all the module-local properties, leaving only the global properties.
		flags.Local = LocalOrGlobalFlags{}
	}
	if library.BuildStubs() {
		// Remove -include <file> when compiling stubs. Otherwise, the force included
		// headers might cause conflicting types error with the symbols in the
		// generated stubs source code. e.g.
		// double acos(double); // in header
		// void acos() {} // in the generated source code
		removeInclude := func(flags []string) []string {
			ret := flags[:0]
			for _, f := range flags {
				if strings.HasPrefix(f, "-include ") {
					continue
				}
				ret = append(ret, f)
			}
			return ret
		}
		flags.Local.CommonFlags.Flags = removeInclude(flags.Local.CommonFlags.Flags)
		flags.Local.CFlags.Flags = removeInclude(flags.Local.CFlags.Flags)

		flags = AddStubLibraryCompilerFlags(flags)
	}
	return flags
}

func (library *libraryDecorator) getHeaderAbiCheckerProperties(m *Module) HeaderAbiCheckerProperties {
	variantProps := &library.Properties.Target.Platform.Header_abi_checker
	if m.InVendor() {
		variantProps = &library.Properties.Target.Vendor.Header_abi_checker
	} else if m.InProduct() {
		variantProps = &library.Properties.Target.Product.Header_abi_checker
	}
	props := library.Properties.Header_abi_checker
	err := proptools.AppendProperties(&props, variantProps, nil)
	if err != nil {
		panic(fmt.Errorf("Cannot merge headerAbiCheckerProperties: %s", err.Error()))
	}
	return props
}

func (library *libraryDecorator) compile(ctx ModuleContext, flags Flags, deps PathDeps) Objects {
	sharedFlags := ctx.getSharedFlags()

	if ctx.IsLlndk() {
		// Get the matching SDK version for the vendor API level.
		version, err := android.GetSdkVersionForVendorApiLevel(ctx.Config().VendorApiLevel())
		if err != nil {
			panic(err)
		}

		llndkFlag := "--llndk"
		if ctx.baseModuleName() == "libbinder_ndk" && ctx.inProduct() {
			// This is a special case only for the libbinder_ndk. As the product partition is in the
			// framework side along with system and system_ext partitions in Treble, libbinder_ndk
			// provides different binder interfaces between product and vendor modules.
			// In libbinder_ndk, 'llndk' annotation is for the vendor APIs; while 'systemapi'
			// annotation is for the product APIs.
			// Use '--systemapi' flag for building the llndk stub of product variant for the
			// libbinder_ndk.
			llndkFlag = "--systemapi"
		}

		// This is the vendor variant of an LLNDK library, build the LLNDK stubs.
		nativeAbiResult := ParseNativeAbiDefinition(ctx,
			String(library.Properties.Llndk.Symbol_file),
			NativeClampedApiLevel(ctx, version), llndkFlag)
		objs := CompileStubLibrary(ctx, flags, nativeAbiResult.StubSrc, sharedFlags)
		if !Bool(library.Properties.Llndk.Unversioned) {
			library.versionScriptPath = android.OptionalPathForPath(
				nativeAbiResult.VersionScript)
		}
		return objs
	}
	if ctx.IsVendorPublicLibrary() {
		nativeAbiResult := ParseNativeAbiDefinition(ctx,
			String(library.Properties.Vendor_public_library.Symbol_file),
			android.FutureApiLevel, "")
		objs := CompileStubLibrary(ctx, flags, nativeAbiResult.StubSrc, sharedFlags)
		if !Bool(library.Properties.Vendor_public_library.Unversioned) {
			library.versionScriptPath = android.OptionalPathForPath(nativeAbiResult.VersionScript)
		}
		return objs
	}
	if library.BuildStubs() {
		return library.compileModuleLibApiStubs(ctx, flags, deps)
	}

	srcs := library.baseCompiler.Properties.Srcs.GetOrDefault(ctx, nil)
	staticSrcs := library.StaticProperties.Static.Srcs.GetOrDefault(ctx, nil)
	sharedSrcs := library.SharedProperties.Shared.Srcs.GetOrDefault(ctx, nil)
	if !library.buildShared() && !library.buildStatic() {
		if len(srcs) > 0 {
			ctx.PropertyErrorf("srcs", "cc_library_headers must not have any srcs")
		}
		if len(staticSrcs) > 0 {
			ctx.PropertyErrorf("static.srcs", "cc_library_headers must not have any srcs")
		}
		if len(sharedSrcs) > 0 {
			ctx.PropertyErrorf("shared.srcs", "cc_library_headers must not have any srcs")
		}
		return Objects{}
	}
	if library.sabi.shouldCreateSourceAbiDump() {
		dirs, extraDeps := library.exportedIncludeDirsForAbiCheck(ctx)
		// TODO(b/475013705): Should track these dependencies, but some of the include dirs are
		// generated, so we can't just use IncludeDirsToFlags.
		flags.SAbiFlags = flags.SAbiFlags.AppendNoDeps(android.JoinWithPrefix(dirs, "-I"))
		flags.SAbiFlags.Deps = append(flags.SAbiFlags.Deps, extraDeps...)
		// If this library does not export any include directory, do not append the flags
		// so that the ABI tool dumps everything without filtering by the include directories.
		// requiresGlobalIncludes returns whether this library can include CommonGlobalIncludes.
		// If the library cannot include them, it cannot export them.
		if len(dirs) > 0 && requiresGlobalIncludes(ctx) {
			flags.SAbiFlags = flags.SAbiFlags.Append(config.CommonGlobalIncludes(ctx))
		}
		totalLength := len(srcs) + len(deps.GeneratedSources) +
			len(sharedSrcs) + len(staticSrcs)
		if totalLength > 0 {
			flags.SAbiDump = true
		}
	}
	objs := library.baseCompiler.compile(ctx, flags, deps)
	library.reuseObjects = objs
	buildFlags := flagsToBuilderFlags(flags)

	if library.static() {
		srcs := android.PathsForModuleSrc(ctx, staticSrcs)
		objs = objs.Append(compileObjs(ctx, buildFlags, android.DeviceStaticLibrary, srcs,
			android.PathsForModuleSrc(ctx, library.StaticProperties.Static.Tidy_disabled_srcs),
			android.PathsForModuleSrc(ctx, library.StaticProperties.Static.Tidy_timeout_srcs),
			library.baseCompiler.pathDeps, sharedFlags))
	} else if library.shared() {
		srcs := android.PathsForModuleSrc(ctx, sharedSrcs)
		objs = objs.Append(compileObjs(ctx, buildFlags, android.DeviceSharedLibrary, srcs,
			android.PathsForModuleSrc(ctx, library.SharedProperties.Shared.Tidy_disabled_srcs),
			android.PathsForModuleSrc(ctx, library.SharedProperties.Shared.Tidy_timeout_srcs),
			library.baseCompiler.pathDeps, sharedFlags))
	}

	return objs
}

type ApiStubsParams struct {
	NotInPlatform  bool
	IsNdk          bool
	BaseModuleName string
	ModuleName     string
}

// GetApiStubsFlags calculates the genstubFlags string to pass to ParseNativeAbiDefinition
func GetApiStubsFlags(ctx android.ModuleContext, api ApiStubsParams) string {
	var flag string

	// b/239274367 --apex and --systemapi filters symbols tagged with # apex and #
	// systemapi, respectively. The former is for symbols defined in platform libraries
	// and the latter is for symbols defined in APEXes.
	// A single library can contain either # apex or # systemapi, but not both.
	// The stub generator (ndkstubgen) is additive, so passing _both_ of these to it should be a no-op.
	// However, having this distinction helps guard accidental
	// promotion or demotion of API and also helps the API review process b/191371676
	if api.NotInPlatform {
		flag = "--apex"
	} else {
		flag = "--systemapi"
	}

	// b/184712170, unless the lib is an NDK library, exclude all public symbols from
	// the stub so that it is mandated that all symbols are explicitly marked with
	// either apex or systemapi.
	if !api.IsNdk &&
		// the symbol files of libclang libs are autogenerated and do not contain systemapi tags
		// TODO (spandandas): Update mapfile.py to include #systemapi tag on all symbols
		!strings.Contains(api.ModuleName, "libclang_rt") {
		flag = flag + " --no-ndk"
	}

	// TODO(b/361303067): Remove this special case if bionic/ projects are added to ART development branches.
	if !ctx.Config().GetBuildFlagBool("RELEASE_DEPRECATE_RUNTIME_APEX") && isBionic(api.BaseModuleName) {
		// set the flags explicitly for bionic libs.
		// this is necessary for development in minimal branches which does not contain bionic/*.
		// In such minimal branches, e.g. on the prebuilt libc stubs
		// 1. IsNdk will return false (since the ndk_library definition for libc does not exist)
		// 2. NotInPlatform will return true (since the source com.android.runtime does not exist)
		flag = "--apex"
	}

	// TODO(b/369944471) Fix mapfile.py so that libclang_rt.hwasan's mapfile
	// exports symbols with "# systemapi".
	if ctx.Config().GetBuildFlagBool("RELEASE_DEPRECATE_RUNTIME_APEX") &&
		strings.HasPrefix(api.BaseModuleName, "libclang_rt.hwasan") {
		flag = "--apex"
	}

	return flag
}

// Compile stubs for the API surface between platform and apex
// This method will be used by source and prebuilt cc module types.
func (library *libraryDecorator) compileModuleLibApiStubs(ctx ModuleContext, flags Flags, deps PathDeps) Objects {
	// TODO (b/275273834): Make this a hard error when the symbol files have been added to module sdk.
	if library.Properties.Stubs.Symbol_file == nil {
		return Objects{}
	}

	symbolFile := String(library.Properties.Stubs.Symbol_file)
	library.stubsSymbolFilePath = android.PathForModuleSrc(ctx, symbolFile)

	apiParams := ApiStubsParams{
		NotInPlatform:  ctx.notInPlatform(),
		IsNdk:          ctx.Module().(*Module).IsNdk(ctx.Config()),
		BaseModuleName: ctx.baseModuleName(),
		ModuleName:     ctx.ModuleName(),
	}
	flag := GetApiStubsFlags(ctx, apiParams)

	nativeAbiResult := ParseNativeAbiDefinition(ctx,
		symbolFile,
		// Raise the version to at least the minimum API level for the device architecture.
		// This might mean that some old API level stubs contain the symbols from minimum API level.
		NativeClampedApiLevel(ctx, android.ApiLevelOrPanic(ctx, library.MutatedProperties.StubsVersion)),
		flag,
	)
	objs := CompileStubLibrary(ctx, flags, nativeAbiResult.StubSrc, ctx.getSharedFlags())

	library.versionScriptPath = android.OptionalPathForPath(
		nativeAbiResult.VersionScript)
	// Parse symbol file to get API list for coverage
	if library.StubsVersion() == "current" && ctx.PrimaryArch() && !ctx.inRecovery() &&
		!ctx.inProduct() && !ctx.inVendor() && !ctx.inOtaRecoveryRamdisk() {
		library.apiListCoverageXmlPath = ParseSymbolFileForAPICoverage(ctx, symbolFile)
	}

	return objs
}

type libraryInterface interface {
	VersionedInterface

	static() bool
	shared() bool
	objs() Objects
	reuseObjs() Objects
	toc() android.OptionalPath

	// Returns true if the build options for the module have selected a static or shared build
	buildStatic() bool
	buildShared() bool

	// Sets whether a specific variant is static or shared
	setStatic()
	setShared()

	// Gets the ABI properties for vendor, product, or platform variant
	getHeaderAbiCheckerProperties(m *Module) HeaderAbiCheckerProperties

	apexAvailable() []string

	setAPIListCoverageXMLPath(out android.ModuleOutPath)
	symbolsFile() *string
	setSymbolFilePath(path android.Path)
	setVersionScriptPath(path android.OptionalPath)

	installable() *bool
}

func (library *libraryDecorator) symbolsFile() *string {
	return library.Properties.Stubs.Symbol_file
}

func (library *libraryDecorator) setSymbolFilePath(path android.Path) {
	library.stubsSymbolFilePath = path
}

func (library *libraryDecorator) setVersionScriptPath(path android.OptionalPath) {
	library.versionScriptPath = path
}

// A minimal interface of BaseModuleContext, for use in IncomingTransition.
type VersionedInterfaceContext interface {
	android.ConfigContext
	android.ModuleErrorContext
	android.ArchModuleContext
	Module() android.Module
	HasMutatorFinished(mutatorName string) bool
	OtherModulePropertyErrorf(module android.ModuleOrProxy, property string, fmt string, args ...interface{})
}

type VersionedInterface interface {
	BuildStubs() bool
	SetBuildStubs(isLatest bool)
	HasStubsVariants() bool
	IsStubsImplementationRequired() bool
	SetStubsVersion(string)
	StubsVersion() string

	StubsVersions(ctx VersionedInterfaceContext) []string
	SetAllStubsVersions([]string)
	AllStubsVersions() []string

	ImplementationModuleName(name string) string
	HasLLNDKStubs() bool
	HasLLNDKHeaders() bool
	HasVendorPublicLibrary() bool
	IsLLNDKMovedToApex() bool

	GetAPIListCoverageXMLPath() android.ModuleOutPath
}

var _ libraryInterface = (*libraryDecorator)(nil)
var _ VersionedInterface = (*libraryDecorator)(nil)

func (library *libraryDecorator) getLibNameHelper(baseModuleName string, inVendor bool, inProduct bool) string {
	name := library.libName
	if name == "" {
		name = String(library.Properties.Stem)
		if name == "" {
			name = baseModuleName
		}
	}

	suffix := ""
	if inVendor {
		suffix = String(library.Properties.Target.Vendor.Suffix)
	} else if inProduct {
		suffix = String(library.Properties.Target.Product.Suffix)
	}
	if suffix == "" {
		suffix = String(library.Properties.Suffix)
	}

	return name + suffix
}

// getLibName returns the actual canonical name of the library (the name which
// should be passed to the linker via linker flags).
func (library *libraryDecorator) getLibName(ctx BaseModuleContext) string {
	name := library.getLibNameHelper(ctx.baseModuleName(), ctx.inVendor(), ctx.inProduct())

	if ctx.Host() && Bool(library.Properties.Unique_host_soname) {
		if !strings.HasSuffix(name, "-host") {
			name = name + "-host"
		}
	}

	return name
}

var versioningMacroNamesListMutex sync.Mutex

func (library *libraryDecorator) linkerInit(ctx BaseModuleContext) {
	location := InstallInSystem
	if library.baseLinker.sanitize.inSanitizerDir() {
		location = InstallInSanitizerDir
	}
	library.baseInstaller.location = location
	library.baseLinker.linkerInit(ctx)
	// Let baseLinker know whether this variant is for stubs or not, so that
	// it can omit things that are not required for linking stubs.
	library.baseLinker.dynamicProperties.BuildStubs = library.BuildStubs()

	if library.BuildStubs() {
		macroNames := versioningMacroNamesList(ctx.Config())
		myName := versioningMacroName(ctx.ModuleName())
		versioningMacroNamesListMutex.Lock()
		defer versioningMacroNamesListMutex.Unlock()
		if (*macroNames)[myName] == "" {
			(*macroNames)[myName] = ctx.ModuleName()
		} else if (*macroNames)[myName] != ctx.ModuleName() {
			ctx.ModuleErrorf("Macro name %q for versioning conflicts with macro name from module %q ", myName, (*macroNames)[myName])
		}
	}
}

func (library *libraryDecorator) compilerDeps(ctx DepsContext, deps Deps) Deps {
	if ctx.IsLlndk() {
		// LLNDK libraries ignore most of the properties on the cc_library and use the
		// LLNDK-specific properties instead.
		return deps
	}

	deps = library.baseCompiler.compilerDeps(ctx, deps)

	return deps
}

func (library *libraryDecorator) linkerDeps(ctx DepsContext, deps Deps) Deps {
	if ctx.IsLlndk() {
		// LLNDK libraries ignore most of the properties on the cc_library and use the
		// LLNDK-specific properties instead.
		deps.HeaderLibs = append([]string(nil), library.Properties.Llndk.Export_llndk_headers...)
		deps.ReexportHeaderLibHeaders = append([]string(nil), library.Properties.Llndk.Export_llndk_headers...)
		return deps
	}
	if ctx.IsVendorPublicLibrary() {
		headers := library.Properties.Vendor_public_library.Export_public_headers
		deps.HeaderLibs = append([]string(nil), headers...)
		deps.ReexportHeaderLibHeaders = append([]string(nil), headers...)
		return deps
	}

	if library.static() {
		// Compare with nil because an empty list needs to be propagated.
		if library.StaticProperties.Static.System_shared_libs != nil {
			library.baseLinker.Properties.System_shared_libs = library.StaticProperties.Static.System_shared_libs
		}
	} else if library.shared() {
		// Compare with nil because an empty list needs to be propagated.
		if library.SharedProperties.Shared.System_shared_libs != nil {
			library.baseLinker.Properties.System_shared_libs = library.SharedProperties.Shared.System_shared_libs
		}
	}

	deps = library.baseLinker.linkerDeps(ctx, deps)

	if library.static() {
		deps.WholeStaticLibs = append(deps.WholeStaticLibs,
			library.StaticProperties.Static.Whole_static_libs.GetOrDefault(ctx, nil)...)
		deps.StaticLibs = append(deps.StaticLibs, library.StaticProperties.Static.Static_libs.GetOrDefault(ctx, nil)...)
		deps.SharedLibs = append(deps.SharedLibs, library.StaticProperties.Static.Shared_libs.GetOrDefault(ctx, nil)...)

		deps.ReexportSharedLibHeaders = append(deps.ReexportSharedLibHeaders, library.StaticProperties.Static.Export_shared_lib_headers...)
		deps.ReexportStaticLibHeaders = append(deps.ReexportStaticLibHeaders, library.StaticProperties.Static.Export_static_lib_headers...)
	} else if library.shared() {
		if library.baseLinker.Properties.crt() {
			deps.CrtBegin = append(deps.CrtBegin, ctx.toolchain().CrtBeginSharedLibrary()...)
			deps.CrtEnd = append(deps.CrtEnd, ctx.toolchain().CrtEndSharedLibrary()...)

		}
		if library.baseLinker.Properties.crtPadSegment() {
			deps.CrtEnd = append(deps.CrtEnd, ctx.toolchain().CrtPadSegmentSharedLibrary()...)
		}
		deps.WholeStaticLibs = append(deps.WholeStaticLibs, library.SharedProperties.Shared.Whole_static_libs.GetOrDefault(ctx, nil)...)
		deps.StaticLibs = append(deps.StaticLibs, library.SharedProperties.Shared.Static_libs.GetOrDefault(ctx, nil)...)
		deps.SharedLibs = append(deps.SharedLibs, library.SharedProperties.Shared.Shared_libs.GetOrDefault(ctx, nil)...)

		deps.ReexportSharedLibHeaders = append(deps.ReexportSharedLibHeaders, library.SharedProperties.Shared.Export_shared_lib_headers...)
		deps.ReexportStaticLibHeaders = append(deps.ReexportStaticLibHeaders, library.SharedProperties.Shared.Export_static_lib_headers...)

		deps.LlndkHeaderLibs = append(deps.LlndkHeaderLibs, library.Properties.Llndk.Export_llndk_headers...)
	}
	if ctx.inVendor() {
		deps.WholeStaticLibs = removeListFromList(deps.WholeStaticLibs, library.baseLinker.Properties.Target.Vendor.Exclude_static_libs)
		deps.SharedLibs = removeListFromList(deps.SharedLibs, library.baseLinker.Properties.Target.Vendor.Exclude_shared_libs)
		deps.StaticLibs = removeListFromList(deps.StaticLibs, library.baseLinker.Properties.Target.Vendor.Exclude_static_libs)
		deps.ReexportSharedLibHeaders = removeListFromList(deps.ReexportSharedLibHeaders, library.baseLinker.Properties.Target.Vendor.Exclude_shared_libs)
		deps.ReexportStaticLibHeaders = removeListFromList(deps.ReexportStaticLibHeaders, library.baseLinker.Properties.Target.Vendor.Exclude_static_libs)
	}
	if ctx.inProduct() {
		deps.WholeStaticLibs = removeListFromList(deps.WholeStaticLibs, library.baseLinker.Properties.Target.Product.Exclude_static_libs)
		deps.SharedLibs = removeListFromList(deps.SharedLibs, library.baseLinker.Properties.Target.Product.Exclude_shared_libs)
		deps.StaticLibs = removeListFromList(deps.StaticLibs, library.baseLinker.Properties.Target.Product.Exclude_static_libs)
		deps.ReexportSharedLibHeaders = removeListFromList(deps.ReexportSharedLibHeaders, library.baseLinker.Properties.Target.Product.Exclude_shared_libs)
		deps.ReexportStaticLibHeaders = removeListFromList(deps.ReexportStaticLibHeaders, library.baseLinker.Properties.Target.Product.Exclude_static_libs)
	}
	if ctx.inRecovery() {
		deps.WholeStaticLibs = removeListFromList(deps.WholeStaticLibs, library.baseLinker.Properties.Target.Recovery.Exclude_static_libs)
		deps.SharedLibs = removeListFromList(deps.SharedLibs, library.baseLinker.Properties.Target.Recovery.Exclude_shared_libs)
		deps.StaticLibs = removeListFromList(deps.StaticLibs, library.baseLinker.Properties.Target.Recovery.Exclude_static_libs)
		deps.ReexportSharedLibHeaders = removeListFromList(deps.ReexportSharedLibHeaders, library.baseLinker.Properties.Target.Recovery.Exclude_shared_libs)
		deps.ReexportStaticLibHeaders = removeListFromList(deps.ReexportStaticLibHeaders, library.baseLinker.Properties.Target.Recovery.Exclude_static_libs)
	}
	if ctx.inRamdisk() {
		deps.WholeStaticLibs = removeListFromList(deps.WholeStaticLibs, library.baseLinker.Properties.Target.Ramdisk.Exclude_static_libs)
		deps.SharedLibs = removeListFromList(deps.SharedLibs, library.baseLinker.Properties.Target.Ramdisk.Exclude_shared_libs)
		deps.StaticLibs = removeListFromList(deps.StaticLibs, library.baseLinker.Properties.Target.Ramdisk.Exclude_static_libs)
		deps.ReexportSharedLibHeaders = removeListFromList(deps.ReexportSharedLibHeaders, library.baseLinker.Properties.Target.Ramdisk.Exclude_shared_libs)
		deps.ReexportStaticLibHeaders = removeListFromList(deps.ReexportStaticLibHeaders, library.baseLinker.Properties.Target.Ramdisk.Exclude_static_libs)
	}
	if ctx.inVendorRamdisk() {
		deps.WholeStaticLibs = removeListFromList(deps.WholeStaticLibs, library.baseLinker.Properties.Target.Vendor_ramdisk.Exclude_static_libs)
		deps.SharedLibs = removeListFromList(deps.SharedLibs, library.baseLinker.Properties.Target.Vendor_ramdisk.Exclude_shared_libs)
		deps.StaticLibs = removeListFromList(deps.StaticLibs, library.baseLinker.Properties.Target.Vendor_ramdisk.Exclude_static_libs)
		deps.ReexportSharedLibHeaders = removeListFromList(deps.ReexportSharedLibHeaders, library.baseLinker.Properties.Target.Vendor_ramdisk.Exclude_shared_libs)
		deps.ReexportStaticLibHeaders = removeListFromList(deps.ReexportStaticLibHeaders, library.baseLinker.Properties.Target.Vendor_ramdisk.Exclude_static_libs)
	}
	if ctx.inOtaRecoveryRamdisk() {
		if library.baseLinker.Properties.Target.Ota_recovery_ramdisk.Exclude_static_libs == nil &&
			library.baseLinker.Properties.Target.Ota_recovery_ramdisk.Exclude_shared_libs == nil {
			deps.WholeStaticLibs = removeListFromList(deps.WholeStaticLibs, library.baseLinker.Properties.Target.Recovery.Exclude_static_libs)
			deps.SharedLibs = removeListFromList(deps.SharedLibs, library.baseLinker.Properties.Target.Recovery.Exclude_shared_libs)
			deps.StaticLibs = removeListFromList(deps.StaticLibs, library.baseLinker.Properties.Target.Recovery.Exclude_static_libs)
			deps.ReexportSharedLibHeaders = removeListFromList(deps.ReexportSharedLibHeaders, library.baseLinker.Properties.Target.Recovery.Exclude_shared_libs)
			deps.ReexportStaticLibHeaders = removeListFromList(deps.ReexportStaticLibHeaders, library.baseLinker.Properties.Target.Recovery.Exclude_static_libs)
		}

		deps.WholeStaticLibs = removeListFromList(deps.WholeStaticLibs, library.baseLinker.Properties.Target.Ota_recovery_ramdisk.Exclude_static_libs)
		deps.SharedLibs = removeListFromList(deps.SharedLibs, library.baseLinker.Properties.Target.Ota_recovery_ramdisk.Exclude_shared_libs)
		deps.StaticLibs = removeListFromList(deps.StaticLibs, library.baseLinker.Properties.Target.Ota_recovery_ramdisk.Exclude_static_libs)
		deps.ReexportSharedLibHeaders = removeListFromList(deps.ReexportSharedLibHeaders, library.baseLinker.Properties.Target.Ota_recovery_ramdisk.Exclude_shared_libs)
		deps.ReexportStaticLibHeaders = removeListFromList(deps.ReexportStaticLibHeaders, library.baseLinker.Properties.Target.Ota_recovery_ramdisk.Exclude_static_libs)
	}
	return deps
}

func (library *libraryDecorator) linkerSpecifiedDeps(ctx android.ConfigurableEvaluatorContext, module *Module, specifiedDeps specifiedDeps) specifiedDeps {
	specifiedDeps = library.baseLinker.linkerSpecifiedDeps(ctx, module, specifiedDeps)
	var properties StaticOrSharedProperties
	if library.static() {
		properties = library.StaticProperties.Static
	} else if library.shared() {
		properties = library.SharedProperties.Shared
	}

	eval := module.ConfigurableEvaluator(ctx)
	specifiedDeps.sharedLibs = append(specifiedDeps.sharedLibs, properties.Shared_libs.GetOrDefault(eval, nil)...)

	// Must distinguish nil and [] in system_shared_libs - ensure that [] in
	// either input list doesn't come out as nil.
	if specifiedDeps.systemSharedLibs == nil {
		specifiedDeps.systemSharedLibs = properties.System_shared_libs
	} else {
		specifiedDeps.systemSharedLibs = append(specifiedDeps.systemSharedLibs, properties.System_shared_libs...)
	}

	specifiedDeps.sharedLibs = android.FirstUniqueStrings(specifiedDeps.sharedLibs)
	if len(specifiedDeps.systemSharedLibs) > 0 {
		// Skip this if systemSharedLibs is either nil or [], to ensure they are
		// retained.
		specifiedDeps.systemSharedLibs = android.FirstUniqueStrings(specifiedDeps.systemSharedLibs)
	}
	return specifiedDeps
}

func (library *libraryDecorator) moduleInfoJSON(ctx ModuleContext, moduleInfoJSON *android.ModuleInfoJSON) {
	if library.static() {
		moduleInfoJSON.Class = []string{"STATIC_LIBRARIES"}
		moduleInfoJSON.Uninstallable = true
	} else if library.shared() {
		moduleInfoJSON.Class = []string{"SHARED_LIBRARIES"}
	} else if library.header() {
		moduleInfoJSON.Class = []string{"HEADER_LIBRARIES"}
		moduleInfoJSON.Uninstallable = true
	}

	if library.BuildStubs() && library.StubsVersion() != "" {
		moduleInfoJSON.SubName += "." + library.StubsVersion()
	}

	// If a library providing a stub is included in an APEX, the private APIs of the library
	// is accessible only inside the APEX. From outside of the APEX, clients can only use the
	// public APIs via the stub. To enforce this, the (latest version of the) stub gets the
	// name of the library. The impl library instead gets the `.bootstrap` suffix to so that
	// they can be exceptionally used directly when APEXes are not available (e.g. during the
	// very early stage in the boot process).
	if len(library.Properties.Stubs.Versions) > 0 && !ctx.Host() && ctx.notInPlatform() &&
		!ctx.inRamdisk() && !ctx.inVendorRamdisk() && !ctx.inOtaRecoveryRamdisk() &&
		!ctx.inRecovery() && !ctx.useVndk() && !ctx.static() {
		if library.BuildStubs() && library.isLatestStubVersion() {
			moduleInfoJSON.SubName = ""
		}
		if !library.BuildStubs() {
			moduleInfoJSON.SubName = ".bootstrap"
		}
	}

	library.baseLinker.moduleInfoJSON(ctx, moduleInfoJSON)
}

func (library *libraryDecorator) linkStatic(ctx ModuleContext,
	flags Flags, deps PathDeps, objs Objects) android.Path {

	library.objects = deps.WholeStaticLibObjs.Copy()
	library.objects = library.objects.Append(objs)
	library.wholeStaticLibsFromPrebuilts = android.CopyOfPaths(deps.WholeStaticLibsFromPrebuilts)

	if library.wideStaticlibForMake || Bool(library.Properties.Force_rust_staticlib) {
		if generatedLib := GenerateRustStaticlib(ctx, deps.RustRlibDeps); generatedLib != nil {
			// WholeStaticLibsFromPrebuilts are .a files that get included whole into the resulting staticlib
			// so reuse that here for our Rust staticlibs because we don't have individual object files for
			// these.
			deps.WholeStaticLibsFromPrebuilts = append(deps.WholeStaticLibsFromPrebuilts, generatedLib)
		}
	}

	fileName := library.getLibName(ctx) + staticLibraryExtension
	outputFile := android.PathForModuleOut(ctx, fileName)
	builderFlags := flagsToBuilderFlags(flags)

	if Bool(library.baseLinker.Properties.Use_version_lib) {
		if ctx.Host() {
			versionedOutputFile := outputFile
			outputFile = android.PathForModuleOut(ctx, "unversioned", fileName)
			library.injectVersionSymbol(ctx, outputFile, versionedOutputFile)
		} else {
			versionedOutputFile := android.PathForModuleOut(ctx, "versioned", fileName)
			library.defaultDistFile = versionedOutputFile
			library.injectVersionSymbol(ctx, outputFile, versionedOutputFile)
		}
	}

	transformObjToStaticLib(ctx, library.objects.objFiles, deps.WholeStaticLibsFromPrebuilts, builderFlags, outputFile, nil, objs.tidyDepFiles)

	library.coverageOutputFile = transformCoverageFilesToZip(ctx, library.objects, ctx.ModuleName())

	ctx.CheckbuildFile(outputFile)

	if library.static() || library.bundleStatic() {
		// Note on the difference between WholeStaticLibsFromPrebuilts and TransitiveWholeStaticLibs:
		//
		// 1. WholeStaticLibsFromPrebuilts: This is an OPERATIONAL list of prebuilt .a files.
		//    Since prebuilt libraries don't have .o files, we cannot merge them using objects.
		//    Instead, the archiver rule (llvm-ar) uses this list to physically extract and merge
		//    their prebuilt .a contents into this module's output .a file at build time.
		//
		// 2. TransitiveWholeStaticLibs: This is a METADATA map (depset) of all direct and transitive
		//    whole static libraries (both source and prebuilt). It is not used for physical merging
		//    by this module itself, but is propagated up to allow downstream consumers (like cc_library_bundle)
		//    to perform clean deduplication and avoid double whole-archiving.
		android.SetProvider(ctx, StaticLibraryInfoProvider, StaticLibraryInfo{
			StaticLibrary:                outputFile,
			ReuseObjects:                 library.reuseObjects,
			Objects:                      library.objects,
			WholeStaticLibsFromPrebuilts: library.wholeStaticLibsFromPrebuilts,

			TransitiveStaticLibrariesForOrdering: depset.NewBuilder[android.Path](depset.TOPOLOGICAL).
				Direct(outputFile).
				Transitive(deps.TranstiveStaticLibrariesForOrdering).
				Build(),
			TransitiveWholeStaticLibs: depset.NewBuilder[android.Path](depset.POSTORDER).
				Direct(deps.WholeStaticLibs...).
				Transitive(collectTransitiveWholeStaticLibs(ctx)...).
				Build(),
			TransitiveStaticLibs: depset.NewBuilder[android.Path](depset.TOPOLOGICAL).
				Direct(deps.StaticLibs...).
				Transitive(collectTransitiveStaticLibs(ctx)...).
				Build(),
		})
	}

	if library.header() {
		android.SetProvider(ctx, HeaderLibraryInfoProvider, HeaderLibraryInfo{})
	}

	return outputFile
}

func collectTransitiveWholeStaticLibs(ctx ModuleContext) []depset.DepSet[android.Path] {
	var transitiveWholeLibs []depset.DepSet[android.Path]
	ctx.VisitDirectDepsProxy(func(dep android.ModuleProxy) {
		tag := ctx.OtherModuleDependencyTag(dep)
		if IsWholeStaticDepTag(tag) || tag == bundleDepTag {
			if info, ok := android.OtherModuleProvider(ctx, dep, StaticLibraryInfoProvider); ok {
				transitiveWholeLibs = append(transitiveWholeLibs, info.TransitiveWholeStaticLibs)
			}
		}
	})
	return transitiveWholeLibs
}

func collectTransitiveStaticLibs(ctx ModuleContext) []depset.DepSet[android.Path] {
	var transitiveLibs []depset.DepSet[android.Path]
	ctx.VisitDirectDepsProxy(func(dep android.ModuleProxy) {
		tag := ctx.OtherModuleDependencyTag(dep)
		if IsStaticDepTag(tag) || IsWholeStaticDepTag(tag) || tag == bundleDepTag {
			if info, ok := android.OtherModuleProvider(ctx, dep, StaticLibraryInfoProvider); ok {
				transitiveLibs = append(transitiveLibs, info.TransitiveStaticLibs)
			}
		}
	})
	return transitiveLibs
}

func ndkSharedLibDeps(ctx ModuleContext) android.Paths {
	if ctx.Module().(*Module).IsSdkVariant() {
		// The NDK sysroot timestamp file depends on all the NDK
		// sysroot header and shared library files.
		return android.Paths{getNdkBaseTimestampFile(ctx)}
	}
	return nil
}

func (library *libraryDecorator) linkShared(ctx ModuleContext,
	flags Flags, deps PathDeps, objs Objects) android.Path {

	var linkerDeps android.Paths
	linkerDeps = append(linkerDeps, ndkSharedLibDeps(ctx)...)

	exportedSymbols := ctx.ExpandOptionalSource(library.Properties.Exported_symbols_list, "exported_symbols_list")
	unexportedSymbols := ctx.ExpandOptionalSource(library.Properties.Unexported_symbols_list, "unexported_symbols_list")
	forceNotWeakSymbols := ctx.ExpandOptionalSource(library.Properties.Force_symbols_not_weak_list, "force_symbols_not_weak_list")
	forceWeakSymbols := ctx.ExpandOptionalSource(library.Properties.Force_symbols_weak_list, "force_symbols_weak_list")
	if !ctx.Darwin() {
		if exportedSymbols.Valid() {
			ctx.PropertyErrorf("exported_symbols_list", "Only supported on Darwin")
		}
		if unexportedSymbols.Valid() {
			ctx.PropertyErrorf("unexported_symbols_list", "Only supported on Darwin")
		}
		if forceNotWeakSymbols.Valid() {
			ctx.PropertyErrorf("force_symbols_not_weak_list", "Only supported on Darwin")
		}
		if forceWeakSymbols.Valid() {
			ctx.PropertyErrorf("force_symbols_weak_list", "Only supported on Darwin")
		}
	} else {
		if exportedSymbols.Valid() {
			flags.Local.LdFlags = flags.Local.LdFlags.AppendNoDeps("-Wl,-exported_symbols_list,", exportedSymbols.String())
			flags.Local.LdFlags.Deps = append(flags.Local.LdFlags.Deps, exportedSymbols.Path())
		}
		if unexportedSymbols.Valid() {
			flags.Local.LdFlags = flags.Local.LdFlags.AppendNoDeps("-Wl,-unexported_symbols_list,", unexportedSymbols.String())
			flags.Local.LdFlags.Deps = append(flags.Local.LdFlags.Deps, unexportedSymbols.Path())
		}
		if forceNotWeakSymbols.Valid() {
			flags.Local.LdFlags = flags.Local.LdFlags.AppendNoDeps("-Wl,-force_symbols_not_weak_list,", forceNotWeakSymbols.String())
			flags.Local.LdFlags.Deps = append(flags.Local.LdFlags.Deps, forceNotWeakSymbols.Path())
		}
		if forceWeakSymbols.Valid() {
			flags.Local.LdFlags = flags.Local.LdFlags.AppendNoDeps("-Wl,-force_symbols_weak_list,", forceWeakSymbols.String())
			flags.Local.LdFlags.Deps = append(flags.Local.LdFlags.Deps, forceWeakSymbols.Path())
		}
	}
	if library.versionScriptPath.Valid() {
		flags.Local.LdFlags = flags.Local.LdFlags.AppendNoDeps("-Wl,--version-script," + library.versionScriptPath.String())
		flags.Local.LdFlags.Deps = append(flags.Local.LdFlags.Deps, library.versionScriptPath.Path())
	}

	fileName := library.getLibName(ctx) + flags.Toolchain.ShlibSuffix()
	outputFile := android.PathForModuleOut(ctx, "before_final_validations", fileName)
	finalOutputFile := outputFile

	var implicitOutputs android.WritablePaths
	if ctx.Windows() {
		importLibraryPath := android.PathForModuleOut(ctx, pathtools.ReplaceExtension(fileName, "lib"))

		flags.Local.LdFlags = flags.Local.LdFlags.AppendNoDeps("-Wl,--out-implib=" + importLibraryPath.String())
		implicitOutputs = append(implicitOutputs, importLibraryPath)
	}

	builderFlags := flagsToBuilderFlags(flags)

	if ctx.Darwin() && deps.DarwinSecondArchOutput.Valid() {
		fatOutputFile := outputFile
		outputFile = android.PathForModuleOut(ctx, "pre-fat", fileName)
		transformDarwinUniversalBinary(ctx, fatOutputFile, outputFile, deps.DarwinSecondArchOutput.Path())
	}

	// Optimize out relinking against shared libraries whose interface hasn't changed by
	// depending on a table of contents file instead of the library itself.
	tocFile := outputFile.ReplaceExtension(ctx, flags.Toolchain.ShlibSuffix()[1:]+".toc")
	library.tocFile = android.OptionalPathForPath(tocFile)
	TransformSharedObjectToToc(ctx, outputFile, tocFile)

	stripFlags := flagsToStripFlags(flags)
	needsStrip := library.stripper.NeedsStrip(ctx)
	if library.BuildStubs() {
		// No need to strip stubs libraries
		needsStrip = false
	}
	if needsStrip {
		if ctx.Darwin() {
			stripFlags.StripUseGnuStrip = true
		}
		strippedOutputFile := outputFile
		outputFile = android.PathForModuleOut(ctx, "unstripped", fileName)
		library.stripper.StripExecutableOrSharedLib(ctx, outputFile, strippedOutputFile, stripFlags)
	}
	library.unstrippedOutputFile = outputFile

	outputFile = maybeInjectBoringSSLHash(ctx, outputFile, library.Properties.Inject_bssl_hash, fileName)

	if Bool(library.baseLinker.Properties.Use_version_lib) {
		if ctx.Host() {
			versionedOutputFile := outputFile
			outputFile = android.PathForModuleOut(ctx, "unversioned", fileName)
			library.injectVersionSymbol(ctx, outputFile, versionedOutputFile)
		} else {
			versionedOutputFile := android.PathForModuleOut(ctx, "versioned", fileName)
			library.defaultDistFile = versionedOutputFile

			if library.stripper.NeedsStrip(ctx) {
				out := android.PathForModuleOut(ctx, "versioned-stripped", fileName)
				library.defaultDistFile = out
				library.stripper.StripExecutableOrSharedLib(ctx, versionedOutputFile, out, stripFlags)
			}

			library.injectVersionSymbol(ctx, outputFile, versionedOutputFile)
		}
	}

	// Generate an output file for dist as if strip: "all" is set on the module.
	// Currently this is for layoutlib release process only.
	for _, dist := range ctx.Module().(*Module).Dists() {
		if dist.Tag != nil && *dist.Tag == "stripped_all" {
			strippedAllOutputFile := android.PathForModuleOut(ctx, "stripped_all", fileName)
			transformStrip(ctx, outputFile, strippedAllOutputFile, StripFlags{Toolchain: flags.Toolchain})
			library.strippedAllOutputFile = strippedAllOutputFile
			break
		}
	}

	sharedLibs := deps.EarlySharedLibs
	sharedLibs = append(sharedLibs, deps.SharedLibs...)
	sharedLibs = append(sharedLibs, deps.LateSharedLibs...)

	linkerDeps = append(linkerDeps, deps.EarlySharedLibsDeps...)
	linkerDeps = append(linkerDeps, deps.SharedLibsDeps...)
	linkerDeps = append(linkerDeps, deps.LateSharedLibsDeps...)

	if generatedLib := GenerateRustStaticlib(ctx, deps.RustRlibDeps); generatedLib != nil && !library.BuildStubs() {
		if ctx.Module().(*Module).WholeRustStaticlib {
			deps.WholeStaticLibs = append(deps.WholeStaticLibs, generatedLib)
		} else {
			deps.StaticLibs = append(deps.StaticLibs, generatedLib)
		}
	}

	if ctx.isLFIVariation() || ctx.isLFIEnabled() {
		// Technically it could be, but the android security team has decided we only want it
		// on static libraries.
		ctx.ModuleErrorf("LFI cannot be enabled on a shared library")
	}

	objs.sAbiDumpFiles = append(objs.sAbiDumpFiles, deps.StaticLibObjs.sAbiDumpFiles...)
	objs.sAbiDumpFiles = append(objs.sAbiDumpFiles, deps.WholeStaticLibObjs.sAbiDumpFiles...)
	LinkSAbiDumpFiles(ctx, deps.LlndkIncludeDirs, deps.LlndkSystemIncludeDirs, objs.sAbiDumpFiles, fileName, finalOutputFile)

	transformObjToDynamicBinary(ctx, objs.objFiles, sharedLibs,
		deps.StaticLibs, deps.LateStaticLibs, deps.WholeStaticLibs, linkerDeps, deps.CrtBegin,
		deps.CrtEnd, false, builderFlags, outputFile, implicitOutputs, objs.tidyDepFiles)

	// We want to run the abi diff when the binary is built, but both the source abi report and
	// the abi diff depends on the binary. create_reference_dumps.py tries to build the source
	// reports to update the checked-in reports for the diff, so it needs to be able to build the
	// source report without running the abi diff (because it's failing, and the user is trying to
	// update it). So copy the binary to a new location and build the abi diffs when doing that
	// copy, so that the source report doesn't have a path to the abi diffs.
	copied := android.PathForModuleOut(ctx, fileName)
	android.CopyFileRule(ctx, finalOutputFile, copied, library.sAbiDiff...)
	finalOutputFile = copied

	objs.coverageFiles = append(objs.coverageFiles, deps.StaticLibObjs.coverageFiles...)
	objs.coverageFiles = append(objs.coverageFiles, deps.WholeStaticLibObjs.coverageFiles...)

	library.coverageOutputFile = transformCoverageFilesToZip(ctx, objs, library.getLibName(ctx))

	var transitiveStaticLibrariesForOrdering depset.DepSet[android.Path]
	if static := ctx.GetDirectDepsProxyWithTag(staticVariantTag); len(static) > 0 {
		s, _ := android.OtherModuleProvider(ctx, static[0], StaticLibraryInfoProvider)
		transitiveStaticLibrariesForOrdering = s.TransitiveStaticLibrariesForOrdering
	}

	android.SetProvider(ctx, SharedLibraryInfoProvider, SharedLibraryInfo{
		TableOfContents:                      android.OptionalPathForPath(tocFile),
		SharedLibrary:                        finalOutputFile,
		DepsSharedLibs:                       depset.New(depset.POSTORDER, deps.SharedLibs, nil),
		TransitiveStaticLibrariesForOrdering: transitiveStaticLibrariesForOrdering,
		Target:                               ctx.Target(),
		IsStubs:                              library.BuildStubs(),
		ImplFromApex:                         ctx.notInPlatform() || (ctx.IsLlndk() && library.IsLLNDKMovedToApex()),
	})

	AddStubDependencyProviders(ctx)

	return finalOutputFile
}

// Visits the stub variants of the library and returns a struct containing the stub .so paths
func AddStubDependencyProviders(ctx android.BaseModuleContext) []SharedStubLibrary {
	stubsInfo := []SharedStubLibrary{}
	stubs := ctx.GetDirectDepsProxyWithTag(StubImplDepTag)
	if len(stubs) > 0 {
		for _, stub := range stubs {
			stubInfo, ok := android.OtherModuleProvider(ctx, stub, SharedLibraryInfoProvider)
			// TODO (b/275273834): Make this a hard error when the symbol files have been added to module sdk.
			if !ok {
				continue
			}
			linkable, ok := android.OtherModuleProvider(ctx, stub, LinkableInfoProvider)
			if !ok {
				panic(fmt.Errorf("stub is not a linkable module %s", stub))
			}
			flagInfo, _ := android.OtherModuleProvider(ctx, stub, FlagExporterInfoProvider)

			stubsInfo = append(stubsInfo, SharedStubLibrary{
				Version:           linkable.StubsVersion,
				SharedLibraryInfo: stubInfo,
				FlagExporterInfo:  flagInfo,
			})
		}
		if len(stubsInfo) > 0 {
			android.SetProvider(ctx, SharedLibraryStubsProvider, SharedLibraryStubsInfo{
				SharedStubLibraries: stubsInfo,
				IsLLNDK:             ctx.Module().(LinkableInterface).IsLlndk(),
			})
		}
	}

	return stubsInfo
}

func (library *libraryDecorator) unstrippedOutputFilePath() android.Path {
	return library.unstrippedOutputFile
}

func (library *libraryDecorator) strippedAllOutputFilePath() android.Path {
	return library.strippedAllOutputFile
}

func (library *libraryDecorator) disableStripping() {
	library.stripper.StripProperties.Strip.None = BoolPtr(true)
}

func (library *libraryDecorator) nativeCoverage() bool {
	if library.header() || library.BuildStubs() {
		return false
	}
	return true
}

func (library *libraryDecorator) coverageOutputFilePath() android.OptionalPath {
	return library.coverageOutputFile
}

func (library *libraryDecorator) exportedIncludeDirsForAbiCheck(ctx ModuleContext) ([]string, android.Paths) {
	exportIncludeDirsPaths, deps := library.flagExporter.exportedIncludes(ctx)
	exportIncludeDirs := exportIncludeDirsPaths.Strings()
	exportIncludeDirs = append(exportIncludeDirs, library.sabi.Properties.ReexportedIncludes...)
	exportSystemIncludeDirs := library.flagExporter.exportedSystemIncludes(ctx).Strings()
	exportSystemIncludeDirs = append(exportSystemIncludeDirs, library.sabi.Properties.ReexportedSystemIncludes...)
	// The ABI checker does not distinguish normal and system headers.
	return append(exportIncludeDirs, exportSystemIncludeDirs...), deps
}

func LlndkIncludeDirsForAbiCheck(ctx android.ModuleContext, llndkIncludeDirs, llndkSystemIncludeDirs android.Paths) ([]string, android.Paths) {
	var includeDirs, systemIncludeDirs []string
	var extraDeps android.Paths
	library, ok := ctx.Module().(VersionedLinkableInterface)
	if !ok {
		ctx.ModuleErrorf("Called LlndkIncludeDirs on non-versioned module")
		return nil, nil
	}
	if library.OverrideExportIncludeDirs() != nil {
		includeDirs = append(includeDirs, android.PathsForModuleSrc(
			ctx, library.OverrideExportIncludeDirs()).Strings()...)
	} else {
		newIncludeDirs, newDeps := library.ExportedIncludes(ctx)
		includeDirs = append(includeDirs, newIncludeDirs.Strings()...)
		extraDeps = append(extraDeps, newDeps...)
		// Ignore library.sabi.Properties.ReexportedIncludes because
		// LLNDK does not reexport the implementation's dependencies, such as export_header_libs.
	}

	systemIncludeDirs = append(systemIncludeDirs,
		library.ExportedSystemIncludes(ctx).Strings()...)
	if Bool(library.ExportHeadersAsSystem()) {
		systemIncludeDirs = append(systemIncludeDirs, includeDirs...)
		includeDirs = nil
	}
	// Header libs.
	includeDirs = append(includeDirs, llndkIncludeDirs.Strings()...)
	systemIncludeDirs = append(systemIncludeDirs, llndkSystemIncludeDirs.Strings()...)
	// The ABI checker does not distinguish normal and system headers.
	return append(includeDirs, systemIncludeDirs...), extraDeps
}

func LinkLlndkSAbiDumpFiles(ctx android.ModuleContext,
	llndkIncludeDirs, llndkSystemIncludeDirs, sAbiDumpFiles android.Paths, soFile android.Path, libFileName string,
	excludeSymbolVersions, excludeSymbolTags []string,
	sdkVersionForVendorApiLevel string) android.Path {
	// Though LLNDK is implemented in system, the callers in vendor cannot include CommonGlobalIncludes,
	// so commonGlobalIncludes is false.
	library, ok := ctx.Module().(VersionedLinkableInterface)
	if !ok {
		ctx.ModuleErrorf("Called LinkLlndkSAbiDumpFiles on non-versioned module")
		return nil
	}

	includeDirs, includeDirsDeps := LlndkIncludeDirsForAbiCheck(ctx, llndkIncludeDirs, llndkSystemIncludeDirs)
	return transformDumpToLinkedDump(ctx,
		sAbiDumpFiles, soFile, libFileName+".llndk",
		includeDirs, includeDirsDeps,
		android.OptionalPathForModuleSrc(ctx, library.LlndkSymbolFile()),
		append([]string{"*_PLATFORM", "*_PRIVATE"}, excludeSymbolVersions...),
		append([]string{"platform-only", "draft"}, excludeSymbolTags...),
		[]string{"llndk"}, sdkVersionForVendorApiLevel, false /* commonGlobalIncludes */)
}

func linkApexSAbiDumpFiles(ctx android.ModuleContext, library VersionedLinkableInterface,
	sAbiDumpFiles android.Paths, soFile android.Path, libFileName string,
	excludeSymbolVersions, excludeSymbolTags []string,
	sdkVersion string) android.Path {
	exportedIncludeDirs, exportedIncludeDirsDeps := library.ExportedIncludeDirsForAbiCheck(ctx)
	return transformDumpToLinkedDump(ctx,
		sAbiDumpFiles, soFile, libFileName+".apex",
		exportedIncludeDirs, exportedIncludeDirsDeps,
		android.OptionalPathForModuleSrc(ctx, library.StubsSymbolFile()),
		append([]string{"*_PLATFORM", "*_PRIVATE"}, excludeSymbolVersions...),
		append([]string{"platform-only", "draft"}, excludeSymbolTags...),
		[]string{"apex", "systemapi"}, sdkVersion, requiresGlobalIncludes(ctx))
}

func getRefAbiDumpFile(ctx android.ModuleInstallPathContext,
	versionedDumpDir, fileName string) android.OptionalPath {

	currentArchType := ctx.Arch().ArchType
	primaryArchType := ctx.Config().DevicePrimaryArchType()
	archName := currentArchType.String()
	if currentArchType != primaryArchType {
		archName += "_" + primaryArchType.String()
	}

	return android.ExistentPathForSource(ctx, versionedDumpDir, archName, "source-based",
		fileName+".lsdump")
}

// Return the previous and current SDK versions for cross-version ABI diff.
func crossVersionAbiDiffSdkVersions(ctx android.ModuleContext, dumpDir string) (int, int) {
	sdkVersionInt := ctx.Config().PlatformSdkVersion().FinalInt()

	if ctx.Config().PlatformSdkFinal() {
		return sdkVersionInt - 1, sdkVersionInt
	} else {
		// The platform SDK version can be upgraded before finalization while the corresponding abi dumps hasn't
		// been generated. Thus the Cross-Version Check chooses PLATFORM_SDK_VERION - 1 as previous version.
		// This situation could be identified by checking the existence of the PLATFORM_SDK_VERION dump directory.
		versionedDumpDir := android.ExistentPathForSource(ctx,
			dumpDir, ctx.Config().PlatformSdkVersion().String())
		if versionedDumpDir.Valid() {
			return sdkVersionInt, sdkVersionInt + 1
		} else {
			return sdkVersionInt - 1, sdkVersionInt
		}
	}
}

// Return the SDK version for same-version ABI diff.
func currRefAbiDumpSdkVersion(ctx android.ModuleContext) string {
	if ctx.Config().PlatformSdkFinal() {
		// After sdk finalization, the ABI of the latest API level must be consistent with the source code,
		// so choose PLATFORM_SDK_VERSION as the current version.
		return ctx.Config().PlatformSdkVersion().String()
	} else {
		return "current"
	}
}

// sourceAbiDiff registers a build statement to compare linked sAbi dump files (.lsdump).
func sourceAbiDiff(ctx android.ModuleContext,
	sourceDump, referenceDump android.Path,
	baseName, nameExt string, isLlndk, allowExtensions bool,
	sourceVersion, errorMessage string) {
	library, ok := ctx.Module().(VersionedLinkableInterface)
	if !ok {
		ctx.ModuleErrorf("Called SourceAbiDiff on non-versioned module")
	}

	extraFlags := []string{"-target-version", sourceVersion}
	headerAbiChecker := library.GetHeaderAbiCheckerProperties()
	if Bool(headerAbiChecker.Check_all_apis) {
		extraFlags = append(extraFlags, "-check-all-apis")
	} else {
		extraFlags = append(extraFlags,
			"-allow-unreferenced-changes",
			"-allow-unreferenced-elf-symbol-changes")
		// The functions in standard libraries are not always declared in the headers.
		// Allow them to be added or removed without changing the symbols.
		if isBionic(ctx.ModuleName()) {
			extraFlags = append(extraFlags, "-allow-adding-removing-referenced-apis")
		}
	}
	if isLlndk {
		extraFlags = append(extraFlags, "-consider-opaque-types-different")
	}
	if allowExtensions {
		extraFlags = append(extraFlags, "-allow-extensions")
	}
	extraFlags = append(extraFlags, headerAbiChecker.Diff_flags...)

	library.SetSAbiDiff(append(
		library.SAbiDiff(),
		transformAbiDumpToAbiDiff(ctx, sourceDump, referenceDump,
			baseName, nameExt, extraFlags, errorMessage)))
}

func crossVersionAbiDiff(ctx android.ModuleContext,
	sourceDump, referenceDump android.Path,
	baseName, nameExt string, isLlndk bool, sourceVersion, prevDumpDir string) {

	errorMessage := "error: Please follow https://android.googlesource.com/platform/development/+/main/vndk/tools/header-checker/README.md#configure-cross_version-abi-check to resolve the difference between your source code and the ABI dumps in " + prevDumpDir

	sourceAbiDiff(ctx, sourceDump, referenceDump, baseName, nameExt,
		isLlndk, true /* allowExtensions */, sourceVersion, errorMessage)
}

func sameVersionAbiDiff(ctx android.ModuleContext,
	sourceDump, referenceDump android.Path,
	baseName, nameExt string, isLlndk bool, lsdumpTagName string) {

	libName := strings.TrimSuffix(baseName, filepath.Ext(baseName))
	errorMessage := "error: Please update ABI references with: $$ANDROID_BUILD_TOP/development/vndk/tools/header-checker/utils/create_reference_dumps.py --lib " + libName + " --lib-variant " + lsdumpTagName

	targetRelease := ctx.Config().Getenv("TARGET_RELEASE")
	if targetRelease != "" {
		errorMessage += " --release " + targetRelease
	}

	sourceAbiDiff(ctx, sourceDump, referenceDump, baseName, nameExt,
		isLlndk, false /* allowExtensions */, "current", errorMessage)
}

func optInAbiDiff(ctx android.ModuleContext,
	sourceDump, referenceDump android.Path,
	baseName, nameExt string, refDumpDir string, lsdumpTagName string) {
	libName := strings.TrimSuffix(baseName, filepath.Ext(baseName))
	errorMessage := "error: Please update ABI references with: $$ANDROID_BUILD_TOP/development/vndk/tools/header-checker/utils/create_reference_dumps.py --lib " + libName + " --lib-variant " + lsdumpTagName + " --ref-dump-dir $$ANDROID_BUILD_TOP/" + refDumpDir

	targetRelease := ctx.Config().Getenv("TARGET_RELEASE")
	if targetRelease != "" {
		errorMessage += " --release " + targetRelease
	}

	// Most opt-in libraries do not have dumps for all default architectures.
	if ctx.Config().HasDeviceProduct() {
		// Instead of showing the product name directly, use an env variable to
		// the error message to avoid changing build rules just because of lunch
		// target change.
		errorMessage += " --product $$TARGET_PRODUCT"
	}

	sourceAbiDiff(ctx, sourceDump, referenceDump, baseName, nameExt,
		false /* isLlndk */, false /* allowExtensions */, "current", errorMessage)
}

func LinkSAbiDumpFiles(ctx android.ModuleContext, llndkIncludeDirs, llndkSystemIncludeDirs, sAbiDumpFiles android.Paths, fileName string, soFile android.Path) {
	library, ok := ctx.Module().(VersionedLinkableInterface)
	if !ok {
		ctx.ModuleErrorf("LinkSAbiDumpFiles called on non-VersionedLinkableInterface")
	}
	if library.ShouldCreateSourceAbiDump() {
		exportedIncludeDirs, exportedIncludeDirsDeps := library.ExportedIncludeDirsForAbiCheck(ctx)
		headerAbiChecker := library.GetHeaderAbiCheckerProperties()
		currSdkVersion := currRefAbiDumpSdkVersion(ctx)
		currVendorVersion := ctx.Config().VendorApiLevel()

		// Generate source dumps.
		implDump := transformDumpToLinkedDump(ctx,
			sAbiDumpFiles, soFile, fileName,
			exportedIncludeDirs, exportedIncludeDirsDeps,
			android.OptionalPathForModuleSrc(ctx, library.SymbolFileForAbiCheck(ctx)),
			headerAbiChecker.Exclude_symbol_versions,
			headerAbiChecker.Exclude_symbol_tags,
			[]string{} /* includeSymbolTags */, currSdkVersion, requiresGlobalIncludes(ctx))

		var llndkDump, apexVariantDump android.Path
		tags := classifySourceAbiDump(library)
		optInTags := []lsdumpTag{}
		lsDumps := TaggedLsDumpsInfo{}
		for _, tag := range tags {
			if tag == llndkLsdumpTag && currVendorVersion != "" {
				if llndkDump == nil {
					sdkVersion, err := android.GetSdkVersionForVendorApiLevel(currVendorVersion)
					if err != nil {
						ctx.ModuleErrorf("Cannot create %s llndk dump: %s", fileName, err)
						return
					}
					// TODO(b/323447559): Evaluate if replacing sAbiDumpFiles with implDump is faster
					llndkDump = LinkLlndkSAbiDumpFiles(ctx,
						llndkIncludeDirs, llndkSystemIncludeDirs,
						sAbiDumpFiles, soFile, fileName,
						headerAbiChecker.Exclude_symbol_versions,
						headerAbiChecker.Exclude_symbol_tags,
						NativeClampedApiLevel(ctx, sdkVersion).String())
				}
				lsDumps = append(lsDumps, taggedLsDump{tag, llndkDump})
			} else if tag == apexLsdumpTag {
				if apexVariantDump == nil {

					apexVariantDump = linkApexSAbiDumpFiles(ctx, library,
						sAbiDumpFiles, soFile, fileName,
						headerAbiChecker.Exclude_symbol_versions,
						headerAbiChecker.Exclude_symbol_tags,
						currSdkVersion)
				}
				lsDumps = append(lsDumps, taggedLsDump{tag, apexVariantDump})
			} else {
				if tag.dirName() == "" {
					optInTags = append(optInTags, tag)
				}
				lsDumps = append(lsDumps, taggedLsDump{tag, implDump})
			}
		}
		android.SetProvider(ctx, TaggedLsDumpsInfoProvider, lsDumps)

		// Diff source dumps and reference dumps.
		for _, tag := range tags {
			dumpDirName := tag.dirName()
			if dumpDirName == "" {
				continue
			}
			dumpDir := filepath.Join("prebuilts", "abi-dumps", dumpDirName)
			isLlndk := (tag == llndkLsdumpTag)
			isApex := (tag == apexLsdumpTag)
			binderBitness := ctx.DeviceConfig().BinderBitness()
			nameExt := ""
			if isLlndk {
				nameExt = "llndk"
			} else if isApex {
				nameExt = "apex"
			}
			// Check against the previous version.
			var prevVersion, currVersion string
			sourceDump := implDump
			// If this release config does not define VendorApiLevel, fall back to the old policy.
			if isLlndk && currVendorVersion != "" {
				prevVersion = ctx.Config().PrevVendorApiLevel()
				currVersion = currVendorVersion
				// LLNDK dumps are generated by different rules after trunk stable.
				if android.IsTrunkStableVendorApiLevel(prevVersion) {
					sourceDump = llndkDump
				}
			} else {
				prevVersionInt, currVersionInt := crossVersionAbiDiffSdkVersions(ctx, dumpDir)
				prevVersion = strconv.Itoa(prevVersionInt)
				currVersion = strconv.Itoa(currVersionInt)
				// APEX dumps are generated by different rules after trunk stable.
				if isApex && prevVersionInt > 34 {
					sourceDump = apexVariantDump
				}
			}
			prevDumpDir := filepath.Join(dumpDir, prevVersion, binderBitness)
			prevDumpFile := getRefAbiDumpFile(ctx, prevDumpDir, fileName)
			if prevDumpFile.Valid() {
				crossVersionAbiDiff(ctx, sourceDump, prevDumpFile.Path(),
					fileName, nameExt+prevVersion, isLlndk, currVersion, prevDumpDir)
			}
			// Check against the current version.
			sourceDump = implDump
			if isLlndk && currVendorVersion != "" {
				currVersion = currVendorVersion
				if android.IsTrunkStableVendorApiLevel(currVersion) {
					sourceDump = llndkDump
				}
			} else {
				currVersion = currSdkVersion
				if isApex && (!ctx.Config().PlatformSdkFinal() ||
					ctx.Config().PlatformSdkVersion().FinalInt() > 34) {
					sourceDump = apexVariantDump
				}
			}
			currDumpDir := filepath.Join(dumpDir, currVersion, binderBitness)
			currDumpFile := getRefAbiDumpFile(ctx, currDumpDir, fileName)
			if currDumpFile.Valid() {
				sameVersionAbiDiff(ctx, sourceDump, currDumpFile.Path(),
					fileName, nameExt, isLlndk, string(tag))
			}
		}

		// Assert that a module is tagged with at most one of platformLsdumpTag, productLsdumpTag, or vendorLsdumpTag.
		if len(headerAbiChecker.Ref_dump_dirs) > 0 && len(optInTags) != 1 {
			ctx.ModuleErrorf("Expect exactly one opt-in lsdump tag when ref_dump_dirs are specified: %s", optInTags)
			return
		}
		// Ensure that a module tagged with only platformLsdumpTag has ref_dump_dirs.
		// Android.bp in vendor projects should be cleaned up before this is enforced for vendorLsdumpTag and productLsdumpTag.
		if len(headerAbiChecker.Ref_dump_dirs) == 0 && len(tags) == 1 && tags[0] == platformLsdumpTag {
			ctx.ModuleErrorf("header_abi_checker is explicitly enabled, but no ref_dump_dirs are specified.")
			return
		}
		// Check against the opt-in reference dumps.
		for i, optInDumpDir := range headerAbiChecker.Ref_dump_dirs {
			optInDumpDirPath := android.PathForModuleSrc(ctx, optInDumpDir)
			// Ref_dump_dirs are not versioned.
			// They do not contain subdir for binder bitness because 64-bit binder has been mandatory.
			optInDumpFile := getRefAbiDumpFile(ctx, optInDumpDirPath.String(), fileName)
			if !optInDumpFile.Valid() {
				continue
			}
			optInAbiDiff(ctx,
				implDump, optInDumpFile.Path(),
				fileName, "opt"+strconv.Itoa(i), optInDumpDirPath.String(), string(optInTags[0]))
		}
	}
}

// link registers actions to link this library, and sets various fields
// on this library to reflect information that should be exported up the build
// tree (for example, exported flags and include paths).
func (library *libraryDecorator) link(ctx ModuleContext,
	flags Flags, deps PathDeps, objs Objects) android.Path {

	if ctx.IsLlndk() {
		// override the module's export_include_dirs with llndk.override_export_include_dirs
		// if it is set.
		if override := library.Properties.Llndk.Override_export_include_dirs; override != nil {
			library.flagExporter.Properties.Export_include_dirs = proptools.NewConfigurable[[]string](
				nil,
				[]proptools.ConfigurableCase[[]string]{
					proptools.NewConfigurableCase[[]string](nil, &override),
				},
			)
		}

		if Bool(library.Properties.Llndk.Export_headers_as_system) {
			library.flagExporter.Properties.Export_system_include_dirs = append(
				library.flagExporter.Properties.Export_system_include_dirs,
				library.flagExporter.Properties.Export_include_dirs.GetOrDefault(ctx, nil)...)
			library.flagExporter.Properties.Export_include_dirs = proptools.NewConfigurable[[]string](nil, nil)
		}
	}

	if ctx.IsVendorPublicLibrary() {
		// override the module's export_include_dirs with vendor_public_library.override_export_include_dirs
		// if it is set.
		if override := library.Properties.Vendor_public_library.Override_export_include_dirs; override != nil {
			library.flagExporter.Properties.Export_include_dirs = proptools.NewConfigurable[[]string](
				nil,
				[]proptools.ConfigurableCase[[]string]{
					proptools.NewConfigurableCase[[]string](nil, &override),
				},
			)
		}
	}

	// Linking this library consists of linking `deps.Objs` (.o files in dependencies
	// of this library), together with `objs` (.o files created by compiling this
	// library).
	objs = deps.Objs.Copy().Append(objs)
	var out android.Path
	if library.static() || library.header() {
		out = library.linkStatic(ctx, flags, deps, objs)
	} else {
		out = library.linkShared(ctx, flags, deps, objs)
		// Build .a for bundle to whole-archive
		if library.bundleStatic() {
			library.linkStatic(ctx, flags, deps, objs)
		}
	}

	// Export include paths and flags to be propagated up the tree.
	library.exportIncludes(ctx)
	library.exportExtraFlags(ctx)
	library.reexportDirs(deps.ReexportedDirs...)
	library.reexportSystemDirs(deps.ReexportedSystemDirs...)
	library.reexportFlags(deps.ReexportedFlags...)
	library.reexportDeps(deps.ReexportedDeps...)
	library.addExportedGeneratedHeaders(deps.ReexportedGeneratedHeaders...)

	for _, lfiDep := range ctx.GetDirectDepsProxyWithTag(LFIDepTag) {
		lfiInfo, ok := android.OtherModuleProvider(ctx, lfiDep, lfiInfoProvider)
		if !ok {
			ctx.ModuleErrorf("Expected lfi dep %s(%s) to provide lfi info", ctx.OtherModuleName(lfiDep), ctx.OtherModuleSubDir(lfiDep))
			continue
		}
		if lfiInfo.includeDir != nil {
			library.reexportDirs(lfiInfo.includeDir)
			library.reexportDeps(lfiInfo.header)
		}
	}

	if (library.static() || library.bundleStatic()) && len(deps.ReexportedRustRlibDeps) > 0 {
		library.reexportRustStaticDeps(deps.ReexportedRustRlibDeps...)
	}

	// Optionally export aidl headers.
	if Bool(library.Properties.Aidl.Export_aidl_headers) {
		if library.baseCompiler.hasAidl(ctx, deps) {
			if library.baseCompiler.hasSrcExt(ctx, ".aidl") {
				dir := android.PathForModuleGen(ctx, "aidl")
				library.reexportDirs(dir)
			}
			if len(deps.AidlLibraryInfos) > 0 {
				dir := android.PathForModuleGen(ctx, "aidl_library")
				library.reexportDirs(dir)
			}

			library.reexportDeps(library.baseCompiler.aidlOrderOnlyDeps...)
			library.addExportedGeneratedHeaders(library.baseCompiler.aidlHeaders...)
		}
	}

	// Optionally export proto headers.
	if Bool(library.Properties.Proto.Export_proto_headers) {
		if library.baseCompiler.hasSrcExt(ctx, ".proto") {
			var includes android.Paths
			if flags.proto.CanonicalPathFromRoot {
				includes = append(includes, flags.proto.SubDir)
			}
			includes = append(includes, flags.proto.Dir)
			library.reexportDirs(includes...)

			library.reexportDeps(library.baseCompiler.protoOrderOnlyDeps...)
			library.addExportedGeneratedHeaders(library.baseCompiler.protoHeaders...)
		}
	}

	// If the library is sysprop_library, expose either public or internal header selectively.
	if library.baseCompiler.hasSrcExt(ctx, ".sysprop") {
		dir := android.PathForModuleGen(ctx, "sysprop", "include")
		if library.Properties.Sysprop.Platform != nil {
			isOwnerPlatform := Bool(library.Properties.Sysprop.Platform)

			// If the owner is different from the user, expose public header. That is,
			// 1) if the user is product (as owner can only be platform / vendor)
			// 2) if the owner is platform and the client is vendor
			// We don't care Platform -> Vendor dependency as it's already forbidden.
			if ctx.Device() && (ctx.ProductSpecific() || (isOwnerPlatform && ctx.inVendor())) {
				dir = android.PathForModuleGen(ctx, "sysprop/public", "include")
			}
		}

		// Make sure to only export headers which are within the include directory.
		_, headers := android.FilterPathListPredicate(library.baseCompiler.syspropHeaders, func(path android.Path) bool {
			_, isRel := android.MaybeRel(ctx, dir.String(), path.String())
			return isRel
		})

		// Add sysprop-related directories to the exported directories of this library.
		library.reexportDirs(dir)
		library.reexportDeps(library.baseCompiler.syspropOrderOnlyDeps...)
		library.addExportedGeneratedHeaders(headers...)
	}

	// Add stub-related flags if this library is a stub library.
	library.exportVersioningMacroIfNeeded(ctx)

	// Propagate a Provider containing information about exported flags, deps, and include paths.
	if !library.skipFlagExporter {
		library.flagExporter.setProvider(ctx)
	}

	return out
}

func (library *libraryDecorator) exportVersioningMacroIfNeeded(ctx android.BaseModuleContext) {
	if library.BuildStubs() && library.StubsVersion() != "" && !library.skipAPIDefine {
		name := versioningMacroName(ctx.Module().(*Module).ImplementationModuleName(ctx))
		apiLevel, err := android.ApiLevelFromUser(ctx, library.StubsVersion())
		if err != nil {
			ctx.ModuleErrorf("Can't export version macro: %s", err.Error())
		}
		library.reexportFlags("-D" + name + "=" + strconv.Itoa(apiLevel.FinalOrPreviewInt()))
	}
}

// buildStatic returns true if this library should be built as a static library.
func (library *libraryDecorator) buildStatic() bool {
	return library.MutatedProperties.BuildStatic &&
		BoolDefault(library.StaticProperties.Static.Enabled, true)
}

// buildShared returns true if this library should be built as a shared library.
func (library *libraryDecorator) buildShared() bool {
	return library.MutatedProperties.BuildShared &&
		BoolDefault(library.SharedProperties.Shared.Enabled, true)
}

func (library *libraryDecorator) objs() Objects {
	return library.objects
}

func (library *libraryDecorator) reuseObjs() Objects {
	return library.reuseObjects
}

func (library *libraryDecorator) toc() android.OptionalPath {
	return library.tocFile
}

func (library *libraryDecorator) installSymlinkToRuntimeApex(ctx ModuleContext, file android.Path) {
	dir := library.baseInstaller.installDir(ctx)
	dirOnDevice := android.InstallPathToOnDevicePath(ctx, dir)
	// libc_hwasan has relative_install_dir set, which would mess up the dir.Base() logic.
	// hardcode here because it's the only target, if we have other targets that use this
	// we can generalise this.
	var target string
	if ctx.baseModuleName() == "libc_hwasan" {
		target = "/" + filepath.Join("apex", "com.android.runtime", "lib64", "bionic", "hwasan", file.Base())
	} else {
		base := dir.Base()
		target = "/" + filepath.Join("apex", "com.android.runtime", base, "bionic", file.Base())
	}
	ctx.InstallAbsoluteSymlink(dir, file.Base(), target)
	library.postInstallCmds = append(library.postInstallCmds, makeSymlinkCmd(dirOnDevice, file.Base(), target))
}

func (library *libraryDecorator) install(ctx ModuleContext, file android.Path) {
	if library.shared() {
		translatedArch := ctx.Target().NativeBridge == android.NativeBridgeEnabled
		if library.HasStubsVariants() && !ctx.Host() && !ctx.isSdkVariant() &&
			InstallToBootstrap(ctx.baseModuleName(), ctx.Config()) && !library.BuildStubs() &&
			!translatedArch && !ctx.inRamdisk() && !ctx.inVendorRamdisk() &&
			!ctx.inOtaRecoveryRamdisk() && !ctx.inRecovery() {
			// Bionic libraries (e.g. libc.so) is installed to the bootstrap subdirectory.
			// The original path becomes a symlink to the corresponding file in the
			// runtime APEX.
			if ctx.Device() {
				library.installSymlinkToRuntimeApex(ctx, file)
			}
			library.baseInstaller.subDir = "bootstrap"
		}

		library.baseInstaller.install(ctx, file)
	}

	if Bool(library.Properties.Static_ndk_lib) && library.static() &&
		!ctx.InVendorOrProduct() && !ctx.inRamdisk() && !ctx.inVendorRamdisk() &&
		!ctx.inOtaRecoveryRamdisk() && !ctx.inRecovery() && ctx.Device() &&
		library.baseLinker.sanitize.isUnsanitizedVariant() &&
		CtxIsForPlatform(ctx) && !ctx.isPreventInstall() {
		installPath := getUnversionedLibraryInstallPath(ctx).Join(ctx, file.Base())

		ctx.Build(pctx, android.BuildParams{
			Rule:        android.CpRule,
			Description: "install " + installPath.Base(),
			Output:      installPath,
			Input:       file,
		})

		library.ndkSysrootPath = installPath
	}
}

func (library *libraryDecorator) everInstallable() bool {
	// Only shared and static libraries are installed. Header libraries (which are
	// neither static or shared) are not installed.
	return library.shared() || library.static()
}

// static returns true if this library is for a "static" variant.
func (library *libraryDecorator) static() bool {
	return library.MutatedProperties.VariantIsStatic
}

// staticLibrary returns true if this library is for a "static"" variant.
func (library *libraryDecorator) staticLibrary() bool {
	return library.static()
}

// shared returns true if this library is for a "shared" variant.
func (library *libraryDecorator) shared() bool {
	return library.MutatedProperties.VariantIsShared
}

// header returns true if this library is for a header-only variant.
func (library *libraryDecorator) header() bool {
	// Neither "static" nor "shared" implies this library is header-only.
	return !library.static() && !library.shared()
}

// setStatic marks the library variant as "static".
func (library *libraryDecorator) setStatic() {
	library.MutatedProperties.VariantIsStatic = true
	library.MutatedProperties.VariantIsShared = false
}

// setShared marks the library variant as "shared".
func (library *libraryDecorator) setShared() {
	library.MutatedProperties.VariantIsStatic = false
	library.MutatedProperties.VariantIsShared = true
}

// BuildOnlyStatic disables building this library as a shared library.
func (library *libraryDecorator) BuildOnlyStatic() {
	library.MutatedProperties.BuildShared = false
}

// BuildOnlyShared disables building this library as a static library.
func (library *libraryDecorator) BuildOnlyShared() {
	library.MutatedProperties.BuildStatic = false
}

// HeaderOnly disables building this library as a shared or static library;
// the library only exists to propagate header file dependencies up the build graph.
func (library *libraryDecorator) HeaderOnly() {
	library.MutatedProperties.BuildShared = false
	library.MutatedProperties.BuildStatic = false
}

// HasLLNDKStubs returns true if this cc_library module has a variant that will build LLNDK stubs.
func (library *libraryDecorator) HasLLNDKStubs() bool {
	return String(library.Properties.Llndk.Symbol_file) != ""
}

// hasLLNDKStubs returns true if this cc_library module has a variant that will build LLNDK stubs.
func (library *libraryDecorator) HasLLNDKHeaders() bool {
	return Bool(library.Properties.Llndk.Llndk_headers)
}

// IsLLNDKMovedToApex returns true if this cc_library module sets the llndk.moved_to_apex property.
func (library *libraryDecorator) IsLLNDKMovedToApex() bool {
	return Bool(library.Properties.Llndk.Moved_to_apex)
}

// HasVendorPublicLibrary returns true if this cc_library module has a variant that will build
// vendor public library stubs.
func (library *libraryDecorator) HasVendorPublicLibrary() bool {
	return String(library.Properties.Vendor_public_library.Symbol_file) != ""
}

func (library *libraryDecorator) ImplementationModuleName(name string) string {
	return name
}

func (library *libraryDecorator) BuildStubs() bool {
	return library.MutatedProperties.BuildStubs
}

func (library *libraryDecorator) symbolFileForAbiCheck(ctx ModuleContext) *string {
	if props := library.getHeaderAbiCheckerProperties(ctx.Module().(*Module)); props.Symbol_file != nil {
		return props.Symbol_file
	}
	if library.HasStubsVariants() && library.Properties.Stubs.Symbol_file != nil {
		return library.Properties.Stubs.Symbol_file
	}
	// TODO(b/309880485): Distinguish platform, NDK, LLNDK, and APEX version scripts.
	if library.baseLinker.Properties.Version_script != nil {
		return library.baseLinker.Properties.Version_script
	}
	return nil
}

func (library *libraryDecorator) HasStubsVariants() bool {
	// Just having stubs.symbol_file is enough to create a stub variant. In that case
	// the stub for the future API level is created.
	return library.Properties.Stubs.Symbol_file != nil ||
		len(library.Properties.Stubs.Versions) > 0
}

func (library *libraryDecorator) IsStubsImplementationRequired() bool {
	return BoolDefault(library.Properties.Stubs.Implementation_installable, true)
}

func (library *libraryDecorator) StubsVersions(ctx VersionedInterfaceContext) []string {
	if !library.HasStubsVariants() {
		return nil
	}

	if library.HasLLNDKStubs() && ctx.Module().(*Module).InVendorOrProduct() {
		// LLNDK libraries only need a single stubs variant (""), which is
		// added automatically in createVersionVariations().
		return nil
	}

	// Future API level is implicitly added if there isn't
	versions := AddCurrentVersionIfNotPresent(library.Properties.Stubs.Versions)
	NormalizeVersions(ctx, versions)
	return versions
}

func AddCurrentVersionIfNotPresent(vers []string) []string {
	if inList(android.FutureApiLevel.String(), vers) {
		return vers
	}
	// In some cases, people use the raw value "10000" in the versions property.
	// We shouldn't add the future API level in that case, otherwise there will
	// be two identical versions.
	if inList(strconv.Itoa(android.FutureApiLevel.FinalOrFutureInt()), vers) {
		return vers
	}
	return append(vers, android.FutureApiLevel.String())
}

func (library *libraryDecorator) SetStubsVersion(version string) {
	library.MutatedProperties.StubsVersion = version
}

func (library *libraryDecorator) StubsVersion() string {
	return library.MutatedProperties.StubsVersion
}

func (library *libraryDecorator) SetBuildStubs(isLatest bool) {
	library.MutatedProperties.BuildStubs = true
	library.MutatedProperties.IsLatestVersion = isLatest
}

func (library *libraryDecorator) SetAllStubsVersions(versions []string) {
	library.MutatedProperties.AllStubsVersions = versions
}

func (library *libraryDecorator) AllStubsVersions() []string {
	return library.MutatedProperties.AllStubsVersions
}

func (library *libraryDecorator) isLatestStubVersion() bool {
	return library.MutatedProperties.IsLatestVersion
}

func (library *libraryDecorator) apexAvailable() []string {
	var list []string
	if library.static() {
		list = library.StaticProperties.Static.Apex_available
	} else if library.shared() {
		list = library.SharedProperties.Shared.Apex_available
	}

	return list
}

func (library *libraryDecorator) installable() *bool {
	if library.static() {
		return library.StaticProperties.Static.Installable
	} else if library.shared() {
		return library.SharedProperties.Shared.Installable
	}
	return nil
}

func (library *libraryDecorator) makeUninstallable(mod *Module) {
	if library.static() && library.buildStatic() && !library.BuildStubs() {
		// If we're asked to make a static library uninstallable we don't do
		// anything since AndroidMkEntries always sets LOCAL_UNINSTALLABLE_MODULE
		// for these entries. This is done to still get the make targets for NOTICE
		// files from notice_files.mk, which other libraries might depend on.
		return
	}
	mod.ModuleBase.MakeUninstallable()
}

func (library *libraryDecorator) getPartition() string {
	return library.path.Partition()
}

func (library *libraryDecorator) GetAPIListCoverageXMLPath() android.ModuleOutPath {
	return library.apiListCoverageXmlPath
}

func (library *libraryDecorator) setAPIListCoverageXMLPath(xml android.ModuleOutPath) {
	library.apiListCoverageXmlPath = xml
}

func (library *libraryDecorator) overriddenModules() []string {
	return library.Properties.Overrides
}

func (library *libraryDecorator) defaultDistFiles() []android.Path {
	if library.defaultDistFile == nil {
		return nil
	}
	return []android.Path{library.defaultDistFile}
}

var _ overridable = (*libraryDecorator)(nil)

var versioningMacroNamesListKey = android.NewOnceKey("versioningMacroNamesList")

// versioningMacroNamesList returns a singleton map, where keys are "version macro names",
// and values are the module name responsible for registering the version macro name.
//
// Version macros are used when building against stubs, to provide version information about
// the stub. Only stub libraries should have an entry in this list.
//
// For example, when building against libFoo#ver, __LIBFOO_API__ macro is set to ver so
// that headers from libFoo can be conditionally compiled (this may hide APIs
// that are not available for the version).
//
// This map is used to ensure that there aren't conflicts between these version macro names.
func versioningMacroNamesList(config android.Config) *map[string]string {
	return config.Once(versioningMacroNamesListKey, func() interface{} {
		m := make(map[string]string)
		return &m
	}).(*map[string]string)
}

// alphanumeric and _ characters are preserved.
// other characters are all converted to _
var charsNotForMacro = regexp.MustCompile("[^a-zA-Z0-9_]+")

// versioningMacroName returns the canonical version macro name for the given module.
func versioningMacroName(moduleName string) string {
	macroName := charsNotForMacro.ReplaceAllString(moduleName, "_")
	macroName = strings.ToUpper(macroName)
	return "__" + macroName + "_API__"
}

// NewLibrary builds and returns a new Module corresponding to a C++ library.
// Individual module implementations which comprise a C++ library (or something like
// a C++ library) should call this function, set some fields on the result, and
// then call the Init function.
func NewLibrary(hod android.HostOrDeviceSupported) (*Module, *libraryDecorator) {
	module := newModule(hod, android.MultilibBoth)

	library := &libraryDecorator{
		MutatedProperties: LibraryMutatedProperties{
			BuildShared: true,
			BuildStatic: true,
		},
		baseCompiler:  NewBaseCompiler(),
		baseLinker:    NewBaseLinker(module.sanitize),
		baseInstaller: NewBaseInstaller("lib", "lib64", InstallInSystem),
		sabi:          module.sabi,
	}

	module.compiler = library
	module.linker = library
	module.installer = library
	module.library = library

	return module, library
}

// connects a shared library to a static library in order to reuse its .o files to avoid
// compiling source files twice.
func reuseStaticLibrary(ctx android.BottomUpMutatorContext, shared *Module) {
	if sharedCompiler, ok := shared.compiler.(*libraryDecorator); ok {

		// Check libraries in addition to cflags, since libraries may be exporting different
		// include directories.
		if len(sharedCompiler.StaticProperties.Static.Cflags.GetOrDefault(ctx, nil)) == 0 &&
			len(sharedCompiler.SharedProperties.Shared.Cflags.GetOrDefault(ctx, nil)) == 0 &&
			len(sharedCompiler.StaticProperties.Static.Whole_static_libs.GetOrDefault(ctx, nil)) == 0 &&
			len(sharedCompiler.SharedProperties.Shared.Whole_static_libs.GetOrDefault(ctx, nil)) == 0 &&
			len(sharedCompiler.StaticProperties.Static.Static_libs.GetOrDefault(ctx, nil)) == 0 &&
			len(sharedCompiler.SharedProperties.Shared.Static_libs.GetOrDefault(ctx, nil)) == 0 &&
			len(sharedCompiler.StaticProperties.Static.Shared_libs.GetOrDefault(ctx, nil)) == 0 &&
			len(sharedCompiler.SharedProperties.Shared.Shared_libs.GetOrDefault(ctx, nil)) == 0 &&
			// Compare System_shared_libs properties with nil because empty lists are
			// semantically significant for them.
			sharedCompiler.StaticProperties.Static.System_shared_libs == nil &&
			sharedCompiler.SharedProperties.Shared.System_shared_libs == nil {

			ctx.AddVariationDependencies([]blueprint.Variation{{"link", "static"}}, reuseObjTag, ctx.ModuleName())
		}

		// This dep is just to reference static variant from shared variant
		ctx.AddVariationDependencies([]blueprint.Variation{{"link", "static"}}, staticVariantTag, ctx.ModuleName())
	}
}

// linkageTransitionMutator adds "static" or "shared" variants for modules depending
// on whether the module can be built as a static library or a shared library.
type linkageTransitionMutator struct{}

func (linkageTransitionMutator) split(ctx android.BaseModuleContext) []string {
	ccPrebuilt := false
	if m, ok := ctx.Module().(*Module); ok && m.linker != nil {
		_, ccPrebuilt = m.linker.(prebuiltLibraryInterface)
	}
	if ccPrebuilt {
		library := ctx.Module().(*Module).linker.(prebuiltLibraryInterface)

		// Differentiate between header only and building an actual static/shared library
		buildStatic := library.buildStatic()
		buildShared := library.buildShared()
		if buildStatic && buildShared {
			return []string{"static", "shared"}
		} else if buildStatic {
			return []string{"static"}
		} else if buildShared {
			return []string{"shared"}
		} else {
			// Header only
		}
	} else if library, ok := ctx.Module().(LinkableInterface); ok && (library.CcLibraryInterface()) {
		// Non-cc.Modules may need an empty variant for their mutators.
		variations := []string{}
		if library.NonCcVariants() {
			variations = append(variations, "")
		}
		isLLNDK := false
		if m, ok := ctx.Module().(*Module); ok {
			isLLNDK = m.IsLlndk()
		}
		buildStatic := library.BuildStaticVariant() && !isLLNDK
		buildShared := library.BuildSharedVariant()
		if buildStatic && buildShared {
			variations = append([]string{"static", "shared"}, variations...)
			return variations
		} else if buildStatic {
			variations = append([]string{"static"}, variations...)
		} else if buildShared {
			variations = append([]string{"shared"}, variations...)
		}

		if len(variations) > 0 {
			return variations
		}
	}
	return []string{""}
}

func (l linkageTransitionMutator) splitAll(ctx android.BaseModuleContext) bool {
	if _, isLinkable := ctx.Module().(LinkableInterface); !isLinkable {
		return true
	}
	if c, ok := ctx.Module().(*Module); ok && c.HasStubsVariants() {
		return true
	}
	// Soong benchmark builds
	if ctx.Config().IsEnvTrue("SOONG_SPLIT_OPT_IN_VARIANTS_ON_DEMAND") {
		return false
	}
	// Otherwise use build flags
	return !ctx.Config().GetBuildFlagBool("RELEASE_SOONG_LINK_VARIANT_ON_DEMAND")
}

func (l linkageTransitionMutator) Split(ctx android.BaseModuleContext) []string {
	allSplits := l.split(ctx)
	if !l.splitAll(ctx) {
		return allSplits[0:1]
	} else {
		return allSplits
	}
	return nil
}

func (l linkageTransitionMutator) SplitOnDemand(ctx android.BaseModuleContext) []string {
	allSplits := l.split(ctx)
	if len(allSplits) <= 1 || l.splitAll(ctx) {
		return nil
	} else {
		return allSplits[1:]
	}
}

func (linkageTransitionMutator) OutgoingTransition(ctx android.OutgoingTransitionContext, sourceVariation string) string {
	if ctx.DepTag() == android.PrebuiltDepTag {
		return sourceVariation
	}
	return ""
}

func (linkageTransitionMutator) IncomingTransition(ctx android.IncomingTransitionContext, incomingVariation string) string {
	ccPrebuilt := false
	if m, ok := ctx.Module().(*Module); ok && m.linker != nil {
		_, ccPrebuilt = m.linker.(prebuiltLibraryInterface)
	}
	if ccPrebuilt {
		if incomingVariation != "" {
			return incomingVariation
		}
		library := ctx.Module().(*Module).linker.(prebuiltLibraryInterface)
		if library.buildShared() {
			return "shared"
		} else if library.buildStatic() {
			return "static"
		}
		return ""
	} else if library, ok := ctx.Module().(LinkableInterface); ok && library.CcLibraryInterface() {
		isLLNDK := false
		isLLNDK = library.IsLlndk()
		buildStatic := library.BuildStaticVariant() && !isLLNDK
		buildShared := library.BuildSharedVariant()
		if library.BuildRlibVariant() && !buildStatic && (incomingVariation == "static" || incomingVariation == "") {
			// Rust modules do not build static libs, but rlibs are used as if they
			// were via `static_libs`. Thus we need to alias the BuildRlibVariant
			// to "static" for Rust FFI libraries.
			return ""
		}
		if incomingVariation != "" {
			return incomingVariation
		}
		if buildShared {
			return "shared"
		} else if buildStatic {
			return "static"
		}
		return ""
	}
	return ""
}

func (linkageTransitionMutator) Mutate(ctx android.BottomUpMutatorContext, variation string) {
	ccPrebuilt := false
	if m, ok := ctx.Module().(*Module); ok && m.linker != nil {
		_, ccPrebuilt = m.linker.(prebuiltLibraryInterface)
	}
	if ccPrebuilt {
		library := ctx.Module().(*Module).linker.(prebuiltLibraryInterface)
		if variation == "static" {
			library.setStatic()
			if !library.buildStatic() {
				library.disablePrebuilt()
				ctx.Module().(*Module).Prebuilt().SetUsePrebuilt(false)
			}
		} else if variation == "shared" {
			library.setShared()
			if !library.buildShared() {
				library.disablePrebuilt()
				ctx.Module().(*Module).Prebuilt().SetUsePrebuilt(false)
			}
		}
	} else if library, ok := ctx.Module().(LinkableInterface); ok && library.CcLibraryInterface() {
		if variation == "static" {
			library.SetStatic()
		} else if variation == "shared" {
			library.SetShared()
			var isLLNDK bool
			if m, ok := ctx.Module().(*Module); ok {
				isLLNDK = m.IsLlndk()
			}
			buildStatic := library.BuildStaticVariant() && !isLLNDK
			buildShared := library.BuildSharedVariant()
			if buildStatic && buildShared {
				if _, ok := library.(*Module); ok {
					reuseStaticLibrary(ctx, library.(*Module))
				}
			}
		}
	}
}

// NormalizeVersions modifies `versions` in place, so that each raw version
// string becomes its normalized canonical form.
// Validates that the versions in `versions` are specified in least to greatest order.
func NormalizeVersions(ctx VersionedInterfaceContext, versions []string) {
	var previous android.ApiLevel
	for i, v := range versions {
		ver, err := android.ApiLevelFromUser(ctx, v)
		if err != nil {
			ctx.PropertyErrorf("versions", "%s", err.Error())
			return
		}
		if i > 0 && ver.LessThanOrEqualTo(previous) {
			ctx.PropertyErrorf("versions", "not sorted: %v", versions)
		}
		versions[i] = ver.String()
		previous = ver
	}
}

func perApiVersionVariations(mctx android.BaseModuleContext, minSdkVersion string) []string {
	from, err := NativeApiLevelFromUser(mctx, minSdkVersion)
	if err != nil {
		mctx.PropertyErrorf("min_sdk_version", err.Error())
		return []string{""}
	}

	return ndkLibraryVersions(mctx, from)
}

func canBeOrLinkAgainstVersionVariants(module interface {
	Host() bool
	InRamdisk() bool
	InVendorRamdisk() bool
	InOtaRecoveryRamdisk() bool
}) bool {
	return !module.Host() && !module.InRamdisk() && !module.InVendorRamdisk() && !module.InOtaRecoveryRamdisk()
}

func canBeVersionVariant(module interface {
	Host() bool
	InRamdisk() bool
	InVendorRamdisk() bool
	InOtaRecoveryRamdisk() bool
	CcLibraryInterface() bool
	Shared() bool
}) bool {
	return canBeOrLinkAgainstVersionVariants(module) &&
		module.CcLibraryInterface() && module.Shared()
}

func ModuleVersionedInterface(module blueprint.Module) VersionedInterface {
	if m, ok := module.(VersionedLinkableInterface); ok {
		return m.VersionedInterface()
	}
	return nil
}

// setStubsVersions normalizes the versions in the Stubs.Versions property into MutatedProperties.AllStubsVersions.
func setStubsVersions(mctx android.BaseModuleContext, module VersionedLinkableInterface) {
	if !module.BuildSharedVariant() || !canBeVersionVariant(module) {
		return
	}
	versions := module.VersionedInterface().StubsVersions(mctx)
	if mctx.Failed() {
		return
	}
	// Set the versions on the pre-mutated module so they can be read by any llndk modules that
	// depend on the implementation library and haven't been mutated yet.
	module.VersionedInterface().SetAllStubsVersions(versions)
}

// versionTransitionMutator splits a module into the mandatory non-stubs variant
// (which is unnamed) and zero or more stubs variants.
type versionTransitionMutator struct{}

func (v versionTransitionMutator) split(ctx android.BaseModuleContext) []string {
	if ctx.Os() != android.Android || ctx.Target().LFI {
		return []string{""}
	}
	if m, ok := ctx.Module().(VersionedLinkableInterface); ok {
		if m.CcLibraryInterface() && canBeVersionVariant(m) {
			setStubsVersions(ctx, m)
			if v.splitAll(ctx) {
				// The empty impl variant appears last to support inter-variant deps.
				return append(slices.Clone(m.VersionedInterface().AllStubsVersions()), "")
			} else {
				// The empty impl variant is the primary variant.
				// The version variants will be created on demand.
				return append([]string{""}, slices.Clone(m.VersionedInterface().AllStubsVersions())...)
			}
		} else if m.SplitPerApiLevel() && m.IsSdkVariant() {
			return perApiVersionVariations(ctx, m.MinSdkVersion(ctx))
		}
	}

	return []string{""}
}

func (v versionTransitionMutator) splitAll(ctx android.BaseModuleContext) bool {
	if ctx.Module().SplitAllVariants() ||
		ctx.Config().AllowMissingDependencies() ||
		ctx.Config().KatiEnabled() ||
		ctx.Config().IsEnvTrue("SOONG_SPLIT_ALL_VARIANTS") ||
		ctx.Config().GetCheckbuild() {
		// blueprint's transition.go keeps the frontloaded variant creation when ctx.SplitAllVariants is true.
		// soong's android/transition.go also concatenates the SplitOnDemand values to Split values when
		// android.Module's split_all_variants is true.
		// (TODO: b/448182248): Dedupe this.
		return true
	}
	return !ctx.Config().GetBuildFlagBool("RELEASE_SOONG_VERSION_VARIANT_ON_DEMAND")
}

func (v versionTransitionMutator) Split(ctx android.BaseModuleContext) []string {
	allSplits := v.split(ctx)
	if !v.splitAll(ctx) {
		return allSplits[0:1]
	} else {
		return allSplits
	}
}

func (v versionTransitionMutator) SplitOnDemand(ctx android.BaseModuleContext) []string {
	allSplits := v.split(ctx)
	if len(allSplits) <= 1 || v.splitAll(ctx) {
		return nil
	} else {
		return allSplits[1:]
	}
}

func (versionTransitionMutator) OutgoingTransition(ctx android.OutgoingTransitionContext, sourceVariation string) string {
	if ctx.DepTag() == android.PrebuiltDepTag {
		return sourceVariation
	}
	return ""
}

func (versionTransitionMutator) IncomingTransition(ctx android.IncomingTransitionContext, incomingVariation string) string {
	if ctx.Os() != android.Android || ctx.Target().LFI {
		return ""
	}
	m, ok := ctx.Module().(VersionedLinkableInterface)
	if library := ModuleVersionedInterface(ctx.Module()); library != nil && canBeVersionVariant(m) {
		if incomingVariation == "latest" {
			latestVersion := ""
			versions := library.StubsVersions(ctx)
			if len(versions) > 0 {
				latestVersion = versions[len(versions)-1]
			}
			return latestVersion
		}
		return incomingVariation
	} else if ok && m.SplitPerApiLevel() && m.IsSdkVariant() {
		// If this module only has variants with versions and the incoming dependency doesn't specify which one
		// is needed then assume the latest version.
		if incomingVariation == "" {
			return android.FutureApiLevel.String()
		}
		return incomingVariation
	}

	return ""
}

func (versionTransitionMutator) Mutate(ctx android.BottomUpMutatorContext, variation string) {
	// Optimization: return early if this module can't be affected.
	if ctx.Os() != android.Android || ctx.Target().LFI {
		return
	}

	m, ok := ctx.Module().(VersionedLinkableInterface)
	if library := ModuleVersionedInterface(ctx.Module()); library != nil && canBeVersionVariant(m) {
		isLLNDK := m.IsLlndk()
		isVendorPublicLibrary := m.IsVendorPublicLibrary()

		if variation != "" || isLLNDK || isVendorPublicLibrary {
			// A stubs or LLNDK stubs variant.
			if sm, ok := ctx.Module().(PlatformSanitizeable); ok && sm.SanitizePropDefined() {
				sm.ForceDisableSanitizers()
			}
			m.SetStl("none")
			m.SetPreventInstall()
			allStubsVersions := m.VersionedInterface().AllStubsVersions()
			isLatest := len(allStubsVersions) > 0 && variation == allStubsVersions[len(allStubsVersions)-1]
			m.VersionedInterface().SetBuildStubs(isLatest)
		}
		if variation != "" {
			// A non-LLNDK stubs module is hidden from make
			m.VersionedInterface().SetStubsVersion(variation)
			m.SetHideFromMake()
		} else {
			// A non-LLNDK implementation module has a dependency to all stubs versions
			for _, version := range m.VersionedInterface().AllStubsVersions() {
				ctx.AddVariationDependencies(
					[]blueprint.Variation{
						{Mutator: "version", Variation: version},
						{Mutator: "link", Variation: "shared"}},
					StubImplDepTag, ctx.ModuleName())
			}
		}
	} else if ok && m.SplitPerApiLevel() && m.IsSdkVariant() {
		m.SetSdkVersion(StringPtr(variation))
		m.SetMinSdkVersion(variation)
	}
}

// maybeInjectBoringSSLHash adds a rule to run bssl_inject_hash on the output file if the module has the
// inject_bssl_hash or if any static library dependencies have inject_bssl_hash set.  It returns the output path
// that the linked output file should be written to.
// TODO(b/137267623): Remove this in favor of a cc_genrule when they support operating on shared libraries.
func maybeInjectBoringSSLHash(ctx android.ModuleContext, outputFile android.ModuleOutPath,
	inject *bool, fileName string) android.ModuleOutPath {
	// TODO(b/137267623): Remove this in favor of a cc_genrule when they support operating on shared libraries.
	injectBoringSSLHash := Bool(inject)
	ctx.VisitDirectDepsProxy(func(dep android.ModuleProxy) {
		if tag, ok := ctx.OtherModuleDependencyTag(dep).(libraryDependencyTag); ok && tag.static() {
			if ccInfo, ok := android.OtherModuleProvider(ctx, dep, CcInfoProvider); ok &&
				ccInfo.LinkerInfo != nil && ccInfo.LinkerInfo.LibraryDecoratorInfo != nil {
				if ccInfo.LinkerInfo.LibraryDecoratorInfo.InjectBsslHash {
					injectBoringSSLHash = true
				}
			}
		}
	})
	if injectBoringSSLHash {
		hashedOutputfile := outputFile
		outputFile = android.PathForModuleOut(ctx, "unhashed", fileName)

		rule := android.NewRuleBuilder(pctx, ctx)
		rule.Command().
			BuiltTool("bssl_inject_hash").
			FlagWithInput("-in-object ", outputFile).
			FlagWithOutput("-o ", hashedOutputfile)
		rule.Build("injectCryptoHash", "inject crypto hash")
	}

	return outputFile
}

func (library *libraryDecorator) bsslInjectEnabled(ctx android.BaseModuleContext) bool {
	return Bool(library.Properties.Inject_bssl_hash) && library.shared()
}
