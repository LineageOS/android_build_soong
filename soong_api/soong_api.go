// Copyright 2025 Google Inc. All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package soong_api

import (
	"android/soong/android"
	"android/soong/android/cipd"
	"android/soong/cc"
	"android/soong/filesystem"
	"android/soong/genrule"
	"android/soong/java"
	"android/soong/python"
	"android/soong/rust"
	"android/soong/testconfigs"
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/google/blueprint"
	"github.com/google/blueprint/proptools"
)

func init() {
	android.RegisterParallelSingletonType("soong_api_db", soongApiSingletonFactory)
}

// testCollectedRecords is a package-level variable used to capture the collected
// module records during unit tests, allowing verification of the collection logic
// in memory without performing slow file I/O on zip/db targets.
var testCollectedRecords []SoongApiModuleRecord

var (
	soongApiPctx = android.NewPackageContext("android/soong/android/soong_api")
	dbLoader     = soongApiPctx.HostTool("soong_api_db_loader")
	dbLoaderRule = soongApiPctx.AndroidStaticRule("build_soong_api_db", blueprint.RuleParams{
		Command2: blueprint.NewCommand(
			android.Rm, " -rf ${out} && ",
			dbLoader, " -i ${in} -o ${out}",
		),
		CommandDepsTools: []blueprint.HostTool{android.Dirname, android.Basename, android.Expr},
	})
)

// SoongApiModuleRecord represents a single entry in the Soong API database.
// The term "Record" is used to clarify that this is a data snapshot of a
// module's properties intended for database storage (soong_api.db),
// rather than a functional Soong module object.
type SoongApiModuleRecord struct {

	////////// Common Module Properties //////////

	// Identity
	Name     string `json:"name"`
	Type     string `json:"type"`
	BaseType string `json:"base_type,omitempty"`

	// Location
	Path      string `json:"path"`
	Namespace string `json:"namespace,omitempty"`

	// Target / Variation Info
	Os            string `json:"os,omitempty"`
	Arch          string `json:"arch,omitempty"`
	IsPrimaryArch bool   `json:"is_primary_arch"`
	Variant       string `json:"variant,omitempty"`

	// Status
	Disabled bool `json:"disabled,omitempty"`

	// The team (defined by the owner/vendor) who owns the module.
	Team string `json:"team,omitempty"`

	// Licenses declared on the module.
	Licenses []string `json:"licenses,omitempty"`

	// Artifacts
	InstallFiles []string `json:"install_files,omitempty"`
	BuiltFiles   []string `json:"built_files,omitempty"`

	// Test related
	TestOnly       bool `json:"test_only,omitempty"`
	TopLevelTarget bool `json:"top_level_target,omitempty"`

	////////// Module Type Specific Properties //////////

	// Module type: team
	TrendyTeamId string `json:"trendy_team_id,omitempty"`

	// Module type: package
	PackageDefaultApplicableLicenses []string `json:"package_default_applicable_licenses,omitempty"`

	// Module type: license
	LicenseKinds       []string `json:"license_kinds,omitempty"`
	LicenseText        []string `json:"license_text,omitempty"`
	LicensePackageName string   `json:"license_package_name,omitempty"`

	// Module type: license_kind
	LicenseKindConditions []string `json:"license_kind_conditions,omitempty"`
	LicenseKindUrl        string   `json:"license_kind_url,omitempty"`

	// Module type: cipd_package
	CipdVersion     string `json:"cipd_version,omitempty"`
	CipdPackageName string `json:"cipd_package_name,omitempty"`

	// Module type: android_device
	Maindevice         bool     `json:"main_device,omitempty"`
	SuperPartitionName string   `json:"super_partition_name,omitempty"`
	Filesystems        []string `json:"filesystems,omitempty"`

	// Module type: android_filesystem
	InstallPairs           []string `json:"install_pairs,omitempty"`
	PlatformGeneratedFiles []string `json:"platform_generated_files,omitempty"`

	// Module type: super_image
	SubFilesystems []string `json:"sub_filesystems,omitempty"`

	// Module type: bootimg
	Kernel string `json:"bootimg_kernel,omitempty"`
	Dtb    string `json:"bootimg_dtb,omitempty"`

	////////// Language Specific Properties //////////

	Language string `json:"language,omitempty"`

	// Java / CC / Rust
	Libs           []string `json:"libs,omitempty"`             // Java javalib / CC sharedLibs
	LibFiles       []string `json:"lib_files,omitempty"`        // Path to jars or .a
	StaticLibs     []string `json:"static_libs,omitempty"`      // Java staticlib / CC staticLibs
	StaticLibFiles []string `json:"static_lib_files,omitempty"` // Path to jars or .a

	// For CC / Rust
	WholeStaticLibs     []string `json:"whole_static_libs,omitempty"`
	WholeStaticLibFiles []string `json:"whole_static_lib_files,omitempty"`
	HeaderLibs          []string `json:"header_libs,omitempty"`

	// CRT
	CrtLibs     []string `json:"crt_libs,omitempty"`
	CrtLibFiles []string `json:"crt_lib_files,omitempty"`

	////////// Test Configuration Properties //////////

	// Test Configuration Properties (Flat & Generic)
	TestImports       []string                                 `json:"test_imports,omitempty"`
	TestFilePatterns  []string                                 `json:"test_file_patterns,omitempty"`
	TestWorkflows     []string                                 `json:"test_workflows,omitempty"`
	ExecutionPlan     *testconfigs.TestExecutionPlanInlinable  `json:"execution_plan,omitempty"`
	SchedulingPlan    *testconfigs.TestSchedulingPlanInlinable `json:"scheduling_plan,omitempty"`
	TestRelatedPlans  []string                                 `json:"test_related_plans,omitempty"`
	TestModules       []testconfigs.ModuleProperties           `json:"test_modules,omitempty"`
	TestArgs          []string                                 `json:"test_args,omitempty"`
	TestCodeUnderTest []string                                 `json:"test_code_under_test,omitempty"`

	// Java / CC / Rust / Python (Srcs and Module Deps)
	SrcFiles      []string `json:"src_files,omitempty"`
	SrcModuleDeps []string `json:"src_module_deps,omitempty"`

	CrateRoot string `json:"crate_root,omitempty"`

	// Java
	KotlinCommonSrcFiles []string `json:"kotlin_common_src_files,omitempty"`

	// Relational fields for overriding & overridden modules
	OverridesModule string `json:"overrides_module,omitempty"`
	OverriddenBy    string `json:"overridden_by,omitempty"`

	// Test ownership properties
	TestOwnership *TestOwnershipInfoRecord `json:"test_ownership,omitempty"`

	////////// Aconfig Properties //////////
	AconfigDeclarationPackage   string `json:"aconfig_declaration_package,omitempty"`
	AconfigDeclarationContainer string `json:"aconfig_declaration_container,omitempty"`
	AconfigDeclarations         string `json:"aconfig_declarations,omitempty"`
}

// ClassOwnerRecord represents a class-level test owner routing.
type ClassOwnerRecord struct {
	ClassPattern string `json:"class_pattern,omitempty"`
	Team         string `json:"team,omitempty"`
	ComponentId  int64  `json:"component_id,omitempty"`
}

// TestOwnershipInfoRecord represents the parsed metadata from a test_ownership module.
type TestOwnershipInfoRecord struct {
	TestModule  string             `json:"test_module,omitempty"`
	ComponentId int64              `json:"component_id,omitempty"`
	Team        string             `json:"team,omitempty"`
	ClassOwners []ClassOwnerRecord `json:"class_owners,omitempty"`
}

func soongApiSingletonFactory() android.Singleton {
	return &soongApiSingleton{}
}

type soongApiSingleton struct{}

func (c *soongApiSingleton) GenerateBuildActions(ctx android.SingletonContext) {
	var records []SoongApiModuleRecord

	ctx.VisitAllModuleProxies(func(m android.ModuleProxy) {
		commonInfo, ok := android.OtherModuleProvider(ctx, m, android.CommonModuleInfoProvider)

		if !ok {
			return
		}

		moduleType := ctx.ModuleType(m)
		moduleType = strings.TrimSuffix(moduleType, "__loadHookModule")
		moduleType = strings.TrimSuffix(moduleType, "__bottomUpMutatorModule")
		record := SoongApiModuleRecord{
			Name:          ctx.ModuleName(m),
			Type:          moduleType,
			Path:          ctx.ModuleDir(m),
			Variant:       ctx.ModuleSubDir(m),
			IsPrimaryArch: ctx.IsPrimaryModule(m),
		}

		ns := ctx.OtherModuleNamespace(m)
		if ns != nil && ns.Path != "." {
			record.Namespace = ns.Path
		}

		// Fill metadata by categories
		c.fillCommonMetadata(ctx, &record, commonInfo)
		c.fillLicenseMetadata(ctx, m, &record, commonInfo)
		c.fillTeamMetadata(ctx, m, &record)
		c.fillTestMetadata(ctx, m, &record, commonInfo)
		c.fillLanguageMetadata(ctx, m, &record)
		c.fillSourceModuleDeps(ctx, m, &record)
		c.fillCipdMetadata(ctx, m, &record)
		c.fillOverrideMetadata(ctx, m, &record)
		c.fillFilegroupMetadata(ctx, m, &record)
		c.fillGenruleMetadata(ctx, m, &record)
		c.fillPrebuiltMetadata(ctx, m, &record)
		c.fillTestOwnershipMetadata(ctx, m, &record)
		c.fillAconfigMetadata(ctx, m, &record)
		c.fillDeviceAndFilesystemMetadata(ctx, m, &record)

		// Final data deduplication and cleanup
		c.cleanupRecord(&record)

		records = append(records, record)
	})

	// Capture records for unit test assertions.
	testCollectedRecords = records

	// Export collected data to JSON, ZIP and DB
	c.exportRecords(ctx, records)
}

// fillCommonMetadata extracts basic platform and build artifact information.
func (c *soongApiSingleton) fillCommonMetadata(ctx android.SingletonContext, record *SoongApiModuleRecord, common *android.CommonModuleInfo) {
	if !common.Enabled {
		record.Disabled = true
	}
	if common.BaseModuleType != "" {
		record.BaseType = common.BaseModuleType
	}

	record.Os = common.Target.Os.Name
	record.Arch = common.Target.ArchVariation()

	record.Team = common.Team

	if common.InstallFiles != nil && !common.SkipInstall && !(ctx.Config().KatiEnabled() && common.NoFullInstall) {
		record.InstallFiles = append(record.InstallFiles, common.InstallFiles.InstallFiles.Strings()...)
		record.InstallFiles = append(record.InstallFiles, common.InstallFiles.InstalledInitRcPaths.Strings()...)
		record.InstallFiles = append(record.InstallFiles, common.InstallFiles.InstalledVintfFragmentsPaths.Strings()...)
		for _, s := range common.InstallFiles.PackagingSpecs {
			record.InstallFiles = append(record.InstallFiles, s.FullInstallPath().String())
		}
	}
	if common.OutputFiles != nil && !(record.Type == "phony" || record.BaseType == "phony") {
		record.BuiltFiles = pathsToStrings(common.OutputFiles.DefaultOutputFiles)
		outputFileTags := []string{".profile.prof", ".wrapper_file", ".matrix_file"}
		for _, tag := range outputFileTags {
			record.BuiltFiles = append(record.BuiltFiles, common.OutputFiles.TaggedOutputFiles[tag].Strings()...)
		}
	}
}

// fillLicenseMetadata extracts licensing, package and team ownership information.
func (c *soongApiSingleton) fillLicenseMetadata(ctx android.SingletonContext, m android.ModuleProxy, record *SoongApiModuleRecord, common *android.CommonModuleInfo) {
	if licInfo, ok := android.OtherModuleProvider(ctx, m, android.LicenseInfoProvider); ok {
		record.LicensePackageName = proptools.String(licInfo.PackageName)
		record.LicenseKinds = licInfo.EffectiveLicenseKinds
		licenseTexts := make([]string, 0, len(licInfo.EffectiveLicenseText))
		for _, np := range licInfo.EffectiveLicenseText {
			licenseTexts = append(licenseTexts, np.Path.String())
		}
		record.LicenseText = licenseTexts
	}

	if record.Type == "package" && common.PackageInfo != nil {
		record.PackageDefaultApplicableLicenses = common.PackageInfo.PrimaryLicenses
	}

	if common.Licenses != nil {
		record.Licenses = common.Licenses.Licenses
	}

	if kindInfo, ok := android.OtherModuleProvider(ctx, m, android.LicenseKindInfoProvider); ok {
		record.LicenseKindConditions = kindInfo.Conditions
		record.LicenseKindUrl = kindInfo.Url
	}
}

// fillTeamMetadata extracts team ownership information.
func (c *soongApiSingleton) fillTeamMetadata(ctx android.SingletonContext, m android.ModuleProxy, record *SoongApiModuleRecord) {
	if team, ok := android.OtherModuleProvider(ctx, m, android.TeamInfoProvider); ok {
		record.TrendyTeamId = proptools.String(team.Properties.Trendy_team_id)
	}
}

// fillTestMetadata extracts test-specific flags.
func (c *soongApiSingleton) fillTestMetadata(ctx android.SingletonContext, m android.ModuleProxy, record *SoongApiModuleRecord, common *android.CommonModuleInfo) {
	// 1. Basic test identity
	if common.TestModuleInfo != nil {
		record.TestOnly = common.TestModuleInfo.TestOnly
		record.TopLevelTarget = common.TestModuleInfo.TopLevelTarget
	}

	// 2. Extract properties from test configuration modules
	// Properties from test_trigger
	if trigger, ok := android.OtherModuleProvider(ctx, m, testconfigs.TestTriggerProvider); ok {
		record.TestImports = trigger.Imports
		record.TestFilePatterns = trigger.File_patterns
		record.TestWorkflows = trigger.Test_workflows

		if trigger.Owners.Team != "" {
			record.Team = trigger.Owners.Team
		}

		// Map inline configurations to the same generic fields
		if !trigger.TestTriggerInlineProperties.IsEmpty() {
			record.TestModules = trigger.Tests
			record.SchedulingPlan = &trigger.Scheduling_plan
			record.TestCodeUnderTest = trigger.Code_under_test
		}
	}

	// Properties from test_workflow
	if workflow, ok := android.OtherModuleProvider(ctx, m, testconfigs.TestWorkflowProvider); ok {
		record.ExecutionPlan = &workflow.Execution_plan
		record.SchedulingPlan = &workflow.Scheduling_plan
	}

	// Properties from test_scheduling_plan
	if sched, ok := android.OtherModuleProvider(ctx, m, testconfigs.TestSchedulingPlanProvider); ok {
		record.TestRelatedPlans = sched.Related_plans
	}

	// Properties from test_execution_plan
	if exec, ok := android.OtherModuleProvider(ctx, m, testconfigs.TestExecutionPlanProvider); ok {
		record.TestModules = exec.Tests
		record.TestArgs = exec.Args
		record.TestCodeUnderTest = exec.Code_under_test
	}
}

// fillLanguageMetadata handles Java, CC, and Rust specific logic including dependency analysis.
func (c *soongApiSingleton) fillLanguageMetadata(ctx android.SingletonContext, m android.ModuleProxy, record *SoongApiModuleRecord) {
	javaInfo, isJava := android.OtherModuleProvider(ctx, m, java.JavaInfoProvider)
	if isJava {
		record.Language = "java"
		record.SrcFiles = pathsToStrings(javaInfo.DirectSrcFiles)
		record.KotlinCommonSrcFiles = pathsToStrings(javaInfo.KotlinCommonSrcFiles)

		record.BuiltFiles = append(record.BuiltFiles, javaInfo.ResourceJars.Strings()...)
		record.BuiltFiles = append(record.BuiltFiles, javaInfo.ImplementationJars.Strings()...)
	}
	ccInfo, isCc := android.OtherModuleProvider(ctx, m, cc.CcInfoProvider)
	if isCc && ccInfo.CompilerInfo != nil {
		record.Language = "cc"
		record.SrcFiles = pathsToStrings(ccInfo.CompilerInfo.Srcs)
	}
	rustInfo, isRust := android.OtherModuleProvider(ctx, m, rust.RustInfoProvider)
	if isRust && rustInfo.CompilerInfo != nil {
		record.Language = "rust"
		record.SrcFiles = pathsToStrings(rustInfo.CompilerInfo.Srcs)
		if rustInfo.CompilerInfo.CrateRootPath != nil {
			record.CrateRoot = rustInfo.CompilerInfo.CrateRootPath.String()
		}
	}
	pythonInfo, isPython := android.OtherModuleProvider(ctx, m, python.PythonLibraryInfoProvider)
	if isPython {
		record.Language = "python"
		record.SrcFiles = pathsToStrings(pythonInfo.DirectSrcFiles)
	}

	// If CC, enhance BuiltFiles with precise output path
	if isCc {
		if linkableInfo, ok := android.OtherModuleProvider(ctx, m, cc.LinkableInfoProvider); ok {
			if linkableInfo.OutputFile.Valid() {
				record.BuiltFiles = append(record.BuiltFiles, linkableInfo.OutputFile.Path().String())
			}
		}
	}

	// Optimization: Only visit dependencies if the module is a known compiled type
	if !isJava && !isCc && !isRust && !isPython {
		return
	}

	// Single pass dependency visitor for all language types
	ctx.VisitDirectDepsProxies(m, func(dep android.ModuleProxy) {
		tag := ctx.OtherModuleDependencyTag(dep)
		depName := ctx.ModuleName(dep)
		depFQN := physicalFQN(ctx.ModuleDir(dep), depName)

		if isJava {
			if depJavaInfo, ok := android.OtherModuleProvider(ctx, dep, java.JavaInfoProvider); ok {
				implJars := depJavaInfo.ImplementationJars.Strings()
				resJars := depJavaInfo.ResourceJars.Strings()
				if java.IsStaticLibDepTag(tag) {
					record.StaticLibs = append(record.StaticLibs, depFQN)
					record.StaticLibFiles = append(record.StaticLibFiles, implJars...)
					record.StaticLibFiles = append(record.StaticLibFiles, resJars...)
				} else if java.IsRuntimeDepTag(tag) {
					record.Libs = append(record.Libs, depFQN)
					record.LibFiles = append(record.LibFiles, implJars...)
					record.LibFiles = append(record.LibFiles, resJars...)
				}
			}
		}

		if isCc || isRust {
			var depFiles []string
			if depLinkable, ok := android.OtherModuleProvider(ctx, dep, cc.LinkableInfoProvider); ok {
				if depLinkable.OutputFile.Valid() {
					depFiles = append(depFiles, depLinkable.OutputFile.Path().String())
				}
			}

			if isCc {
				if cc.IsWholeStaticDepTag(tag) {
					record.WholeStaticLibs = append(record.WholeStaticLibs, depFQN)
					record.WholeStaticLibFiles = append(record.WholeStaticLibFiles, depFiles...)
				} else if cc.IsStaticDepTag(tag) {
					record.StaticLibs = append(record.StaticLibs, depFQN)
					record.StaticLibFiles = append(record.StaticLibFiles, depFiles...)
				} else if cc.IsCrtDepTag(tag) {
					record.CrtLibs = append(record.CrtLibs, depFQN)
					record.CrtLibFiles = append(record.CrtLibFiles, depFiles...)
				} else if cc.IsSharedDepTag(tag) {
					record.Libs = append(record.Libs, depFQN)
					record.LibFiles = append(record.LibFiles, depFiles...)
				} else if cc.IsHeaderDepTag(tag) {
					record.HeaderLibs = append(record.HeaderLibs, depFQN)
				}
			}

			if isRust {
				if cc.IsWholeStaticDepTag(tag) {
					record.WholeStaticLibs = append(record.WholeStaticLibs, depFQN)
					record.WholeStaticLibFiles = append(record.WholeStaticLibFiles, depFiles...)
				} else if rust.IsRlibDepTag(tag) || cc.IsStaticDepTag(tag) {
					record.StaticLibs = append(record.StaticLibs, depFQN)
					record.StaticLibFiles = append(record.StaticLibFiles, depFiles...)
				}
			}
		}
	})
}

// fillSourceModuleDeps extracts logical source module dependencies (e.g. filegroup, genrule) generically.
func (c *soongApiSingleton) fillSourceModuleDeps(ctx android.SingletonContext, m android.ModuleProxy, record *SoongApiModuleRecord) {
	ctx.VisitDirectDepsProxies(m, func(dep android.ModuleProxy) {
		tag := ctx.OtherModuleDependencyTag(dep)
		if android.IsSourceDepTag(tag) {
			record.SrcModuleDeps = append(record.SrcModuleDeps, physicalFQN(ctx.ModuleDir(dep), ctx.ModuleName(dep)))
		}
	})
}

// fillCipdMetadata extracts CIPD version and package name.
func (c *soongApiSingleton) fillCipdMetadata(ctx android.SingletonContext, m android.ModuleProxy, record *SoongApiModuleRecord) {
	if cipdInfo, ok := android.OtherModuleProvider(ctx, m, cipd.CipdPackageInfoProvider); ok {
		record.CipdVersion = cipdInfo.Version
		record.CipdPackageName = cipdInfo.FullPackageName
	}
}

// fillOverrideMetadata extracts relationships between base modules and their overrides.
func (c *soongApiSingleton) fillOverrideMetadata(ctx android.SingletonContext, m android.ModuleProxy, record *SoongApiModuleRecord) {
	if overrideModInfo, ok := android.OtherModuleProvider(ctx, m, android.OverrideModuleInfoProvider); ok {
		record.OverridesModule = overrideModInfo.OverriddenModuleName
	}
	if overrideInfo, ok := android.OtherModuleProvider(ctx, m, android.OverrideInfoProvider); ok {
		record.OverriddenBy = overrideInfo.OverriddenBy
	}
}

// fillFilegroupMetadata extracts direct sources for filegroup modules via FileGroupInfoProvider.
func (c *soongApiSingleton) fillFilegroupMetadata(ctx android.SingletonContext, m android.ModuleProxy, record *SoongApiModuleRecord) {
	if fgInfo, ok := android.OtherModuleProvider(ctx, m, android.FileGroupInfoProvider); ok {
		record.SrcFiles = pathsToStrings(fgInfo.Srcs)
	}
}

// fillGenruleMetadata extracts direct sources for genrule modules via GenruleInfoProvider.
func (c *soongApiSingleton) fillGenruleMetadata(ctx android.SingletonContext, m android.ModuleProxy, record *SoongApiModuleRecord) {
	if genInfo, ok := android.OtherModuleProvider(ctx, m, genrule.GenruleInfoProvider); ok {
		record.SrcFiles = pathsToStrings(genInfo.Srcs)
	}
}

// fillPrebuiltMetadata extracts direct sources for prebuilt modules via PrebuiltSourceInfoProvider.
func (c *soongApiSingleton) fillPrebuiltMetadata(ctx android.SingletonContext, m android.ModuleProxy, record *SoongApiModuleRecord) {
	if prebuiltInfo, ok := android.OtherModuleProvider(ctx, m, android.PrebuiltSourceInfoProvider); ok {
		record.SrcFiles = pathsToStrings(prebuiltInfo.Srcs)
	}
}

// fillTestOwnershipMetadata extracts class-level and module-level test ownership routing info.
func (c *soongApiSingleton) fillTestOwnershipMetadata(ctx android.SingletonContext, m android.ModuleProxy, record *SoongApiModuleRecord) {
	if info, ok := android.OtherModuleProvider(ctx, m, android.TestOwnershipInfoProvider); ok {
		var classOwners []ClassOwnerRecord
		for _, co := range info.Properties.Class_owners {
			var pattern, team string
			var compId int64
			if co.Class_pattern != nil {
				pattern = *co.Class_pattern
			}
			if co.Team != nil {
				team = *co.Team
			}
			if co.Component_id != nil {
				compId = *co.Component_id
			}
			classOwners = append(classOwners, ClassOwnerRecord{
				ClassPattern: pattern,
				Team:         team,
				ComponentId:  compId,
			})
		}
		var testMod, team string
		var compId int64
		if info.Properties.Test_module != nil {
			testMod = *info.Properties.Test_module
		}
		if info.Properties.Team != nil {
			team = *info.Properties.Team
		}
		if info.Properties.Component_id != nil {
			compId = *info.Properties.Component_id
		}
		record.TestOwnership = &TestOwnershipInfoRecord{
			TestModule:  testMod,
			ComponentId: compId,
			Team:        team,
			ClassOwners: classOwners,
		}
	}
}

// fillAconfigMetadata extracts package, container and declarations for aconfig modules.
func (c *soongApiSingleton) fillAconfigMetadata(ctx android.SingletonContext, m android.ModuleProxy, record *SoongApiModuleRecord) {
	if decl, ok := android.OtherModuleProvider(ctx, m, android.AconfigDeclarationsProviderKey); ok {
		record.AconfigDeclarationPackage = decl.Package
		record.AconfigDeclarationContainer = decl.Container
		record.SrcFiles = pathsToStrings(decl.Srcs)
	}

	if codegenInfo, ok := android.OtherModuleProvider(ctx, m, android.CodegenInfoProvider); ok {
		if len(codegenInfo.AconfigDeclarations) > 0 {
			record.AconfigDeclarations = codegenInfo.AconfigDeclarations[0]
		}
	}
}

func (c *soongApiSingleton) fillDeviceAndFilesystemMetadata(ctx android.SingletonContext, m android.ModuleProxy, record *SoongApiModuleRecord) {
	if bootImgInfo, ok := android.OtherModuleProvider(ctx, m, filesystem.BootimgInfoProvider); ok {
		if bootImgInfo.Kernel != nil {
			record.Kernel = bootImgInfo.Kernel.String()
		}
		if bootImgInfo.Dtb != nil {
			record.Dtb = bootImgInfo.Dtb.String()
		}
	}

	if device, ok := android.OtherModuleProvider(ctx, m, android.AndroidDeviceInfoProvider); ok {
		// Set the module type by checking the provider
		record.Type = "android_device"
		record.Maindevice = device.Main_device
		record.Filesystems = device.Filesystems
		record.SuperPartitionName = device.Super_partition_name
	}

	if superImage, ok := android.OtherModuleProvider(ctx, m, filesystem.SuperImageProvider); ok {
		subFs := make([]string, 0, len(superImage.SubImageInfo))
		for _, fs := range superImage.SubImageInfo {
			subFs = append(subFs, fs.ModuleName)
		}
		record.SubFilesystems = subFs
	}

	if fs, ok := android.OtherModuleProvider(ctx, m, filesystem.FilesystemProvider); ok {
		installPairs := make([]string, 0, len(fs.FullInstallPaths))
		for _, file := range fs.FullInstallPaths {
			installPath := file.FullInstallPath.String()
			src := ""
			if file.SourcePath != nil {
				src = file.SourcePath.String()
			}
			symlinkTarget := file.SymlinkTarget
			isDir := ""
			if file.IsDir {
				isDir = "true"
			}
			installPairs = append(installPairs, fmt.Sprintf("%s:%s:%s:%s", src, installPath, symlinkTarget, isDir))
		}
		record.InstallPairs = installPairs
		record.PlatformGeneratedFiles = fs.PlatformGeneratedFiles
	}
}

// cleanupRecord performs final deduplication of collected strings.
func (c *soongApiSingleton) cleanupRecord(record *SoongApiModuleRecord) {
	record.InstallFiles = android.FirstUniqueStrings(record.InstallFiles)
	record.BuiltFiles = android.FirstUniqueStrings(record.BuiltFiles)
	record.StaticLibs = android.FirstUniqueStrings(record.StaticLibs)
	record.StaticLibFiles = android.FirstUniqueStrings(record.StaticLibFiles)
	record.Libs = android.FirstUniqueStrings(record.Libs)
	record.LibFiles = android.FirstUniqueStrings(record.LibFiles)
	record.HeaderLibs = android.FirstUniqueStrings(record.HeaderLibs)
	record.SrcModuleDeps = android.FirstUniqueStrings(record.SrcModuleDeps)
	record.KotlinCommonSrcFiles = android.FirstUniqueStrings(record.KotlinCommonSrcFiles)
}

// exportRecords serializes the metadata and sets up the build rules for the zip and database.
func (c *soongApiSingleton) exportRecords(ctx android.SingletonContext, records []SoongApiModuleRecord) {
	if len(records) == 0 {
		return
	}

	// Determine the number of chunks based on CPU cores (max 32).
	numChunks := runtime.NumCPU()
	if numChunks > 32 {
		numChunks = 32
	}

	// Two additional buckets for two config json files
	bucketNumber := numChunks + 2
	buckets := make([][]SoongApiModuleRecord, bucketNumber)
	for i, rec := range records {
		targetBucket := i % numChunks
		buckets[targetBucket] = append(buckets[targetBucket], rec)
	}

	type jsonResult struct {
		fileName string
		zipData  *bytes.Buffer // Store the compressed zip byte buffer directly for this chunk
		err      error
	}
	results := make([]jsonResult, bucketNumber)

	var wg sync.WaitGroup

	// Use goroutines for parallel JSON serialization AND Zip compression.
	for i := 0; i < numChunks; i++ {
		if len(buckets[i]) == 0 {
			continue
		}

		wg.Add(1)
		go func(idx int, chunk []SoongApiModuleRecord) {
			defer wg.Done()
			fileName := fmt.Sprintf("modules-%03d.json", idx)

			// 1. JSON Serialization
			jsonData, err := json.Marshal(chunk)
			if err != nil {
				results[idx] = jsonResult{err: fmt.Errorf("marshal failed: %w", err)}
				return
			}

			// 2. Parallel Zip Compression
			// Give each goroutine its own buffer and zipWriter for parallel compression
			var localZipBuf bytes.Buffer
			localZipWriter := zip.NewWriter(&localZipBuf)
			localZipWriter.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
				return flate.NewWriter(out, flate.BestSpeed)
			})

			f, err := localZipWriter.Create(fileName)
			if err != nil {
				results[idx] = jsonResult{err: fmt.Errorf("create zip entry failed: %w", err)}
				return
			}

			if _, err := f.Write(jsonData); err != nil {
				results[idx] = jsonResult{err: fmt.Errorf("write to zip failed: %w", err)}
				return
			}

			// Must close the writer inside the goroutine to ensure the zip directory is written to the buffer
			if err := localZipWriter.Close(); err != nil {
				results[idx] = jsonResult{err: fmt.Errorf("close local zip failed: %w", err)}
				return
			}

			// Store the compressed Zip buffer in the results
			results[idx] = jsonResult{
				fileName: fileName,
				zipData:  &localZipBuf,
			}
		}(i, buckets[i])
	}

	product := "generic" // Fallback for safety
	if ctx.Config().HasDeviceProduct() {
		product = ctx.Config().DeviceProduct()
	}

	// Zip config json files
	wg.Add(1)
	go func() {
		defer wg.Done()
		fileName := "config-1.json"

		// Parallel Zip Compression
		// Give each goroutine its own buffer and zipWriter for parallel compression
		var localZipBuf bytes.Buffer
		localZipWriter := zip.NewWriter(&localZipBuf)
		localZipWriter.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
			return flate.NewWriter(out, flate.BestSpeed)
		})

		idx := numChunks
		f, err := localZipWriter.Create(fileName)
		if err != nil {
			results[idx] = jsonResult{err: fmt.Errorf("create zip entry failed: %w", err)}
			return
		}

		var jsonData []byte
		if ctx.Config().HasDeviceProduct() {
			data, err := android.ReadFile(ctx, android.PathForOutput(ctx, "soong_api", product, fileName).String())
			if err != nil {
				results[idx] = jsonResult{err: fmt.Errorf("failed to read config-1.json: %w", err)}
				return
			}
			jsonData = data
		} else {
			data, err := buildEmptyConfig1Json()
			if err != nil {
				results[idx] = jsonResult{err: fmt.Errorf("failed to generate config-1.json: %w", err)}
				return
			}
			jsonData = data
		}

		if _, err := f.Write(jsonData); err != nil {
			results[idx] = jsonResult{err: fmt.Errorf("write to zip failed: %w", err)}
			return
		}

		// Must close the writer inside the goroutine to ensure the zip directory is written to the buffer
		if err := localZipWriter.Close(); err != nil {
			results[idx] = jsonResult{err: fmt.Errorf("close local zip failed: %w", err)}
			return
		}

		// Store the compressed Zip buffer in the results
		results[idx] = jsonResult{
			fileName: fileName,
			zipData:  &localZipBuf,
		}
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		fileName := "config-2.json"

		// Parallel Zip Compression
		// Give each goroutine its own buffer and zipWriter for parallel compression
		var localZipBuf bytes.Buffer
		localZipWriter := zip.NewWriter(&localZipBuf)
		localZipWriter.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
			return flate.NewWriter(out, flate.BestSpeed)
		})

		idx := numChunks + 1
		f, err := localZipWriter.Create(fileName)
		if err != nil {
			results[idx] = jsonResult{err: fmt.Errorf("create zip entry failed: %w", err)}
			return
		}

		jsonData, err := buildConfig2Json(ctx.Config())
		if err != nil {
			results[idx] = jsonResult{err: fmt.Errorf("failed to generate config-2.json: %w", err)}
			return
		}
		if _, err := f.Write(jsonData); err != nil {
			results[idx] = jsonResult{err: fmt.Errorf("write to zip failed: %w", err)}
			return
		}

		// Must close the writer inside the goroutine to ensure the zip directory is written to the buffer
		if err := localZipWriter.Close(); err != nil {
			results[idx] = jsonResult{err: fmt.Errorf("close local zip failed: %w", err)}
			return
		}

		// Store the compressed Zip buffer in the results
		results[idx] = jsonResult{
			fileName: fileName,
			zipData:  &localZipBuf,
		}
	}()

	// Wait for all goroutines to finish serialization and compression.
	wg.Wait()

	// Create the FINAL ZIP content in memory.
	var finalZipBuf bytes.Buffer
	finalZipWriter := zip.NewWriter(&finalZipBuf)

	// Sequentially merge all chunked Zip buffers into the final Zip file.
	for _, res := range results {
		if res.err != nil {
			ctx.Errorf("Failed to process json chunk: %s", res.err)
			return
		}
		if res.zipData == nil || res.zipData.Len() == 0 {
			continue // Skip empty chunks
		}

		// Read the chunked zip file generated by the goroutine
		zipReader, err := zip.NewReader(bytes.NewReader(res.zipData.Bytes()), int64(res.zipData.Len()))
		if err != nil {
			ctx.Errorf("Failed to read chunked zip for %s: %s", res.fileName, err)
			return
		}

		// Copy the already-compressed file into the finalZipWriter
		for _, file := range zipReader.File {
			// zip.Writer.Copy is a zero-cost copy:
			// It copies the raw compressed data directly without decompressing and recompressing.
			if err := finalZipWriter.Copy(file); err != nil {
				ctx.Errorf("Failed to copy zip entry %s: %s", file.Name, err)
				return
			}
		}
	}

	if err := finalZipWriter.Close(); err != nil {
		ctx.Errorf("Failed to close final zip file: %s", err)
		return
	}

	// Output path for soong_api.zip
	// Path: out/soong/soong_api/<product>/soong_api.zip
	zipPath := android.PathForOutput(ctx, "soong_api", product, "soong_api.zip")

	// Write the final merged zip buffer to disk
	if err := android.WriteFile(ctx, zipPath.String(), finalZipBuf.Bytes()); err != nil {
		ctx.Errorf("Failed to write %s: %s", zipPath, err)
	}

	ctx.DistForGoal("droid", zipPath)

	// Generate the soong_api.db using the ZIP file as the input source.
	// Path: out/soong/soong_api/<product>/soong_api.db
	soongApiDbPath := android.PathForOutput(ctx, "soong_api", product, "soong_api.db")
	ctx.Build(soongApiPctx, android.BuildParams{
		Rule:        dbLoaderRule,
		Input:       zipPath,
		Output:      soongApiDbPath,
		Description: "Building soong_api.db from soong_api.zip",
	})

	// Phony target for 'm soong_api.db'
	ctx.Build(soongApiPctx, android.BuildParams{
		Rule:   blueprint.Phony,
		Input:  soongApiDbPath,
		Output: android.PathForPhony(ctx, "soong_api.db"),
	})
}

func buildEmptyConfig1Json() ([]byte, error) {
	configJson := make(map[string]map[string]string)
	configJson["product"] = make(map[string]string)
	return json.Marshal(configJson)
}

func buildConfig2Json(config android.Config) ([]byte, error) {
	buildProps := make(map[string]string)
	buildProps["PRODUCT_OUT"] = filepath.Join(config.OutDir(), "target", "product", android.String(config.ProductVariables().DeviceName))
	buildProps["SOONG_OUT_DIR"] = config.SoongOutDir()
	buildProps["Eng"] = strconv.FormatBool(config.Eng())
	buildProps["Debuggable"] = strconv.FormatBool(config.Debuggable())
	configJson := make(map[string]map[string]string)
	configJson["build"] = buildProps
	return json.Marshal(configJson)
}

func pathsToStrings[T android.Path](paths []T) []string {
	if len(paths) == 0 {
		return nil
	}
	ret := make([]string, len(paths))
	for i, p := range paths {
		ret[i] = p.String()
	}
	return ret
}

func physicalFQN(dir, name string) string {
	if dir == "" || dir == "." {
		return name
	}
	return dir + ":" + name
}
