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

package filesystem

import (
	"path/filepath"
	"strings"

	"android/soong/android"

	"github.com/google/blueprint"
	"github.com/google/blueprint/depset"
	"github.com/google/blueprint/proptools"
)

type DexoptMergerProperties struct {
	// The base filesystem image to merge dexopt artifacts into.
	Base_image *string

	// The zip file containing the dexopt artifacts to merge.
	Dexopt_artifacts_zip *string
}

type dexoptMerger struct {
	android.ModuleBase
	properties DexoptMergerProperties

	output       android.Path
	fsInfo       FilesystemInfo
	fileListFile android.Path
}

// android_filesystem_dexopt_merger takes a base filesystem image and merges dexopt
// artifacts (like .odex, .vdex, and .art files) into it. This is used in the
// build-time dexopt flow to incorporate compilation results back into the final
// partition images without requiring a full rebuild of the partition.
func DexoptMergerFactory() android.Module {
	module := &dexoptMerger{}
	module.AddProperties(&module.properties)
	android.InitAndroidMultiTargetsArchModule(module, android.DeviceSupported, android.MultilibCommon)
	return module
}

var baseImageTag = struct {
	blueprint.BaseDependencyTag
	name string
}{name: "base_image"}

var dexoptArtifactsZipTag = struct {
	blueprint.BaseDependencyTag
	name string
}{name: "dexopt_artifacts_zip"}

func (m *dexoptMerger) DepsMutator(ctx android.BottomUpMutatorContext) {
	if m.properties.Base_image == nil {
		ctx.PropertyErrorf("base_image", "must be set")
	} else {
		ctx.AddDependency(ctx.Module(), baseImageTag, *m.properties.Base_image)
	}

	if m.properties.Dexopt_artifacts_zip == nil {
		ctx.PropertyErrorf("dexopt_artifacts_zip", "must be set")
	} else {
		// Expecting a tag like ":orchestrator{.system_dexopt_artifacts_zip}"
		android.ExtractSourcesDeps(ctx, []string{*m.properties.Dexopt_artifacts_zip})
	}

	ctx.AddHostToolDependencies("fsck.erofs", "build_image", "fec", "zipsync", "avbtool", "avb_openssl", "fileslist", "fs_config")
}

func (m *dexoptMerger) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	var baseFsInfo FilesystemInfo
	var basePartitionType string
	var baseVbmetaInfo vbmetaPartitionInfo
	var hasVbmetaInfo bool

	ctx.VisitDirectDepsProxy(func(dep android.ModuleProxy) {
		tag := ctx.OtherModuleDependencyTag(dep)
		if tag == baseImageTag {
			if fsInfo, ok := android.OtherModuleProvider(ctx, dep, FilesystemProvider); ok {
				baseFsInfo = fsInfo
			}
			if ptInfo, ok := android.OtherModuleProvider(ctx, dep, android.PartitionTypeInfoProvider); ok {
				basePartitionType = ptInfo.PartitionType
			}
			if vbmetaInfo, ok := android.OtherModuleProvider(ctx, dep, vbmetaPartitionProvider); ok {
				baseVbmetaInfo = vbmetaInfo
				hasVbmetaInfo = true
			}
		}
	})

	dexoptArtifactsZip := android.PathForModuleSrc(ctx, proptools.String(m.properties.Dexopt_artifacts_zip))

	output := android.PathForModuleOut(ctx, baseFsInfo.PartitionName+".img")
	m.output = output

	stagingDirBuilder := android.NewRuleBuilder(pctx, ctx) // for build_image
	stagingDir := android.PathForModuleOutDir(ctx, baseFsInfo.PartitionName)
	stagingDirTimestamp := android.PathForModuleOut(ctx, baseFsInfo.PartitionName+".timestamp")
	stagingDirBuilder.Command().
		BuiltTool("rm").
		Text("-rf").
		Text(stagingDir.String())
	stagingDirBuilder.Command().
		BuiltTool("mkdir").
		Text("-p").
		Text(stagingDir.String()).
		ImplicitDirectoryOutput(stagingDir)

	// Copy the base image's root dir to the staging dir
	if baseFsInfo.RootDirTimestamp != nil {
		stagingDirBuilder.Command().
			BuiltTool("cp").
			Flag("-a").
			Text(baseFsInfo.RootDir.String() + "/.").
			Text(stagingDir.String()).
			Implicit(baseFsInfo.RootDirTimestamp).
			ImplicitDirectory(baseFsInfo.RootDir)
	} else {
		ctx.PropertyErrorf("base_image", "dep %q must provide staging dir", baseFsInfo.ModuleName)
		return
	}

	// Merge dexopt artifacts
	rebasedDir := stagingDir
	if baseFsInfo.PartitionName == "system" {
		rebasedDir = stagingDir.Join(ctx, "system")
	}
	stagingDirBuilder.Command().
		BuiltTool("zipsync").
		FlagWithArg("-d ", rebasedDir.String()).
		Flag("--keep-existing-files").
		Input(dexoptArtifactsZip)

	stagingDirBuilder.Command().BuiltTool("touch").Output(stagingDirTimestamp)
	stagingDirBuilder.Build("staging_dir_timestamp", "staging_dir_timestamp")

	// Repack using build_image
	fec := ctx.Config().HostToolPath(ctx, "fec")
	pathToolDirs := []string{filepath.Dir(fec.String())}

	imageBuilder := android.NewRuleBuilder(pctx, ctx)
	imageBuilder.Command().
		Textf("PATH=%s:$PATH", strings.Join(pathToolDirs, ":")).
		BuiltTool("build_image").
		ImplicitBuiltTool("avbtool").
		ImplicitBuiltTool("avb_openssl").
		ImplicitBuiltTool("du").
		Text(stagingDir.String()).
		Input(baseFsInfo.BuildImagePropFile).
		Implicits(baseFsInfo.BuildImagePropFileDeps).
		ImplicitBuiltTool("fec").
		Output(output).
		Text(stagingDir.String()).
		ImplicitDirectory(stagingDir)

	imageBuilder.Build("dexopt_merger", "merge dexopt artifacts into "+baseFsInfo.PartitionName)

	fileListFile := android.PathForModuleOut(ctx, "fileList")
	fileListBuilder := android.NewRuleBuilder(pctx, ctx)
	cmd := fileListBuilder.Command()
	// For system partition, rebasedDir is stagingDir/system. Running 'find' in rebasedDir
	// will miss root files (e.g. init.environ.rc) which are copied to the root of stagingDir.
	// To prevent this, we combine the base image's file list (which contains the root files)
	// with the newly found files in rebasedDir (which includes the merged dexopt files).
	if baseFsInfo.FileListFile != nil {
		cmd.Text("(").
			BuiltTool("cat").Input(baseFsInfo.FileListFile).
			Text("&& cd").Text(rebasedDir.String()).
			Text("&&").BuiltTool("find").Text(". -type f -o -type l |").
			BuiltTool("cut").Text("-c 3-) |").
			BuiltTool("sort").Text("-u >").
			Output(fileListFile)
	} else {
		cmd.Text("(").
			Text("cd").Text(rebasedDir.String()).
			Text("&&").BuiltTool("find").Text(". -type f -o -type l |").
			BuiltTool("cut").Text("-c 3- |").
			BuiltTool("sort").Text(") >").
			Output(fileListFile)
	}
	cmd.ImplicitDirectory(stagingDir)
	fileListBuilder.Build("dexopt_merger_file_list", "generate file list for "+baseFsInfo.PartitionName)

	// Re-export filesystem info
	fsInfo := baseFsInfo
	fsInfo.Output = output
	fsInfo.RootDir = stagingDir
	fsInfo.RootDirTimestamp = stagingDirTimestamp
	fsInfo.FileListFile = fileListFile
	if baseFsInfo.PartitionName == "system" {
		fsInfo.RebasedDir = stagingDir.Join(ctx, "system")
	} else {
		fsInfo.RebasedDir = stagingDir
	}
	fsInfo.FilesystemConfig = m.generateFilesystemConfig(ctx, fsInfo.RootDir, fsInfo.RebasedDir, baseFsInfo.PartitionName, stagingDirTimestamp)

	var partitionNameForInstalledFiles string
	switch baseFsInfo.PartitionName {
	case "system":
		partitionNameForInstalledFiles = ""
	default:
		partitionNameForInstalledFiles = baseFsInfo.PartitionName
	}

	installedFilesStruct := buildInstalledFiles(ctx, partitionNameForInstalledFiles, fsInfo.RootDir, fsInfo.RebasedDir)

	fsInfo.InstalledFilesDepSet = depset.New(
		depset.POSTORDER,
		[]InstalledFilesStruct{installedFilesStruct},
		nil,
	)

	android.SetProvider(ctx, FilesystemProvider, fsInfo)
	android.SetProvider(ctx, android.PartitionTypeInfoProvider, android.PartitionTypeInfo{
		PartitionType: basePartitionType,
	})
	if hasVbmetaInfo {
		vbmetaInfo := baseVbmetaInfo
		vbmetaInfo.Output = output
		android.SetProvider(ctx, vbmetaPartitionProvider, vbmetaInfo)
	}

	ctx.InstallFile(android.PathForModuleInstall(ctx), output.Base(), output)
	ctx.SetOutputFiles([]android.Path{output}, "")

	m.fsInfo = fsInfo
	m.fileListFile = fileListFile
}

func (m *dexoptMerger) OutputPath() android.Path {
	return m.output
}

func (m *dexoptMerger) generateFilesystemConfig(ctx android.ModuleContext, rootDir android.WritableDirectoryPath, rebasedDir android.WritableDirectoryPath, partitionName string, rootdirTimestamp android.Path) android.Path {
	out := android.PathForModuleOut(ctx, "filesystem_config.txt")
	rootDirString := rootDir.String()
	prefix := partitionName + "/"
	if partitionName == "system" {
		rootDirString = rebasedDir.String()
	}
	productOut := rebasedDir.String()
	if partitionName != "system" {
		productOut = filepath.Dir(productOut)
	}
	buildFsConfig(ctx, fsConfigParams{
		rootDir:             rootDirString,
		stagingDir:          rootDir,
		prefix:              prefix,
		productOut:          productOut,
		stagingDirTimestamp: rootdirTimestamp,
		output:              out,
	})
	return out
}
