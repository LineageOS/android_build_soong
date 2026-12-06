package filesystem

import (
	"android/soong/android"

	"github.com/google/blueprint"
	"github.com/google/blueprint/proptools"
)

type desktopRecoveryImageDep struct {
	blueprint.BaseDependencyTag
	name string
}

var (
	recoveryMediaDep       = desktopRecoveryImageDep{name: "recovery_media"}
	recoveryMediaRcDep     = desktopRecoveryImageDep{name: "recovery_media_rc"}
	cgptDep                = desktopRecoveryImageDep{name: "cgpt"}
	dmctlDep               = desktopRecoveryImageDep{name: "dmctl"}
	partitionCommonDep     = desktopRecoveryImageDep{name: "partition_common"}
	partitionScriptDep     = desktopRecoveryImageDep{name: "partition_script"}
	partitionCommonCgptDep = desktopRecoveryImageDep{name: "partition_common_cgpt"}
)

type DesktopRecoveryImageProperties struct {
	Firmware_module *string `android:"path"`
	Recovery_kernel *string `android:"path"`
	Algorithm       *string
	Key             *string `android:"path"`
	Rollback_index  *string
	Partitions      DesktopPartitionsProperties
	Partition_image *string `android:"path"`
	Out             *string
	Experimental    *bool
}

type desktopRecoveryImage struct {
	android.ModuleBase
	properties DesktopRecoveryImageProperties
}

func DesktopRecoveryImageFactory() android.Module {
	module := &desktopRecoveryImage{}
	android.InitAndroidArchModule(module, android.DeviceSupported, android.MultilibFirst)
	module.AddProperties(&module.properties)
	return module
}

func (p *desktopRecoveryImage) DepsMutator(ctx android.BottomUpMutatorContext) {
	ctx.AddHostToolDependencies("pack_image", "sbox", "desktop_recovery_kernel_builder")
	if p.properties.Recovery_kernel == nil {
		ctx.AddHostToolDependencies("desktop_recovery_kernel_builder")
		ctx.AddDependency(ctx.Module(), recoveryMediaDep, "recovery_media")
		ctx.AddDependency(ctx.Module(), recoveryMediaRcDep, "recovery_media_init_rc_config")
		ctx.AddDependency(ctx.Module(), dmctlDep, "dmctl")

		vendorVariations := append(ctx.Target().Variations(), blueprint.Variation{
			Mutator:   "image",
			Variation: android.VendorVariation,
		})
		ctx.AddFarVariationDependencies(vendorVariations, cgptDep, "cgpt")
		ctx.AddFarVariationDependencies(vendorVariations, partitionCommonDep, "partition-common-device")
		ctx.AddFarVariationDependencies(vendorVariations, partitionScriptDep, "partition-script-device")
		ctx.AddFarVariationDependencies(vendorVariations, partitionCommonCgptDep, "partition-common-cgpt-device")
	}
}

func (p *desktopRecoveryImage) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	if p.properties.Firmware_module == nil ||
		proptools.String(p.properties.Firmware_module) == "" ||
		p.properties.Out == nil ||
		*p.properties.Out == "" {
		ctx.PropertyErrorf("firmware_module/out", "must be specified")
		return
	}
	if p.properties.Algorithm == nil || *p.properties.Algorithm == "" {
		ctx.PropertyErrorf("algorithm", "must be specified")
		return
	}
	if p.properties.Key == nil || *p.properties.Key == "" {
		ctx.PropertyErrorf("key", "must be specified")
		return
	}

	var vendorBootPath, vbmetaPath android.Path
	if p.properties.Partitions.Vendor_boot != nil && *p.properties.Partitions.Vendor_boot != "" {
		vendorBootPath = android.PathForModuleSrc(ctx, *p.properties.Partitions.Vendor_boot)
	}
	if p.properties.Partitions.Vbmeta != nil && *p.properties.Partitions.Vbmeta != "" {
		vbmetaPath = android.PathForModuleSrc(ctx, *p.properties.Partitions.Vbmeta)
	}
	if vendorBootPath == nil || vbmetaPath == nil {
		ctx.PropertyErrorf("partitions", "missing vendor_boot or vbmeta target")
		return
	}

	sboxOutDir := android.PathForModuleOut(ctx, "sbox")
	manifestPath := android.PathForModuleOut(ctx, "recovery.sbox.textproto")
	builder := android.NewRuleBuilder(pctx, ctx).Sbox(sboxOutDir, manifestPath)

	firmwarePath := android.PathForModuleSrc(ctx, proptools.String(p.properties.Firmware_module))
	outPath := sboxOutDir.Join(ctx, proptools.String(p.properties.Out))
	packedImage := sboxOutDir.Join(ctx, "android-desktop_recovery_image.bin")
	var recoveryKernelOut android.WritablePath
	if p.properties.Recovery_kernel != nil {
		recoveryKernelPath := android.PathForModuleSrc(ctx, proptools.String(p.properties.Recovery_kernel))
		recoveryKernelOut = sboxOutDir.Join(ctx, "recovery-kernel")
		cmd := builder.Command()
		cmd.Text("cp").Input(recoveryKernelPath).Output(recoveryKernelOut)
	} else {
		recoveryKernelOut = sboxOutDir.Join(ctx, "recovery-kernel")

		buildNumberFile := ctx.Config().BuildNumberFile(ctx)
		buildDateFile := android.PathForArbitraryOutput(ctx, "build_date.txt")

		cmd := builder.Command()
		cmd.BuiltTool("desktop_recovery_kernel_builder").
			FlagWithArg("--out_dir=", cmd.PathForOutput(sboxOutDir)).
			FlagWithOutput("--output_kernel=", recoveryKernelOut).
			FlagWithInput("--avb_key=", android.PathForModuleSrc(ctx, *p.properties.Key)).
			FlagWithArg("--algorithm=", *p.properties.Algorithm).
			FlagWithInput("--build_number_file=", buildNumberFile).
			FlagWithInput("--build_date_file=", buildDateFile)

		if p.properties.Rollback_index != nil && *p.properties.Rollback_index != "" {
			cmd.FlagWithArg("--rollback_index=", *p.properties.Rollback_index)
		}

		if p.properties.Partitions.Boot != nil && *p.properties.Partitions.Boot != "" {
			cmd.FlagWithInput("--boot_image=", android.PathForModuleSrc(ctx, *p.properties.Partitions.Boot))
		}
		if p.properties.Partitions.Init_boot != nil && *p.properties.Partitions.Init_boot != "" {
			cmd.FlagWithInput("--init_boot_image=", android.PathForModuleSrc(ctx, *p.properties.Partitions.Init_boot))
		}
		if p.properties.Partitions.Vendor_boot != nil && *p.properties.Partitions.Vendor_boot != "" {
			cmd.FlagWithInput("--vendor_boot_image=", android.PathForModuleSrc(ctx, *p.properties.Partitions.Vendor_boot))
		}
		if p.properties.Partitions.Pvmfw != nil && *p.properties.Partitions.Pvmfw != "" {
			cmd.FlagWithInput("--pvmfw_image=", android.PathForModuleSrc(ctx, *p.properties.Partitions.Pvmfw))
		}
		if p.properties.Partitions.Dtbo != nil && *p.properties.Partitions.Dtbo != "" {
			cmd.FlagWithInput("--dtbo_image=", android.PathForModuleSrc(ctx, *p.properties.Partitions.Dtbo))
		}

		getDepOutput := func(name string, tag blueprint.DependencyTag) android.Path {
			dep := ctx.GetDirectDepProxyWithTag(name, tag)
			if dep.IsNil() {
				ctx.ModuleErrorf("Missing dependency %q", name)
				return nil
			}
			outputs := android.OutputFilesForModule(ctx, dep, "")
			if len(outputs) == 0 {
				ctx.ModuleErrorf("Dependency %q has no outputs", name)
				return nil
			}
			return outputs[0]
		}
		recoveryMediaBin := getDepOutput("recovery_media", recoveryMediaDep)
		recoveryMediaRc := getDepOutput("recovery_media_init_rc_config", recoveryMediaRcDep)
		cgpt := getDepOutput("cgpt", cgptDep)
		dmctl := getDepOutput("dmctl", dmctlDep)
		partitionCommon := getDepOutput("partition-common-device", partitionCommonDep)
		partitionScript := getDepOutput("partition-script-device", partitionScriptDep)
		partitionCommonCgpt := getDepOutput("partition-common-cgpt-device", partitionCommonCgptDep)

		if ctx.Failed() {
			return
		}

		cmd.FlagWithInput("--recovery_media_bin=", recoveryMediaBin).
			FlagWithInput("--recovery_media_rc=", recoveryMediaRc).
			FlagWithInput("--cgpt=", cgpt).
			FlagWithInput("--dmctl=", dmctl).
			FlagWithInput("--partition_common=", partitionCommon).
			FlagWithInput("--partition_script=", partitionScript).
			FlagWithInput("--partition_common_cgpt=", partitionCommonCgpt)
	}

	// Command: Run pack_image to generate final recovery image
	cmd := builder.Command()
	cmd.BuiltTool("pack_image").
		FlagWithArg("--out_dir=", cmd.PathForOutput(sboxOutDir)).
		Flag("--noarchive").
		Flag("--recovery")

	if proptools.Bool(p.properties.Experimental) {
		cmd.Flag("--experimental")
	}

	cmd.FlagWithInput("--firmware ", firmwarePath)

	p.properties.Partitions.AddFlagsToCommand(ctx, cmd)

	if p.properties.Partition_image != nil && *p.properties.Partition_image != "" {
		cmd.FlagWithInput("--partition-image ", android.PathForModuleSrc(ctx, *p.properties.Partition_image))
	}

	// Declare recovery kernel output from step 1 as input for step 2
	cmd.Implicit(recoveryKernelOut)

	if proptools.String(p.properties.Out) != "android-desktop_recovery_image.bin" {
		cmd.ImplicitOutput(packedImage)
		cmd = builder.Command()
		cmd.Text("mv").Input(packedImage).Output(outPath)
	} else {
		cmd.ImplicitOutput(outPath)
	}

	builder.Build("desktop_recovery_image", "Build desktop recovery image")
	ctx.SetOutputFiles(android.Paths{outPath}, "")
}
