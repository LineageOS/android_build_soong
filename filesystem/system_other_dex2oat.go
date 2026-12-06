// Copyright (C) 2026 The Android Open Source Project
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

// High-level flow designed to support incremental builds using restat:
//  1. Common Context: Generates common_art_context.zip containing artifacts
//     (boot images, classpaths) shared across all dex2oat invocations.
//  2. Bucketing: Scans partitions and groups apps into buckets. Each bucket
//     gets a dependency zip containing its APKs and a commands.json manifest.
//  3. Parallel Compilation: Each bucket is compiled independently in a sandboxed
//     action using dexopt_compile_bucket, producing a zip of .odex/.vdex files.
//  4. Staging & Imaging: Compilation results are merged into a staging directory
//     to build the final system_other.img or prepared for merging into other partitions.
//
// All intermediate tools (dexopt_generate_common_context, dexopt_generate_bucket_context,
// and dexopt_compile_bucket) use restat. This ensures that changes to a single APK
// only trigger recompilation of its specific bucket, rather than the entire system.
package filesystem

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"android/soong/android"
	"android/soong/dexpreopt"

	"github.com/google/blueprint"
	"github.com/google/blueprint/depset"
	"github.com/google/blueprint/proptools"
)

type SystemOtherDex2oatImageProperties struct {
	System_image *string

	System_ext_image *string

	Product_image *string

	Vendor_image *string

	Odm_image *string

	Apex_manifest_proto *string `android:"path"`
}

type systemOtherDex2oatImage struct {
	android.ModuleBase
	android.DefaultableModuleBase
	android.PackagingBase
	blueprint.ModuleUsesIncrementalWalkDeps
	properties SystemOtherDex2oatImageProperties
}

// system_other_dex2oat orchestrates the build-time dexopt process for multiple
// partitions. Its primary output is a system_other.img that contains the
// compilation results (e.g., .odex, .vdex, .art files) for apps across the system.
// Additionally, it provides zip files containing in-place dexopt artifacts that
// can be merged back into their respective partition images using the
// android_filesystem_dexopt_merger module.
func SystemOtherDex2oatImageFactory() android.Module {
	module := &systemOtherDex2oatImage{}
	module.AddProperties(&module.properties)
	module.PackagingBase.AllowHighPriorityDeps = true
	android.InitAndroidMultiTargetsArchModule(module, android.DeviceSupported, android.MultilibCommon)
	android.InitDefaultableModule(module)
	android.InitPackageModule(module)
	return module
}

type systemImageDex2oatDeptag struct {
	blueprint.BaseDependencyTag
	name string
}

var systemImageDex2oatTag = systemImageDex2oatDeptag{name: "system"}
var systemExtImageDex2oatTag = systemImageDex2oatDeptag{name: "system_ext"}
var productImageDex2oatTag = systemImageDex2oatDeptag{name: "product"}
var vendorImageDex2oatTag = systemImageDex2oatDeptag{name: "vendor"}
var odmImageDex2oatTag = systemImageDex2oatDeptag{name: "odm"}

func (m *systemOtherDex2oatImage) DepsMutator(ctx android.BottomUpMutatorContext) {
	if proptools.String(m.properties.System_image) == "" {
		ctx.ModuleErrorf("system_image property must be set")
		return
	}
	ctx.AddDependency(ctx.Module(), systemImageDex2oatTag, *m.properties.System_image)

	if dep := proptools.String(m.properties.System_ext_image); dep != "" {
		ctx.AddDependency(ctx.Module(), systemExtImageDex2oatTag, dep)
	}
	if dep := proptools.String(m.properties.Product_image); dep != "" {
		ctx.AddDependency(ctx.Module(), productImageDex2oatTag, dep)
	}
	if dep := proptools.String(m.properties.Vendor_image); dep != "" {
		ctx.AddDependency(ctx.Module(), vendorImageDex2oatTag, dep)
	}
	if dep := proptools.String(m.properties.Odm_image); dep != "" {
		ctx.AddDependency(ctx.Module(), odmImageDex2oatTag, dep)
	}

	ctx.AddHostToolDependencies(
		"aapt2",
		"aprotoc",
		"build_image",
		"debugfs",
		"dexopt_compile_bucket",
		"derive_classpath",
		dexpreopt.Dex2oatModuleName(ctx.Config()),
		"fileslist",
		"fsck.erofs",
		"dexopt_generate_bucket_context",
		"dexopt_generate_common_context",
		"merge_zips",
		"profman",
		"sbox",
		"soong_zip",
		"zipsync",
		"fec",
		"fs_config",
	)
	m.AddDeps(ctx, dependencyTag)
}

func (m *systemOtherDex2oatImage) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	global := dexpreopt.GetGlobalConfig(ctx)
	dex2oatModuleName := dexpreopt.Dex2oatModuleName(ctx.Config())
	var systemImg, systemExtImg, productImg, vendorImg, odmImg android.Path
	var systemPrebuilt, systemExtPrebuilt, productPrebuilt, vendorPrebuilt, odmPrebuilt bool
	ctx.VisitDirectDepsProxy(func(dep android.ModuleProxy) {
		tag := ctx.OtherModuleDependencyTag(dep)
		fsInfo, ok := android.OtherModuleProvider(ctx, dep, FilesystemProvider)
		if !ok {
			return
		}
		switch tag {
		case systemImageDex2oatTag:
			systemImg = fsInfo.DexoptSourceZip
			systemPrebuilt = fsInfo.Prebuilt
		case systemExtImageDex2oatTag:
			systemExtImg = fsInfo.DexoptSourceZip
			systemExtPrebuilt = fsInfo.Prebuilt
		case productImageDex2oatTag:
			productImg = fsInfo.DexoptSourceZip
			productPrebuilt = fsInfo.Prebuilt
		case vendorImageDex2oatTag:
			vendorImg = fsInfo.DexoptSourceZip
			vendorPrebuilt = fsInfo.Prebuilt
		case odmImageDex2oatTag:
			odmImg = fsInfo.DexoptSourceZip
			odmPrebuilt = fsInfo.Prebuilt
		}
	})

	bootconfig := strings.Join(ctx.Config().Bootconfig(), " ")

	const numBuckets = 16
	commonDir := android.PathForModuleOut(ctx, "common")
	commonZip := commonDir.Join(ctx, "common_art_context.zip")
	commonBuilder := android.NewRuleBuilder(pctx, ctx).Sbox(commonDir, android.PathForModuleOut(ctx, "common.sbox.textproto"))
	commonCmd := commonBuilder.Command().
		BuiltTool("dexopt_generate_common_context").
		FlagWithInput("--system-img ", systemImg).
		FlagWithOutput("--out-zip ", commonZip)
	if bootconfig != "" {
		commonCmd.FlagWithArg("--bootconfig ", proptools.ShellEscapeIncludingSpaces(bootconfig))
	}

	if configFile := ctx.Config().BootconfigFile(); configFile != "" {
		configFilePath := android.PathForSource(ctx, configFile)
		commonCmd.FlagWithInput("--bootconfig-file ", configFilePath)
	}

	if systemExtImg != nil {
		commonCmd.FlagWithInput("--system-ext-img ", systemExtImg)
	}
	if productImg != nil {
		commonCmd.FlagWithInput("--product-img ", productImg)
	}
	if vendorImg != nil {
		commonCmd.FlagWithInput("--vendor-img ", vendorImg)
	}
	if odmImg != nil {
		commonCmd.FlagWithInput("--odm-img ", odmImg)
	}

	commonCmd.Flag("--fsck-erofs-path ").BuiltTool("fsck.erofs")
	commonCmd.Flag("--debugfs-path ").BuiltTool("debugfs")
	commonCmd.Flag("--dex2oat-path ").BuiltTool(dex2oatModuleName)
	commonCmd.Flag("--derive-classpath-path ").BuiltTool("derive_classpath")
	commonCmd.Flag("--aprotoc-path ").BuiltTool("aprotoc")
	commonCmd.Flag("--profman-path ").BuiltTool("profman")
	if m.properties.Apex_manifest_proto != nil {
		commonCmd.FlagWithInput("--apex-manifest-proto-path ", android.PathForModuleSrc(ctx, proptools.String(m.properties.Apex_manifest_proto)))
	}

	commonBuilder.Restat()
	commonBuilder.Build("dexopt_generate_common_context", "generate common ART context")

	partitions := []struct {
		name     string
		img      android.Path
		prebuilt bool
	}{
		{"system", systemImg, systemPrebuilt},
		{"system_ext", systemExtImg, systemExtPrebuilt},
		{"product", productImg, productPrebuilt},
		{"vendor", vendorImg, vendorPrebuilt},
		{"odm", odmImg, odmPrebuilt},
	}

	var systemOtherZips android.Paths
	var allSymbolsZips android.Paths
	stayInPartitionZips := make(map[string]android.Path)

	for _, p := range partitions {
		if p.img == nil {
			continue
		}

		bucketDir := android.PathForModuleOut(ctx, "buckets_"+p.name)
		var bucketZips android.WritablePaths

		var bids []string
		// Hashed buckets for system_other
		for i := 0; i < numBuckets; i++ {
			bids = append(bids, strconv.Itoa(i))
		}
		// Special bucket for apps that stay in this partition
		if !p.prebuilt {
			bids = append(bids, "dexopt")
		}

		for _, bid := range bids {
			bucketZips = append(bucketZips, bucketDir.Join(ctx, fmt.Sprintf("dependencies_and_metadata_%s_%s.zip", p.name, bid)))
		}
		bucketBuilder := android.NewRuleBuilder(pctx, ctx).Sbox(bucketDir, android.PathForModuleOut(ctx, "buckets_"+p.name+".sbox.textproto"))
		bucketCmd := bucketBuilder.Command().
			BuiltTool("dexopt_generate_bucket_context").
			FlagWithInput("--system-img ", systemImg).
			FlagWithArg("--partition ", p.name).
			FlagWithArg("--num-buckets ", fmt.Sprintf("%d", numBuckets)).
			Flag("--out-dir ").OutputDir().
			ImplicitOutputs(bucketZips)
		if bootconfig != "" {
			bucketCmd.FlagWithArg("--bootconfig ", proptools.ShellEscapeIncludingSpaces(bootconfig))
		}

		if configFile := ctx.Config().BootconfigFile(); configFile != "" {
			configFilePath := android.PathForSource(ctx, configFile)
			bucketCmd.FlagWithInput("--bootconfig-file ", configFilePath)
		}

		if p.prebuilt {
			bucketCmd.Flag("--is-prebuilt")
		}

		if systemExtImg != nil {
			bucketCmd.FlagWithInput("--system-ext-img ", systemExtImg)
		}
		if productImg != nil {
			bucketCmd.FlagWithInput("--product-img ", productImg)
		}
		if vendorImg != nil {
			bucketCmd.FlagWithInput("--vendor-img ", vendorImg)
		}
		if odmImg != nil {
			bucketCmd.FlagWithInput("--odm-img ", odmImg)
		}

		bucketCmd.Flag("--fsck-erofs-path ").BuiltTool("fsck.erofs")
		bucketCmd.Flag("--debugfs-path ").BuiltTool("debugfs")
		bucketCmd.Flag("--aapt2-path ").BuiltTool("aapt2")
		bucketCmd.Flag("--aprotoc-path ").BuiltTool("aprotoc")
		bucketCmd.Flag("--derive-classpath-path ").BuiltTool("derive_classpath")
		if m.properties.Apex_manifest_proto != nil {
			bucketCmd.FlagWithInput("--apex-manifest-proto-path ", android.PathForModuleSrc(ctx, proptools.String(m.properties.Apex_manifest_proto)))
		}
		if global.DefaultCompilerFilter != "" {
			bucketCmd.FlagWithArg("--default-compiler-filter ", global.DefaultCompilerFilter)
		}

		bucketBuilder.Restat()
		bucketBuilder.Build("dexopt_generate_buckets_"+p.name, "generate buckets for "+p.name)

		for i, bid := range bids {
			bucketZipPath := bucketZips[i]

			compileDir := android.PathForModuleOut(ctx, fmt.Sprintf("compile_%s_%s", p.name, bid))
			bucketZip := compileDir.Join(ctx, fmt.Sprintf("dex2oat_%s_%s.zip", p.name, bid))
			symbolsZip := compileDir.Join(ctx, fmt.Sprintf("symbols_%s_%s.zip", p.name, bid))
			if bid == "dexopt" {
				stayInPartitionZips[p.name] = bucketZip
			} else {
				systemOtherZips = append(systemOtherZips, bucketZip)
			}
			allSymbolsZips = append(allSymbolsZips, symbolsZip)

			compileBuilder := android.NewRuleBuilder(pctx, ctx).Sbox(compileDir, android.PathForModuleOut(ctx, fmt.Sprintf("compile_%s_%s.sbox.textproto", p.name, bid)))
			compileBuilder.Command().
				BuiltTool("dexopt_compile_bucket").
				FlagWithInput("--common-zip ", commonZip).
				FlagWithInput("--bucket-zip ", bucketZipPath).
				FlagWithOutput("--out-zip ", bucketZip).
				FlagWithOutput("--symbols-zip ", symbolsZip).
				Flag("--dex2oat-path ").BuiltTool(dex2oatModuleName)
			compileBuilder.Restat()

			compileBuilder.Build(
				fmt.Sprintf("compile_bucket_%s_%s", p.name, bid),
				fmt.Sprintf("compile %s bucket %s", p.name, bid),
			)
		}
	}

	stagingDir := android.PathForModuleOutDir(ctx, "merge", "system_other")
	stagingDirTimestamp := android.PathForModuleOut(ctx, "merge", "staging_dir.timestamp")

	mergeBuilder := android.NewRuleBuilder(pctx, ctx)

	mergeBuilder.Command().
		BuiltTool("zipsync").
		FlagWithArg("-d ", stagingDir.String()).
		Inputs(systemOtherZips).
		ImplicitDirectoryOutput(stagingDir)

	specs := m.GatherPackagingSpecs(ctx)
	m.CopySpecsToDir(ctx, mergeBuilder, specs, stagingDir)

	fullInstallPaths := []FullInstallPathInfo{}
	for _, mod := range android.SortedKeys(specs) {
		spec := specs[mod]
		fullInstallPaths = append(fullInstallPaths, FullInstallPathInfo{
			FullInstallPath:     spec.FullInstallPath(),
			RequiresFullInstall: spec.RequiresFullInstall(),
			SourcePath:          spec.SrcPath(),
			SymlinkTarget:       spec.SymlinkTarget(),
		})
	}

	platformGenerated := []string{}
	builtMarkerPath := android.PathForModuleOut(ctx, "system-other-odex-marker")
	mergeBuilder.Command().BuiltTool("touch").Output(builtMarkerPath)
	stagingMarkerPath := stagingDir.Join(ctx, "system-other-odex-marker")
	mergeBuilder.Command().BuiltTool("cp").Input(builtMarkerPath).Text(stagingMarkerPath.String())
	installMarkerPath := android.PathForModuleInPartitionInstall(ctx, "system_other", "system-other-odex-marker")
	fullInstallPaths = append(fullInstallPaths, FullInstallPathInfo{
		FullInstallPath: installMarkerPath,
		SourcePath:      builtMarkerPath,
	})
	platformGenerated = append(platformGenerated, installMarkerPath.String())

	mergeBuilder.Command().BuiltTool("touch").Output(stagingDirTimestamp)

	mergeBuilder.Build("create_system_other_staging", "merge results to staging dir")

	fec := ctx.Config().HostToolPath(ctx, "fec")

	systemImage := ctx.GetDirectDepProxyWithTag(*m.properties.System_image, systemImageDex2oatTag)
	systemInfo, ok := android.OtherModuleProvider(ctx, systemImage, FilesystemProvider)
	if !ok {
		ctx.PropertyErrorf("system_image", "Expected system_image module to provide FilesystemProvider")
		return
	}

	propFile := android.PathForModuleOut(ctx, "prop")
	ctx.Build(pctx, android.BuildParams{
		Rule:   systemOtherPropFileTweaks,
		Input:  systemInfo.BuildImagePropFile,
		Output: propFile,
	})

	output := android.PathForModuleOut(ctx, "system_other.img")
	buildImageBuilder := android.NewRuleBuilder(pctx, ctx) // for build_image
	buildImageBuilder.Command().
		Textf("PATH=%s:$PATH", filepath.Dir(fec.String())).
		BuiltTool("build_image").
		Text(stagingDir.String()).
		Input(propFile).
		Implicits(systemInfo.BuildImagePropFileDeps).
		ImplicitBuiltTool("fec").
		ImplicitBuiltTool("openssl").
		Implicit(stagingDirTimestamp).
		ImplicitDirectory(stagingDir).
		ImplicitBuiltTool("du").
		Output(output).
		Text(stagingDir.String())

	buildImageBuilder.Build("build_system_other", "build system other")

	symbolsZip := android.PathForModuleOut(ctx, "dexopt_symbols.zip")
	symbolsZipBuilder := android.NewRuleBuilder(pctx, ctx)
	symbolsZipBuilder.Command().
		BuiltTool("merge_zips").
		Output(symbolsZip).
		Inputs(allSymbolsZips)
	symbolsZipBuilder.Build("merge_dexopt_symbols", "merge dexopt symbols")

	fsInfo := FilesystemInfo{
		Output:              output,
		RootDir:             stagingDir,
		ModuleName:          ctx.ModuleName(),
		FilesystemConfig:    m.generateFilesystemConfig(ctx, stagingDir, stagingDirTimestamp, systemInfo.RebasedDir),
		PropFileForMiscInfo: m.buildPropFileForMiscInfo(ctx, systemInfo),
		InstalledFilesDepSet: depset.New(
			depset.POSTORDER,
			[]InstalledFilesStruct{buildInstalledFiles(ctx, "system-other", stagingDir, stagingDir)},
			nil,
		),
		FullInstallPaths: fullInstallPaths,
		RootDirTimestamp: stagingDirTimestamp,
	}
	android.SetProvider(ctx, FilesystemProvider, fsInfo)

	ctx.SetOutputFiles(android.Paths{output}, "")
	ctx.CheckbuildFile(output)

	// Dump compliance metadata
	complianceMetadataInfo := ctx.ComplianceMetadataInfo()
	filesContained := make([]string, 0, len(fullInstallPaths))
	for _, file := range fullInstallPaths {
		filesContained = append(filesContained, file.FullInstallPath.String())
	}
	complianceMetadataInfo.SetFilesContained(filesContained)
	complianceMetadataInfo.SetPlatformGeneratedFiles(platformGenerated)

	ctx.SetOutputFiles(android.Paths{symbolsZip}, ".dexopt_symbols_zip")
	for name, zip := range stayInPartitionZips {
		ctx.SetOutputFiles(android.Paths{zip}, "."+name+"_dexopt_artifacts_zip")
	}
}

func (s *systemOtherDex2oatImage) generateFilesystemConfig(ctx android.ModuleContext, stagingDir android.WritableDirectoryPath, stagingDirTimestamp android.Path, systemRebasedDir android.WritableDirectoryPath) android.Path {
	out := android.PathForModuleOut(ctx, "filesystem_config.txt")
	buildFsConfig(ctx, fsConfigParams{
		rootDir:             stagingDir.String(),
		stagingDir:          stagingDir,
		prefix:              "system/",
		productOut:          systemRebasedDir.String(),
		stagingDirTimestamp: stagingDirTimestamp,
		output:              out,
	})
	return out
}

func (f *systemOtherDex2oatImage) buildPropFileForMiscInfo(ctx android.ModuleContext, systemInfo FilesystemInfo) android.Path {
	var lines []string
	addStr := func(name string, value string) {
		lines = append(lines, fmt.Sprintf("%s=%s", name, value))
	}

	addStr("building_system_other_image", "true")

	if systemInfo.PartitionSize == nil {
		addStr("system_other_disable_sparse", "true")
	}
	if systemInfo.UseAvb {
		addStr("avb_system_other_hashtree_enable", "true")
		addStr("avb_system_other_algorithm", systemInfo.AvbAlgorithm)
		footerArgs := fmt.Sprintf("--hash_algorithm %s", systemInfo.AvbHashAlgorithm)
		// FIXME: Hardcode rollback index or read from vbmeta_system
		footerArgs += fmt.Sprintf(" --rollback_index %d", 0)
		addStr("avb_system_other_add_hashtree_footer_args", footerArgs)
		if systemInfo.AvbKey != nil {
			addStr("avb_system_other_key_path", systemInfo.AvbKey.String())
		}
	}

	sort.Strings(lines)

	propFile := android.PathForModuleOut(ctx, "prop_file")
	android.WriteFileRule(ctx, propFile, strings.Join(lines, "\n"))
	return propFile
}
