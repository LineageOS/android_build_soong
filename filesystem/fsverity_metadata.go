// Copyright (C) 2024 The Android Open Source Project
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

package filesystem

import (
	"fmt"
	"path/filepath"
	"strings"

	"android/soong/android"
	javaconfig "android/soong/java/config"

	"android/soong/fsverity"
	"github.com/google/blueprint/proptools"
)

type fsverityProperties struct {
	// Patterns of files for fsverity metadata generation.  For each matched file, a .fsv_meta file
	// will be generated and included to the filesystem image.
	// etc/security/fsverity/BuildManifest.apk will also be generated which contains information
	// about generated .fsv_meta files.
	Inputs proptools.Configurable[[]string]

	// APK libraries to link against, for etc/security/fsverity/BuildManifest.apk
	Libs proptools.Configurable[[]string] `android:"path"`
}

// Mapping of a given fsverity file, which may be a real file or a symlink, and the on-device
// path it should have relative to the filesystem root.
type fsveritySrcDest struct {
	src  android.Path
	dest string
}

func (f *filesystem) writeManifestGeneratorListFile(
	ctx android.ModuleContext,
	outputPath android.WritablePath,
	matchedFiles []fsverity.FsveritySrcDest,
	rootDir android.WritableDirectoryPath,
	rebasedDir android.WritableDirectoryPath,
) []android.Path {
	prefix, err := filepath.Rel(rootDir.String(), rebasedDir.String())
	if err != nil {
		panic("rebasedDir should be relative to rootDir")
	}
	if prefix == "." {
		prefix = ""
	}
	if f.PartitionType() == "system_ext" {
		// Use the equivalent of $PRODUCT_OUT as the base dir.
		// This ensures that the paths in build_manifest.pb contain on-device paths
		// e.g. system_ext/framework/javalib.jar
		// and not framework/javalib.jar.
		//
		// Although base-dir is outside the rootdir provided for packaging, this action
		// is hermetic since it uses `manifestGeneratorListPath` to filter the files to be written to build_manifest.pb
		prefix = "system_ext"
	}

	var deps []android.Path
	var buf strings.Builder
	for _, spec := range matchedFiles {
		src := spec.Src.String()
		dst := filepath.Join(prefix, spec.Dest)
		if strings.Contains(src, ",") {
			ctx.ModuleErrorf("Path cannot contain a comma: %s", src)
		}
		if strings.Contains(dst, ",") {
			ctx.ModuleErrorf("Path cannot contain a comma: %s", dst)
		}
		buf.WriteString(src)
		buf.WriteString(",")
		buf.WriteString(dst)
		buf.WriteString("\n")
		deps = append(deps, spec.Src)
	}
	android.WriteFileRuleVerbatim(ctx, outputPath, buf.String())
	return deps
}

func (f *filesystem) buildFsverityMetadataFiles(
	ctx android.ModuleContext,
	builder *android.RuleBuilder,
	specs map[string]android.PackagingSpec,
	rootDir android.WritableDirectoryPath,
	rebasedDir android.WritableDirectoryPath,
	fullInstallPaths *[]FullInstallPathInfo,
	platformGeneratedFiles *[]string,
) {
	var inputs []fsverity.FsverityInput
	for _, relPath := range android.SortedKeys(specs) {
		ps := specs[relPath]
		inputs = append(inputs, fsverity.FsverityInput{
			SrcPath:          ps.SrcPath(),
			SymlinkTarget:    ps.SymlinkTarget(),
			RelPathInPackage: ps.RelPathInPackage(),
		})
	}

	// STEP 1: generate .fsv_meta
	destFiles, intermediateFiles, fsverityFileSpecs := fsverity.BuildFsverityMetadataFiles(ctx, builder, inputs, rebasedDir, f.properties.Fsverity)
	if len(destFiles) == 0 {
		return
	}
	for i, destPath := range destFiles {
		f.appendToEntry(ctx, destPath)

		rel, _ := filepath.Rel(rebasedDir.String(), destPath.String())
		// Decoupled installation source path:
		// We set SourcePath to intermediateFiles[i] (the original intermediate output file)
		// rather than destPath (the staging file). This ensures that downstream installation copy rules
		// depend on the intermediate files (which are valid explicit Ninja targets), bypassing the
		// staging directory tree. This resolves the conflict between Siso's strict directory ownership
		// rules and Soong's dangling Ninja dependency checks.
		fullInstallPath := android.PathForModuleInPartitionInstall(ctx, f.PartitionType(), rel)
		*fullInstallPaths = append(*fullInstallPaths, FullInstallPathInfo{
			SourcePath:      intermediateFiles[i],
			FullInstallPath: fullInstallPath,
		})
		*platformGeneratedFiles = append(*platformGeneratedFiles, fullInstallPath.String())
	}

	// STEP 2: generate signed BuildManifest.apk
	// STEP 2-1: generate build_manifest.pb
	manifestGeneratorListPath := android.PathForModuleOut(ctx, "fsverity/fsverity_manifest.list")
	manifestDeps := f.writeManifestGeneratorListFile(ctx, manifestGeneratorListPath, fsverityFileSpecs, rootDir, rebasedDir)
	manifestPbPath := android.PathForModuleOut(ctx, "fsverity/build_manifest.pb")
	fsverity.BuildManifest(ctx, manifestPbPath, manifestGeneratorListPath, manifestDeps)

	// STEP 2-2: generate BuildManifest.apk (unsigned)
	apkNameSuffix := ""
	if f.PartitionType() == "system_ext" {
		//https://source.corp.google.com/h/googleplex-android/platform/build/+/e392d2b486c2d4187b20a72b1c67cc737ecbcca5:core/Makefile;l=3410;drc=ea8f34bc1d6e63656b4ec32f2391e9d54b3ebb6b;bpv=1;bpt=0
		apkNameSuffix = "SystemExt"
	}
	apkPath := android.PathForModuleOut(ctx, "fsverity", fmt.Sprintf("BuildManifest%s.apk", apkNameSuffix))
	idsigPath := android.PathForModuleOut(ctx, "fsverity", fmt.Sprintf("BuildManifest%s.apk.idsig", apkNameSuffix))
	manifestTemplatePath := android.PathForSource(ctx, "system/security/fsverity/AndroidManifest.xml")
	libs := android.PathsForModuleSrc(ctx, f.properties.Fsverity.Libs.GetOrDefault(ctx, nil))

	minSdkVersion := ctx.Config().PlatformSdkCodename()
	if minSdkVersion == "REL" {
		minSdkVersion = ctx.Config().PlatformSdkVersion().String()
	}

	apkBuilder := android.NewRuleBuilder(pctx, ctx)

	// aapt2 doesn't support adding individual asset files. Create a temp directory to hold asset
	// files and pass it to aapt2.
	tmpAssetDir := android.PathForModuleOut(ctx, "fsverity/tmp_asset_dir")
	stagedManifestPbPath := tmpAssetDir.Join(ctx, "build_manifest.pb")
	apkBuilder.Command().BuiltTool("rm").Flag("-rf").Text(tmpAssetDir.String())
	apkBuilder.Command().BuiltTool("mkdir").Flag("-p").Text(tmpAssetDir.String())
	apkBuilder.Command().BuiltTool("cp").Input(manifestPbPath).Output(stagedManifestPbPath)

	unsignedApkCommand := apkBuilder.Command().
		BuiltTool("aapt2").
		Text("link").
		FlagWithOutput("-o ", apkPath).
		FlagWithArg("-A ", tmpAssetDir.String()).Implicit(stagedManifestPbPath)
	for _, lib := range libs {
		unsignedApkCommand.FlagWithInput("-I ", lib)
	}
	unsignedApkCommand.
		FlagWithArg("--min-sdk-version ", minSdkVersion).
		FlagWithArg("--version-code ", ctx.Config().PlatformSdkVersion().String()).
		FlagWithArg("--version-name ", ctx.Config().AppsDefaultVersionName()).
		FlagWithInput("--manifest ", manifestTemplatePath).
		Text(" --rename-manifest-package com.android.security.fsverity_metadata." + f.partitionName())

	// STEP 2-3: sign BuildManifest.apk
	pemPath, keyPath := ctx.Config().DefaultAppCertificate(ctx)
	apkBuilder.Command().
		// apksigner is a shell script that needs java and standard tools (dirname, basename) in PATH.
		// Prepend them to PATH so apksigner can find them in the minimal sandbox.
		Text("export PATH="+javaconfig.JavaToolchain(ctx).String()+":$PATH").
		Text("&&").
		BuiltTool("apksigner").
		Text("sign").
		FlagWithArg("--in ", apkPath.String()).
		FlagWithInput("--cert ", pemPath).
		FlagWithInput("--key ", keyPath).
		ImplicitOutput(idsigPath)
	apkBuilder.Build("fsverity_apk", "build fsverity apk")

	// STEP 2-4: Install the apk into the staging directory
	installedApkPath := rebasedDir.JoinFile(ctx, "etc", "security", "fsverity", fmt.Sprintf("BuildManifest%s.apk", apkNameSuffix))
	installedIdsigPath := rebasedDir.JoinFile(ctx, "etc", "security", "fsverity", fmt.Sprintf("BuildManifest%s.apk.idsig", apkNameSuffix))
	builder.Command().Text("mkdir -p").Text(filepath.Dir(installedApkPath.String()))
	builder.Command().Text("cp").Input(apkPath).Text(installedApkPath.String())
	builder.Command().Text("cp").Input(idsigPath).Text(installedIdsigPath.String())

	apkFullInstallPath := android.PathForModuleInPartitionInstall(ctx, f.PartitionType(), fmt.Sprintf("etc/security/fsverity/BuildManifest%s.apk", apkNameSuffix))
	*fullInstallPaths = append(*fullInstallPaths, FullInstallPathInfo{
		SourcePath:      apkPath,
		FullInstallPath: apkFullInstallPath,
	})

	f.appendToEntry(ctx, installedApkPath)

	idsigFullInstallPath := android.PathForModuleInPartitionInstall(ctx, f.PartitionType(), fmt.Sprintf("etc/security/fsverity/BuildManifest%s.apk.idsig", apkNameSuffix))
	*fullInstallPaths = append(*fullInstallPaths, FullInstallPathInfo{
		SourcePath:      idsigPath,
		FullInstallPath: idsigFullInstallPath,
	})

	f.appendToEntry(ctx, installedIdsigPath)
	*platformGeneratedFiles = append(*platformGeneratedFiles, apkFullInstallPath.String(), idsigFullInstallPath.String())
}
