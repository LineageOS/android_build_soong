package filesystem

import (
	"android/soong/android"

	"github.com/google/blueprint/proptools"
)

type DesktopInsecureRecoveryImageProperties struct {
	Base_recovery_image *string `android:"path"`
	Partitions          DesktopPartitionsProperties
	Debug_key           *string `android:"path"`
	Algorithm           *string
	Out                 *string
}

type desktopInsecureRecoveryImage struct {
	android.ModuleBase
	properties DesktopInsecureRecoveryImageProperties
}

func DesktopInsecureRecoveryImageFactory() android.Module {
	module := &desktopInsecureRecoveryImage{}
	android.InitAndroidArchModule(module, android.DeviceSupported, android.MultilibFirst)
	module.AddProperties(&module.properties)
	return module
}

func (p *desktopInsecureRecoveryImage) DepsMutator(ctx android.BottomUpMutatorContext) {
	ctx.AddHostToolDependencies("desktop_insecure_recovery_image_builder", "sbox")
}

func (p *desktopInsecureRecoveryImage) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	if p.properties.Base_recovery_image == nil ||
		p.properties.Debug_key == nil ||
		p.properties.Out == nil ||
		*p.properties.Out == "" {
		ctx.PropertyErrorf("base_recovery_image/debug_key/out", "must be specified")
		return
	}
	if p.properties.Algorithm == nil || *p.properties.Algorithm == "" {
		ctx.PropertyErrorf("algorithm", "must be specified")
		return
	}

	var vendorBootInput, vbmetaInput android.Path
	if p.properties.Partitions.Vendor_boot != nil && *p.properties.Partitions.Vendor_boot != "" {
		vendorBootInput = android.PathForModuleSrc(ctx, *p.properties.Partitions.Vendor_boot)
	}
	if p.properties.Partitions.Vbmeta != nil && *p.properties.Partitions.Vbmeta != "" {
		vbmetaInput = android.PathForModuleSrc(ctx, *p.properties.Partitions.Vbmeta)
	}
	if vendorBootInput == nil || vbmetaInput == nil {
		ctx.PropertyErrorf("partitions", "missing vendor_boot or vbmeta target")
		return
	}

	sboxOutDir := android.PathForModuleOut(ctx, "sbox")
	manifestPath := android.PathForModuleOut(ctx, "insecure_recovery.sbox.textproto")
	builder := android.NewRuleBuilder(pctx, ctx).Sbox(sboxOutDir, manifestPath)

	baseImgPath := android.PathForModuleSrc(ctx, proptools.String(p.properties.Base_recovery_image))
	var debugKeyPath android.Path
	debugKeyStr := proptools.String(p.properties.Debug_key)
	if android.SrcIsModule(debugKeyStr) != "" {
		debugKeyPath = android.PathForModuleSrc(ctx, debugKeyStr)
	} else {
		debugKeyPath = android.PathForSource(ctx, debugKeyStr)
	}
	outPath := sboxOutDir.Join(ctx, proptools.String(p.properties.Out))

	builder.Command().
		BuiltTool("desktop_insecure_recovery_image_builder").
		FlagWithInput("--base_image=", baseImgPath).
		FlagWithInput("--vendor_boot_image=", vendorBootInput).
		FlagWithInput("--vbmeta_image=", vbmetaInput).
		FlagWithInput("--debug_key=", debugKeyPath).
		FlagWithArg("--algorithm=", *p.properties.Algorithm).
		FlagWithOutput("--output_image=", outPath)

	builder.Build("desktop_insecure_recovery_image", "Build desktop insecure recovery image")
	ctx.SetOutputFiles(android.Paths{outPath}, "")
}
