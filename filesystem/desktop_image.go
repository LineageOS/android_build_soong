package filesystem

import (
	"android/soong/android"

	"github.com/google/blueprint/proptools"
)

// Note: pctx is declared in build/soong/filesystem/filesystem.go

type DesktopPartitionsProperties struct {
	Boot              *string  `android:"path"`
	Vendor_boot       *string  `android:"path"`
	Vbmeta            *string  `android:"path"`
	Super             *string  `android:"path"`
	Init_boot         *string  `android:"path"`
	Pvmfw             *string  `android:"path"`
	Dtbo              *string  `android:"path"`
	Esp               *string  `android:"path"`
	Ota_recovery      *string  `android:"path"`
	Custom_partitions []string `android:"path"`
}

func (p *DesktopPartitionsProperties) AddFlagsToCommand(ctx android.ModuleContext, cmd *android.RuleBuilderCommand) {
	addPartitionFlag := func(flagFileName string, srcPtr *string) {
		if srcPtr != nil && *srcPtr != "" {
			cmd.FlagWithInput("--partition "+flagFileName+":", android.PathForModuleSrc(ctx, *srcPtr))
		}
	}
	addPartitionFlag("super.img", p.Super)
	addPartitionFlag("boot.img", p.Boot)
	addPartitionFlag("init_boot.img", p.Init_boot)
	addPartitionFlag("vendor_boot.img", p.Vendor_boot)
	addPartitionFlag("vbmeta.img", p.Vbmeta)
	addPartitionFlag("pvmfw.img", p.Pvmfw)
	addPartitionFlag("dtbo.img", p.Dtbo)
	addPartitionFlag("esp.img", p.Esp)
	addPartitionFlag("ota_recovery_container.img", p.Ota_recovery)
	for _, customImg := range p.Custom_partitions {
		if customImg != "" {
			srcPath := android.PathForModuleSrc(ctx, customImg)
			partFileName := srcPath.Base()
			cmd.FlagWithInput("--partition "+partFileName+":", srcPath)
		}
	}
}

type DesktopImageModuleProperties struct {
	Type       *string
	Partitions DesktopPartitionsProperties
	Out        *string
}

type desktopImage struct {
	android.ModuleBase
	properties DesktopImageModuleProperties
}

func DesktopImageFactory() android.Module {
	module := &desktopImage{}
	android.InitAndroidArchModule(module, android.DeviceSupported, android.MultilibFirst)
	module.AddProperties(&module.properties)
	return module
}

func (p *desktopImage) DepsMutator(ctx android.BottomUpMutatorContext) {
	ctx.AddHostToolDependencies("sbox")
	if proptools.String(p.properties.Type) == "main" {
		ctx.AddHostToolDependencies("pack_image")
	} else if proptools.String(p.properties.Type) == "migration" {
		ctx.AddHostToolDependencies("pack_migration_image")
	}
}

func (p *desktopImage) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	if p.properties.Type == nil ||
		(*p.properties.Type != "main" && *p.properties.Type != "migration") ||
		p.properties.Out == nil ||
		*p.properties.Out == "" {
		ctx.PropertyErrorf("type/out", "invalid properties")
		return
	}
	sboxOutDir := android.PathForModuleOut(ctx, "sbox")
	manifestPath := android.PathForModuleOut(ctx, "desktop_image.sbox.textproto")
	builder := android.NewRuleBuilder(pctx, ctx).Sbox(sboxOutDir, manifestPath)

	cmd := builder.Command()
	if *p.properties.Type == "main" {
		cmd.BuiltTool("pack_image")
	} else {
		cmd.BuiltTool("pack_migration_image")
	}
	cmd.Flag("--noarchive")

	p.properties.Partitions.AddFlagsToCommand(ctx, cmd)

	outPath := sboxOutDir.Join(ctx, proptools.String(p.properties.Out))
	cmd.Flag("--out_dir").OutputDir().ImplicitOutput(outPath)

	builder.Build("desktop_image", "Build desktop image")
	ctx.SetOutputFiles(android.Paths{outPath}, "")
}
