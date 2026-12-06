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
	"fmt"
	"strings"

	"android/soong/android"

	"github.com/google/blueprint"
	"github.com/google/blueprint/proptools"
)

type provisionDepTag struct {
	blueprint.BaseDependencyTag
	name string
}

var (
	provisionVendorDevToolDepTag = provisionDepTag{name: "vendor_dev_tool"}
	provisionSystemDevToolDepTag = provisionDepTag{name: "system_dev_tool"}
	provisionDaemonDepTag        = provisionDepTag{name: "daemon"}
	provisionDaemonRcDepTag      = provisionDepTag{name: "daemon_rc"}
	provisionUiDepTag            = provisionDepTag{name: "ui"}
	provisionAlInstallDepTag     = provisionDepTag{name: "al_install"}
)

type DesktopProvisionImageProperties struct {
	Firmware_module    *string  `android:"path"`
	Vendor_ramdisk_src *string  `android:"path"`
	Fragments          []string `android:"path"`
	Out                *string

	Console_port                     *string
	Console_baud                     *string
	Board_mkbootimg_args             *string
	Board_vendor_boot_partition_size *string
	Avb_enable                       *bool
	Avb_key                          *string
	Avb_algorithm                    *string
	Avb_add_hash_footer_args         *string
	Provision_properties             []string

	Cmdline    []string `android:"arch_variant"`
	Bootconfig *string  `android:"path"`

	Partitions      DesktopPartitionsProperties
	Partition_image *string `android:"path"`

	// Dependencies
	Vendor_dev_tools []string
	System_dev_tools []string
	Daemon           *string
	Daemon_rc        *string
	Ui               *string
	Al_install       *string
}

type desktopProvisionImage struct {
	android.ModuleBase
	properties DesktopProvisionImageProperties
}

func DesktopProvisionImageFactory() android.Module {
	module := &desktopProvisionImage{}
	android.InitAndroidArchModule(module, android.DeviceSupported, android.MultilibFirst)
	module.AddProperties(&module.properties)
	return module
}

func (p *desktopProvisionImage) DepsMutator(ctx android.BottomUpMutatorContext) {
	ctx.AddHostToolDependencies("make_provision_ramdisk")
	ctx.AddHostToolDependencies("make_vendor_boot_provision")
	ctx.AddHostToolDependencies("make_provision_image")
	ctx.AddHostToolDependencies("pack_image", "sbox", "mkbootfs", "lz4", "mkbootimg", "avbtool", "mkfs.erofs")

	hostVariations := ctx.Config().BuildOSTarget.Variations()
	if p.properties.Al_install != nil {
		ctx.AddFarVariationDependencies(hostVariations, provisionAlInstallDepTag, *p.properties.Al_install)
	}

	vendorVariations := append(ctx.Target().Variations(), blueprint.Variation{
		Mutator:   "image",
		Variation: android.VendorVariation,
	})
	for _, tool := range p.properties.Vendor_dev_tools {
		ctx.AddFarVariationDependencies(vendorVariations, provisionVendorDevToolDepTag, tool)
	}

	for _, tool := range p.properties.System_dev_tools {
		ctx.AddDependency(ctx.Module(), provisionSystemDevToolDepTag, tool)
	}

	recoveryVariations := append(ctx.Target().Variations(), blueprint.Variation{
		Mutator:   "image",
		Variation: android.RecoveryVariation,
	})
	if p.properties.Daemon != nil {
		ctx.AddFarVariationDependencies(recoveryVariations, provisionDaemonDepTag, *p.properties.Daemon)
	}
	if p.properties.Daemon_rc != nil {
		ctx.AddFarVariationDependencies(recoveryVariations, provisionDaemonRcDepTag, *p.properties.Daemon_rc)
	}
	if p.properties.Ui != nil {
		ctx.AddFarVariationDependencies(recoveryVariations, provisionUiDepTag, *p.properties.Ui)
	}
}

func (p *desktopProvisionImage) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	if p.properties.Out == nil || *p.properties.Out == "" {
		ctx.PropertyErrorf("out", "must be specified")
		return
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

	var daemonBin android.Path
	if p.properties.Daemon != nil {
		daemonBin = getDepOutput(*p.properties.Daemon, provisionDaemonDepTag)
	}
	var daemonRc android.Path
	if p.properties.Daemon_rc != nil {
		daemonRc = getDepOutput(*p.properties.Daemon_rc, provisionDaemonRcDepTag)
	}
	var uiBin android.Path
	if p.properties.Ui != nil {
		uiBin = getDepOutput(*p.properties.Ui, provisionUiDepTag)
	}
	var alInstall android.Path
	if p.properties.Al_install != nil {
		alInstall = getDepOutput(*p.properties.Al_install, provisionAlInstallDepTag)
	}

	var devTools android.Paths
	for _, tool := range p.properties.Vendor_dev_tools {
		devTools = append(devTools, getDepOutput(tool, provisionVendorDevToolDepTag))
	}
	for _, tool := range p.properties.System_dev_tools {
		devTools = append(devTools, getDepOutput(tool, provisionSystemDevToolDepTag))
	}

	var avbKeyPath android.Path
	if p.properties.Avb_key != nil && *p.properties.Avb_key != "" {
		avbKeyStr := *p.properties.Avb_key
		if android.SrcIsModule(avbKeyStr) != "" {
			avbKeyPath = android.PathForModuleSrc(ctx, avbKeyStr)
		} else {
			avbKeyPath = android.PathForSource(ctx, avbKeyStr)
		}
	}

	if ctx.Failed() {
		return
	}

	sboxOutDir := android.PathForModuleOut(ctx, "sbox")
	manifestPath := android.PathForModuleOut(ctx, "provision.sbox.textproto")
	builder := android.NewRuleBuilder(pctx, ctx).Sbox(sboxOutDir, manifestPath)

	// Step 1: Build provision ramdisk
	provisionRamdisk := sboxOutDir.Join(ctx, "vendor_ramdisk.cpio.lz4") // Assume lz4 compression
	stagingDir := android.PathForModuleOut(ctx, "staging_ramdisk")

	ramdiskCmd := builder.Command()
	mkbootfsTool := ctx.Config().HostToolPath(ctx, "mkbootfs")
	lz4Tool := ctx.Config().HostToolPath(ctx, "lz4")

	compressCmd := fmt.Sprintf("%s -l -12 --content-size - -", ramdiskCmd.PathForTool(lz4Tool))
	decompressCmd := fmt.Sprintf("%s -d -c", ramdiskCmd.PathForTool(lz4Tool))

	ramdiskCmd.BuiltTool("make_provision_ramdisk").
		FlagWithOutput("--output ", provisionRamdisk).
		FlagWithArg("--staging_dir ", stagingDir.String()).
		FlagWithArg("--mkbootfs ", ramdiskCmd.PathForTool(mkbootfsTool)).
		FlagWithArg("--compress_cmd ", "'"+compressCmd+"'").
		FlagWithArg("--decompress_cmd ", "'"+decompressCmd+"'")

	if p.properties.Vendor_ramdisk_src != nil {
		ramdiskCmd.FlagWithInput("--vendor_ramdisk ", android.PathForModuleSrc(ctx, *p.properties.Vendor_ramdisk_src))
	}

	for _, frag := range p.properties.Fragments {
		ramdiskCmd.FlagWithInput("--ramdisk_fragments ", android.PathForModuleSrc(ctx, frag))
	}

	if daemonBin != nil {
		ramdiskCmd.FlagWithInput("--custom_provision_daemon_binary ", daemonBin)
	}
	if daemonRc != nil {
		ramdiskCmd.FlagWithInput("--custom_provision_daemon_rc ", daemonRc)
	}
	if uiBin != nil {
		ramdiskCmd.FlagWithInput("--custom_provision_ui_binary ", uiBin)
	}
	for _, tool := range devTools {
		if tool != nil {
			ramdiskCmd.FlagWithInput("--provision_dev_tools ", tool)
		}
	}
	if alInstall != nil {
		ramdiskCmd.FlagWithInput("--al_install ", alInstall)
	}

	if len(p.properties.Provision_properties) > 0 {
		ramdiskCmd.FlagWithArg("--provision_properties ", strings.Join(p.properties.Provision_properties, " "))
	}

	// Step 2: Build vendor_boot_provision.img
	vendorBootProvision := sboxOutDir.Join(ctx, "vendor_boot_provision.img")
	buildNumberFile := ctx.Config().BuildNumberFile(ctx)
	buildDateFile := android.PathForArbitraryOutput(ctx, "build_date.txt")

	vendorBootCmd := builder.Command()
	mkbootimgTool := ctx.Config().HostToolPath(ctx, "mkbootimg")
	avbtoolTool := ctx.Config().HostToolPath(ctx, "avbtool")
	vendorBootCmd.ImplicitTool(mkbootimgTool)
	vendorBootCmd.ImplicitTool(avbtoolTool)

	vendorBootCmd.BuiltTool("make_vendor_boot_provision").
		FlagWithOutput("--output ", vendorBootProvision).
		FlagWithArg("--mkbootimg ", vendorBootCmd.PathForTool(mkbootimgTool)).
		FlagWithArg("--avbtool ", vendorBootCmd.PathForTool(avbtoolTool)).
		FlagWithInput("--vendor_ramdisk ", provisionRamdisk).
		FlagWithInput("--build_number_file ", buildNumberFile).
		FlagWithInput("--build_datetime_file ", buildDateFile)

	if p.properties.Bootconfig != nil && *p.properties.Bootconfig != "" {
		vendorBootCmd.FlagWithInput("--bootconfig ", android.PathForModuleSrc(ctx, *p.properties.Bootconfig))
	}

	if len(p.properties.Cmdline) > 0 {
		cmdlineStr := strings.Join(p.properties.Cmdline, " ")
		bootimageArgs := fmt.Sprintf("--vendor_cmdline %q", cmdlineStr)
		vendorBootCmd.FlagWithArg("--bootimage_args ", proptools.ShellEscapeIncludingSpaces(bootimageArgs))
	}

	if p.properties.Console_port != nil && *p.properties.Console_port != "" {
		vendorBootCmd.FlagWithArg("--console_port ", *p.properties.Console_port)
		consoleBaud := "115200n8"
		if p.properties.Console_baud != nil && *p.properties.Console_baud != "" {
			consoleBaud = *p.properties.Console_baud
			vendorBootCmd.FlagWithArg("--console_baud ", consoleBaud)
		}
		bootconfigArgs := fmt.Sprintf("kernel.console=%s,%s", *p.properties.Console_port, consoleBaud)
		vendorBootCmd.FlagWithArg("--bootconfig_args ", proptools.ShellEscapeIncludingSpaces(bootconfigArgs))
	}

	if p.properties.Board_mkbootimg_args != nil && *p.properties.Board_mkbootimg_args != "" {
		vendorBootCmd.FlagWithArg("--board_mkbootimg_args ", "'"+*p.properties.Board_mkbootimg_args+"'")
	}

	if p.properties.Board_vendor_boot_partition_size != nil && *p.properties.Board_vendor_boot_partition_size != "" {
		vendorBootCmd.FlagWithArg("--partition_size ", *p.properties.Board_vendor_boot_partition_size)
	}

	if proptools.Bool(p.properties.Avb_enable) {
		vendorBootCmd.Flag("--avb_enable")
		if p.properties.Avb_key != nil && *p.properties.Avb_key != "" {
			vendorBootCmd.Implicit(avbKeyPath)
			avbSigningArgs := fmt.Sprintf("--key %s", vendorBootCmd.PathForInput(avbKeyPath))
			if p.properties.Avb_algorithm != nil && *p.properties.Avb_algorithm != "" {
				avbSigningArgs += fmt.Sprintf(" --algorithm %s", *p.properties.Avb_algorithm)
			}
			vendorBootCmd.FlagWithArg("--avb_signing_args ", "'"+avbSigningArgs+"'")
		}
		if p.properties.Avb_add_hash_footer_args != nil && *p.properties.Avb_add_hash_footer_args != "" {
			vendorBootCmd.FlagWithArg("--avb_add_hash_footer_args ", "'"+*p.properties.Avb_add_hash_footer_args+"'")
		}
	}

	// Step 3: Build provision.img (EROFS bundle)
	provisionImg := sboxOutDir.Join(ctx, "provision.img")

	var bootImg, initBootImg, pvmfwImg, dtboImg android.Path
	if p.properties.Partitions.Boot != nil && *p.properties.Partitions.Boot != "" {
		bootImg = android.PathForModuleSrc(ctx, *p.properties.Partitions.Boot)
	}
	if p.properties.Partitions.Init_boot != nil && *p.properties.Partitions.Init_boot != "" {
		initBootImg = android.PathForModuleSrc(ctx, *p.properties.Partitions.Init_boot)
	}
	if bootImg == nil || initBootImg == nil {
		ctx.PropertyErrorf("partitions", "missing boot or init_boot target")
		return
	}

	provisionCmd := builder.Command()
	mkerofsTool := ctx.Config().HostToolPath(ctx, "mkfs.erofs")
	provisionCmd.ImplicitTool(mkerofsTool)
	provisionCmd.ImplicitTool(avbtoolTool)

	provisionCmd.BuiltTool("make_provision_image").
		FlagWithOutput("--output ", provisionImg).
		FlagWithArg("--mkerofs ", provisionCmd.PathForTool(mkerofsTool)).
		FlagWithArg("--avbtool ", provisionCmd.PathForTool(avbtoolTool)).
		FlagWithInput("--boot_img ", bootImg).
		FlagWithInput("--init_boot_img ", initBootImg).
		FlagWithInput("--vendor_boot_img ", vendorBootProvision).
		FlagWithArg("--rollback_index ", fmt.Sprintf("%d", 2147483647)) // AVB_MAX_ROLLBACK_INDEX

	if p.properties.Partitions.Pvmfw != nil && *p.properties.Partitions.Pvmfw != "" {
		pvmfwImg = android.PathForModuleSrc(ctx, *p.properties.Partitions.Pvmfw)
		provisionCmd.FlagWithInput("--pvmfw_img ", pvmfwImg)
	}
	if p.properties.Partitions.Dtbo != nil && *p.properties.Partitions.Dtbo != "" {
		dtboImg = android.PathForModuleSrc(ctx, *p.properties.Partitions.Dtbo)
		provisionCmd.FlagWithInput("--dtbo_img ", dtboImg)
	}

	// Sign provision.img
	if proptools.Bool(p.properties.Avb_enable) {
		if p.properties.Avb_key != nil && *p.properties.Avb_key != "" {
			provisionCmd.FlagWithInput("--key ", avbKeyPath)
			if p.properties.Avb_algorithm != nil && *p.properties.Avb_algorithm != "" {
				provisionCmd.FlagWithArg("--algorithm ", *p.properties.Avb_algorithm)
			}
		}
	}

	// Step 4: Copy provision.img to provision-kernel in out_dir
	// pack_image expects "provision-kernel" to exist in the output directory
	provisionKernel := sboxOutDir.Join(ctx, "provision-kernel")
	copyCmd := builder.Command()
	copyCmd.Text("cp").Input(provisionImg).Output(provisionKernel)

	// Step 5: Run pack_image
	outPath := sboxOutDir.Join(ctx, proptools.String(p.properties.Out))
	packedImage := sboxOutDir.Join(ctx, "provision.bin")

	packCmd := builder.Command()
	packCmd.BuiltTool("pack_image").
		FlagWithArg("--out_dir=", packCmd.PathForOutput(sboxOutDir)).
		Flag("--noarchive").
		Flag("--provision")

	if p.properties.Firmware_module != nil && *p.properties.Firmware_module != "" {
		packCmd.FlagWithInput("--firmware ", android.PathForModuleSrc(ctx, *p.properties.Firmware_module))
	}

	p.properties.Partitions.AddFlagsToCommand(ctx, packCmd)

	if p.properties.Partition_image != nil && *p.properties.Partition_image != "" {
		packCmd.FlagWithInput("--partition-image ", android.PathForModuleSrc(ctx, *p.properties.Partition_image))
	}

	// Declare provision-kernel as implicit input for pack_image
	packCmd.Implicit(provisionKernel)
	packCmd.ImplicitOutput(packedImage)

	// Move output to final destination if different from default
	if proptools.String(p.properties.Out) != "provision.bin" {
		mvCmd := builder.Command()
		mvCmd.Text("mv").Input(packedImage).Output(outPath)
	} else {
		// If the requested output is provision.bin, we still need to make sure Soong knows it's the output.
		// Actually, outPath is sboxOutDir/provision.bin in this case.
	}

	builder.Build("desktop_provision_image", "Build desktop provisioning image")
	ctx.SetOutputFiles(android.Paths{outPath}, "")
}
