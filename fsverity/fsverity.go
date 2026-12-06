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

package fsverity

import (
	"path/filepath"

	"android/soong/android"

	"github.com/google/blueprint"
	"github.com/google/blueprint/proptools"
)

var pctx = android.NewPackageContext("android/soong/fsverity")

func init() {
	pctx.Import("android/soong/android")
}

var (
	fsverityMetadataGenerator = pctx.HostTool("fsverity_metadata_generator")
	fsverityManifestGenerator = pctx.HostTool("fsverity_manifest_generator")
	fsverity                  = pctx.HostTool("fsverity")

	buildFsverityMeta = pctx.AndroidStaticRule("build_fsverity_meta", blueprint.RuleParams{
		Command2: blueprint.NewCommand(fsverityMetadataGenerator, ` --fsverity-path `, fsverity, ` --signature none --hash-alg sha256 --output $out $in`),
	})
	buildFsverityManifest = pctx.AndroidStaticRule("build_fsverity_manifest", blueprint.RuleParams{
		Command2: blueprint.NewCommand(fsverityManifestGenerator, ` --fsverity-path `, fsverity, ` --output $out @$in`),
	})
)

func BuildManifest(ctx android.ModuleContext, outputPath android.WritablePath, input android.Path, implicits android.Paths) {
	ctx.Build(pctx, android.BuildParams{
		Rule:      buildFsverityManifest,
		Input:     input,
		Implicits: implicits,
		Output:    outputPath,
	})
}

type FsverityProperties struct {
	// Patterns of files for fsverity metadata generation.  For each matched file, a .fsv_meta file
	// will be generated and included to the filesystem image.
	// etc/security/fsverity/BuildManifest.apk will also be generated which contains information
	// about generated .fsv_meta files.
	Inputs proptools.Configurable[[]string]

	// APK libraries to link against, for etc/security/fsverity/BuildManifest.apk
	Libs proptools.Configurable[[]string] `android:"path"`
}

func (p *FsverityProperties) FsverityEnabled(ctx android.ModuleContext) bool {
	return len(p.Inputs.GetOrDefault(ctx, nil)) > 0
}

type FsverityInput struct {
	SrcPath          android.Path
	SymlinkTarget    string
	RelPathInPackage string
}

// Mapping of a given fsverity file, which may be a real file or a symlink, and the on-device
// path it should have relative to the filesystem root.
type FsveritySrcDest struct {
	Src  android.Path
	Dest string
}

// BuildFsverityMetadataFiles generates .fsv_meta files for inputs.
// It returns:
//   - destFiles: The paths of the metadata files copied inside the staging directory (outDir).
//     These are used for staging directory entry list tracking.
//   - intermediateFiles: The paths of the original generated metadata files (outside outDir).
//     These must be used as SourcePath for installation copy rules to prevent
//     Siso directory ownership conflicts and dangling Ninja dependencies.
//   - fileSpecs: Specs for the files.
func BuildFsverityMetadataFiles(
	ctx android.ModuleContext,
	builder *android.RuleBuilder,
	inputs []FsverityInput,
	outDir android.WritableDirectoryPath,
	props FsverityProperties,
) (destFiles android.Paths, intermediateFiles android.Paths, fileSpecs []FsveritySrcDest) {
	match := func(path string) bool {
		inputs := props.Inputs.GetOrDefault(ctx, nil)
		for _, pattern := range inputs {
			if matched, err := filepath.Match(pattern, path); matched {
				return true
			} else if err != nil {
				ctx.PropertyErrorf("fsverity.inputs", "bad pattern %q", pattern)
				return false
			}
		}
		return false
	}

	// generate .fsv_meta
	for _, input := range inputs {
		if !match(input.RelPathInPackage) {
			continue
		}

		rel := input.RelPathInPackage + ".fsv_meta"
		outPath := android.PathForModuleOut(ctx, "fsverity/meta_files", rel)
		var destPath android.WritablePath
		destPath = outDir.JoinFile(ctx, rel)

		if input.SrcPath != nil {
			// srcPath is copied by CopySpecsToDir()
			ctx.Build(pctx, android.BuildParams{
				Rule:   buildFsverityMeta,
				Input:  input.SrcPath,
				Output: outPath,
			})
			if builder != nil && destPath.String() != "" {
				builder.Command().Text("mkdir -p").Text(filepath.Dir(destPath.String()))
				// Copy to staging directory. We use Text(destPath.String()) instead of Output(destPath)
				// to prevent declaring the staging path as a separate output in Siso. Declaring a file
				// output inside a directory output (the staging directory tree) is forbidden by Siso's
				// directory ownership rules.
				builder.Command().Textf("cp").Input(outPath).Text(destPath.String())
				destFiles = append(destFiles, destPath)
			} else {
				destFiles = append(destFiles, outPath)
			}
			intermediateFiles = append(intermediateFiles, outPath)
			fileSpecs = append(fileSpecs, FsveritySrcDest{
				Src:  input.SrcPath,
				Dest: input.RelPathInPackage,
			})
		} else if input.SymlinkTarget != "" {
			target := input.SymlinkTarget + ".fsv_meta"
			ctx.Build(pctx, android.BuildParams{
				Rule:   android.Symlink,
				Output: outPath,
				Args: map[string]string{
					"fromPath": target,
				},
			})
			if builder != nil && destPath.String() != "" {
				builder.Command().Text("mkdir -p").Text(filepath.Dir(destPath.String()))
				// Copy to staging directory without declaring destPath as a Siso output (see comment in the file branch above).
				builder.Command().
					Textf("cp").
					Flag(ctx.Config().CpPreserveSymlinksFlags()).
					Input(outPath).
					Text(destPath.String())
			}
			destFiles = append(destFiles, destPath)
			intermediateFiles = append(intermediateFiles, outPath)
			// The fsverity manifest tool needs to actually look at the symlink. But symlink
			// packagingSpecs are not actually created on disk, at least until the staging dir is
			// built for the partition. Create a fake one now so the tool can see it.
			realizedSymlink := android.PathForModuleOut(ctx, "fsverity/realized_symlinks", input.RelPathInPackage)
			ctx.Build(pctx, android.BuildParams{
				Rule:   android.Symlink,
				Output: realizedSymlink,
				Args: map[string]string{
					"fromPath": input.SymlinkTarget,
				},
			})
			fileSpecs = append(fileSpecs, FsveritySrcDest{
				Src:  realizedSymlink,
				Dest: input.RelPathInPackage,
			})
		} else {
			ctx.ModuleErrorf("Expected a file or symlink for fsverity input")
		}
	}
	return destFiles, intermediateFiles, fileSpecs
}
