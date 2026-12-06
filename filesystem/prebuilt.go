// Copyright (C) 2025 The Android Open Source Project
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
	"android/soong/android"

	"github.com/google/blueprint/proptools"
)

type prebuiltFilesystemProperties struct {
	// The path to the prebuilt filesystem image.
	Src proptools.Configurable[string] `android:"path,arch_variant,replace_instead_of_append"`
}

type prebuiltFilesystem struct {
	filesystem

	prebuiltProperties prebuiltFilesystemProperties
}

func (p *prebuiltFilesystem) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	src := p.prebuiltProperties.Src.GetOrDefault(p.ConfigurableEvaluator(ctx), "")
	input := android.PathForModuleSrc(ctx, src)
	rootDir := android.PathForModuleOutDir(ctx, p.rootDirString())
	output := android.PathForModuleOut(ctx, p.installFileName())
	p.output = output
	rebasedDir := rootDir
	if p.partitionName() == "system" {
		rebasedDir = rebasedDir.Join(ctx, "system")
	}

	// TODO: implement FilesystemInfo correctly to replace entire android_filesystem.

	builder := android.NewRuleBuilder(pctx, ctx)
	rootdirTimestamp := android.PathForModuleOut(ctx, p.rootDirString()+".timestamp")

	switch p.fsType(ctx) {
	case rawType:
		fsInfo := FilesystemInfo{
			ModuleName:       ctx.ModuleName(),
			PartitionName:    p.partitionName(),
			Output:           output,
			SignedOutputPath: p.SignedOutputPath(),
			NoFlashall:       proptools.Bool(p.properties.No_flashall),
			Prebuilt:         true,
		}
		android.SetProvider(ctx, FilesystemProvider, fsInfo)
		ctx.Build(pctx, android.BuildParams{
			Rule:        android.CpRule,
			Description: "install raw prebuilt partition image",
			Output:      output,
			Input:       input,
		})
		return
	case erofsType:
		builder.Command().BuiltTool("rm").Flag("-rf").Text(rootDir.String())
		builder.Command().BuiltTool("fsck.erofs").Textf("--extract=%s", rootDir.String()).Input(input).ImplicitDirectoryOutput(rootDir)
	case ext4Type:
		builder.Command().BuiltTool("rm").Flag("-rf").Text(rootDir.String())
		builder.Command().BuiltTool("mkdir").Flag("-p").Text(rootDir.String())
		builder.Command().BuiltTool("debugfs").
			Flag("-R").
			Textf("'rdump / %s'", rootDir.String()).
			Input(input).ImplicitDirectoryOutput(rootDir)
	default:
		ctx.ModuleErrorf("prebuilt filesystem only supports erofs, ext4, and raw but was %q", p.fsType(ctx).String())
		return
	}

	builder.Command().BuiltTool("touch").Output(rootdirTimestamp)

	apexKeys := android.PathForModuleOut(ctx, "apexkeys.txt")
	builder.Command().
		Text("for f in $(").BuiltTool("find").Text(rootDir.String()).Text("-name \"*.apex\" -o -name \"*.capex\" |").BuiltTool("sort").Text("); do").
		Text("name=$(").BuiltTool("basename").Text("$f); case \"$name\" in *.capex) name=\"${name%.capex}.apex\" ;; esac;").
		Text("echo \"name=\\\"$name\\\" public_key=\\\"PRESIGNED\\\" private_key=\\\"PRESIGNED\\\" container_certificate=\\\"PRESIGNED\\\" container_private_key=\\\"PRESIGNED\\\" partition=\\\"" + p.partitionName() + "\\\"\"").
		Text("; done >").Output(apexKeys)

	builder.Build("unpack_prebuilt_filesystem", "unpacking prebuilt filesystem image")

	var dexoptSourceZip android.WritablePath

	if ctx.Config().UseBuildTimeDexopt() {
		dexoptSourceZip = android.PathForModuleOut(ctx, "dexopt_source_zip")
		fileList := android.PathForModuleOut(ctx, "dexopt_files.list")

		zipBuilder := android.NewRuleBuilder(pctx, ctx)
		zipBuilder.Command().
			BuiltTool("find").Text("-L").
			Text(rebasedDir.String()).
			Text("-type f \\(").
			Text("  -path '*/app/*.apk' -o -path '*/priv-app/*.apk'").
			Text("-o -name '*.jar' -o -name '*.prof'").
			Text("-o -name '*.vdex' -o -name '*.oat' -o -name '*.art'").
			Text("-o -path '*/apex/*.apex' -o -path '*/apex/*.capex'").
			Text("-o -path '*/etc/permissions/*.xml' -o -path '*/etc/classpaths/*.pb'").
			Text("-o -path '*/etc/dexpreopt_config.json' -o -name '*.prop'").
			Text("\\) 2>/dev/null |").BuiltTool("sort").Text(">").
			Output(fileList).
			Implicit(rootdirTimestamp).
			ImplicitDirectory(rootDir)
		zipBuilder.Command().
			BuiltTool("soong_zip").
			FlagWithArg("-symlinks=", "false").
			FlagWithOutput("-o ", dexoptSourceZip).
			FlagWithArg("-C ", rebasedDir.String()).
			FlagWithInput("-l ", fileList).
			ImplicitDirectory(rootDir)
		zipBuilder.Build("dexopt_source_zip", "Create dexopt source zip")
	}

	android.SetProvider(ctx, ApexKeyPathInfoProvider, ApexKeyPathInfo{
		ApexKeyPath: apexKeys,
	})

	fsInfo := FilesystemInfo{
		ModuleName:       ctx.ModuleName(),
		PartitionName:    p.partitionName(),
		RootDir:          rootDir,
		RebasedDir:       rebasedDir,
		Output:           p.OutputPath(),
		SignedOutputPath: p.SignedOutputPath(),
		DexoptSourceZip:  dexoptSourceZip,
		RootDirTimestamp: rootdirTimestamp,
		NoFlashall:       proptools.Bool(p.properties.No_flashall),
		Prebuilt:         true,
	}
	android.SetProvider(ctx, FilesystemProvider, fsInfo)

	ctx.Build(pctx, android.BuildParams{
		Rule:               android.CpRule,
		Description:        "install prebuilt filesystem",
		Output:             output,
		Input:              input,
		Implicit:           rootdirTimestamp,
		DirectoryImplicits: android.DirectoryPaths{rootDir},
	})
}

func (p *prebuiltFilesystem) DepsMutator(ctx android.BottomUpMutatorContext) {
	p.filesystem.DepsMutator(ctx)
	if p.fsType(ctx) != rawType {
		ctx.AddHostToolDependencies("fsck.erofs", "debugfs", "soong_zip")
	}
}

func PrebuiltFilesystemFactory() android.Module {
	module := &prebuiltFilesystem{}
	module.filesystemBuilder = module
	module.AddProperties(&module.prebuiltProperties)
	initBaseFilesystemModule(module, &module.filesystem)
	return module
}
