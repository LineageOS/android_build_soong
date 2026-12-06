// Copyright 2026 Google Inc. All rights reserved.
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
	"fmt"
	"github.com/google/blueprint/proptools"
	"path/filepath"
	"strings"
)

func init() {
	android.RegisterModuleType("ota_recovery_ramdisk_image", OtaRecoveryRamdiskFactory)
	android.RegisterModuleType("ota_recovery_dlkm_image", OtaRecoveryDlkmFactory)
	android.RegisterModuleType("ota_recovery_kernel_firmware_ramdisk_image", OtaRecoveryKernelFirmwareRamdiskFactory)
	android.RegisterModuleType("ota_recovery_bootimg", OtaRecoveryBootimgFactory)
	android.RegisterModuleType("ota_recovery_vbmeta", OtaRecoveryVbmetaFactory)
	android.RegisterModuleType("ota_recovery_bootconfig", OtaBootconfigFactory)
	android.RegisterModuleType("ota_recovery_container", OtaContainerFactory)
	android.RegisterModuleType("ota_recovery_pvmfw_prebuilt", OtaRecoveryPvmfwPrebuiltFactory)
}

type otaRecoveryFilesystem struct {
	filesystem
	isDlkm bool
}

func OtaRecoveryRamdiskFactory() android.Module {
	m := &otaRecoveryFilesystem{isDlkm: false}
	m.filesystemBuilder = m
	initFilesystemModule(m, &m.filesystem)
	android.AddLoadHook(m, func(ctx android.LoadHookContext) {
		setupOtaFilesystemProps(ctx, m, "ota_recovery_ramdisk")
	})
	return m
}

func OtaRecoveryKernelFirmwareRamdiskFactory() android.Module {
	m := &otaRecoveryFilesystem{isDlkm: false}
	m.filesystemBuilder = m
	initFilesystemModule(m, &m.filesystem)
	android.AddLoadHook(m, func(ctx android.LoadHookContext) {
		setupOtaFilesystemProps(ctx, m, "ota_recovery_kernel_firmware_ramdisk")
	})
	return m
}

func OtaRecoveryDlkmFactory() android.Module {
	m := &otaRecoveryFilesystem{isDlkm: true}
	m.filesystemBuilder = m
	initFilesystemModule(m, &m.filesystem)
	android.AddLoadHook(m, func(ctx android.LoadHookContext) {
		setupOtaFilesystemProps(ctx, m, "ota_recovery_dlkm")
	})
	return m
}

func (f *otaRecoveryFilesystem) ModifyPackagingSpec(spec *android.PackagingSpec) {
	partition := spec.Partition()
	if strings.HasPrefix(partition, f.partitionName()+"/") {
		suffix := strings.TrimPrefix(partition, f.partitionName()+"/")
		newRelPath := filepath.Join(suffix, spec.RelPathInPackage())
		spec.SetRelPathInPackage(newRelPath)
		spec.SetPartition(f.partitionName())
	}
}

func setupOtaFilesystemProps(ctx android.LoadHookContext, m *otaRecoveryFilesystem, partitionName string) {
	isMainImage := strings.Contains(ctx.ModuleName(), "ota_recovery_ramdisk_image") || strings.Contains(ctx.ModuleName(), "ota_recovery_dlkm_image")

	type props struct {
		Stem            *string
		Partition_name  *string
		Partition_type  *string
		No_full_install *bool
		Deps            []string
	}
	partitionType := "ota_recovery_ramdisk"
	if m.isDlkm {
		partitionType = "ota_recovery_dlkm"
	}

	p := &props{
		Partition_name:  proptools.StringPtr(partitionName),
		Partition_type:  proptools.StringPtr(partitionType),
		No_full_install: proptools.BoolPtr(!isMainImage),
	}

	if strings.Contains(ctx.ModuleName(), "ota_recovery_ramdisk_image") {
		p.Deps = append(p.Deps, "ota_recovery_generated_firmware_fragment")
	}

	if isMainImage {
		p.Stem = proptools.StringPtr(partitionName + ".img")
	}

	ctx.AppendProperties(p)
}

func (f *otaRecoveryFilesystem) DepsMutator(ctx android.BottomUpMutatorContext) {
	f.filesystem.DepsMutator(ctx)
}

func (f *otaRecoveryFilesystem) FilterPackagingSpec(ps android.PackagingSpec) bool {
	partition := ps.Partition()
	relPath := ps.RelPathInPackage()

	if strings.HasSuffix(relPath, ".img") || strings.HasSuffix(relPath, ".apex") {
		return false
	}

	// Authoritative Partition Isolation: Let ALL files explicitly assigned to ota_recovery through natively,
	// bypassing SkipInstall() filtering entirely. This completely decouples the recovery packaging graph
	// from global Make/Soong mixed build export properties.
	if strings.HasPrefix(partition, "ota_recovery") {
		if f.partitionName() == "ota_recovery_ramdisk" && strings.HasPrefix(partition, "ota_recovery_kernel_firmware_ramdisk") {
			return true
		}
		return strings.HasPrefix(partition, f.partitionName())
	}

	isFirmware := strings.HasPrefix(relPath, "vendor/firmware") || strings.HasPrefix(relPath, "etc/firmware")
	if ps.SkipInstall() && !isFirmware {
		return false
	}

	owner := ps.Owner()

	if strings.Contains(owner, "ota_recovery") {
		return true
	}

	if f.isDlkm && (filepath.Base(relPath) == "modules.load.recovery" ||
		filepath.Base(relPath) == "modules.load") {
		return true
	}

	return false
}

func (f *otaRecoveryFilesystem) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	// 1. Authoritative Soong Build
	f.filesystem.GenerateAndroidBuildActions(ctx)

	if ctx.Config().KatiEnabled() {
		// Install directly to partition root to satisfy Make dependencies
		installDir := android.PathForModuleInPartitionInstall(ctx, "", "")
		ctx.InstallFile(installDir, f.installFileName(), f.filesystem.output)
	}

	// 2. PROVIDER SETTING
	fragmentName := "ota_recovery_platform"
	fragmentType := "PLATFORM"
	if f.isDlkm {
		fragmentName = "dlkm"
		fragmentType = "DLKM"
	}

	android.SetProvider(ctx, ramdiskFragmentInfoProvider, ramdiskFragmentInfo{
		Output:       f.filesystem.output,
		Ramdisk_name: fragmentName,
		Ramdisk_type: fragmentType,
		RootDir:      f.rootDir,
	})
}

func (f *otaRecoveryFilesystem) AndroidMkEntries() []android.AndroidMkEntries {
	return []android.AndroidMkEntries{{
		Class:      "ETC",
		OutputFile: android.OptionalPathForPath(f.filesystem.output),
		ExtraEntries: []android.AndroidMkExtraEntriesFunc{
			func(ctx android.AndroidMkExtraEntriesContext, entries *android.AndroidMkEntries) {
				isFragment := f.filesystem.NoFullInstall()
				entries.SetBool("LOCAL_UNINSTALLABLE_MODULE", isFragment)

				if !isFragment {
					entries.SetString("LOCAL_MODULE_PATH", "$(PRODUCT_OUT)")
					entries.SetString("LOCAL_INSTALLED_MODULE_STEM", f.installFileName())
				}
			},
		},
	}}
}

func (f *otaRecoveryFilesystem) PartitionTag(config android.DeviceConfig) string {
	if f.isDlkm {
		return "ota_recovery_dlkm"
	}
	return "ota_recovery_ramdisk"
}

// =========================================================================
// Specialized Image Wrappers
// =========================================================================

func OtaRecoveryBootimgFactory() android.Module {
	m := &otaBootimg{}
	m.AddProperties(&m.properties, &m.commonProperties)
	android.InitAndroidArchModule(m, android.DeviceSupported, android.MultilibFirst)
	android.AddLoadHook(m, func(ctx android.LoadHookContext) {
		bootType := proptools.StringDefault(m.commonProperties.Boot_image_type, "boot")
		imageName := "ota_recovery_" + bootType

		type props struct {
			Stem           *string
			Partition_name *string
		}
		p := &props{
			Stem:           proptools.StringPtr(imageName + ".img"),
			Partition_name: proptools.StringPtr(imageName),
		}

		ctx.AppendProperties(p)
	})
	return m
}

type otaBootimg struct {
	bootimg
}

func (b *otaBootimg) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	b.bootimg.GenerateAndroidBuildActions(ctx)
	if ctx.Config().KatiEnabled() {
		bootType := proptools.StringDefault(b.commonProperties.Boot_image_type, "boot")
		installDir := android.PathForModuleInPartitionInstall(ctx, "", "")
		ctx.InstallFile(installDir, "ota_recovery_"+bootType+".img", b.bootimg.output)
	}
}

func (b *otaBootimg) AndroidMkEntries() []android.AndroidMkEntries {
	return []android.AndroidMkEntries{{
		Class:      "ETC",
		OutputFile: android.OptionalPathForPath(b.bootimg.output),
		ExtraEntries: []android.AndroidMkExtraEntriesFunc{
			func(ctx android.AndroidMkExtraEntriesContext, entries *android.AndroidMkEntries) {
				entries.SetString("LOCAL_MODULE_PATH", "$(PRODUCT_OUT)")
				entries.SetString("LOCAL_INSTALLED_MODULE_STEM", b.BaseModuleName()+".img")
				entries.SetBool("LOCAL_UNINSTALLABLE_MODULE", false)
			},
		},
	}}
}

func OtaRecoveryVbmetaFactory() android.Module {
	m := &otaRecoveryVbmeta{}
	m.AddProperties(&m.properties)
	android.InitAndroidArchModule(m, android.DeviceSupported, android.MultilibCommon)
	android.AddLoadHook(m, func(ctx android.LoadHookContext) {
		type props struct {
			Stem           *string
			Partition_name *string
		}
		ctx.AppendProperties(&props{
			Stem:           proptools.StringPtr("ota_recovery_vbmeta.img"),
			Partition_name: proptools.StringPtr("ota_recovery_vbmeta"),
		})
	})
	return m
}

type otaRecoveryVbmeta struct {
	vbmeta
}

func (v *otaRecoveryVbmeta) DepsMutator(ctx android.BottomUpMutatorContext) {
	v.vbmeta.DepsMutator(ctx)
}

func (v *otaRecoveryVbmeta) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	v.vbmeta.GenerateAndroidBuildActions(ctx)
	if ctx.Config().KatiEnabled() {
		installDir := android.PathForModuleInPartitionInstall(ctx, "", "")
		ctx.InstallFile(installDir, "ota_recovery_vbmeta.img", v.vbmeta.output)
	}
}

func (v *otaRecoveryVbmeta) AndroidMkEntries() []android.AndroidMkEntries {
	return []android.AndroidMkEntries{{
		Class:      "ETC",
		OutputFile: android.OptionalPathForPath(v.vbmeta.output),
		ExtraEntries: []android.AndroidMkExtraEntriesFunc{
			func(ctx android.AndroidMkExtraEntriesContext, entries *android.AndroidMkEntries) {
				entries.SetString("LOCAL_MODULE_PATH", "$(PRODUCT_OUT)")
				entries.SetString("LOCAL_INSTALLED_MODULE_STEM", v.BaseModuleName()+".img")
				entries.SetBool("LOCAL_UNINSTALLABLE_MODULE", false)
			},
		},
	}}
}

type otaRecoveryPvmfwPrebuilt struct {
	android.ModuleBase
	properties struct {
		Srcs []string `android:"path"`
	}
}

func OtaRecoveryPvmfwPrebuiltFactory() android.Module {
	m := &otaRecoveryPvmfwPrebuilt{}
	m.AddProperties(&m.properties)
	android.InitAndroidArchModule(m, android.DeviceSupported, android.MultilibFirst)
	return m
}

func (m *otaRecoveryPvmfwPrebuilt) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	srcs := android.PathsForModuleSrc(ctx, m.properties.Srcs)
	if len(srcs) == 0 {
		return
	}
	ctx.SetOutputFiles([]android.Path{srcs[0]}, "")
	android.SetProvider(ctx, vbmetaPartitionProvider, vbmetaPartitionInfo{
		Name:   "pvmfw",
		Output: srcs[0],
	})
}

// =========================================================================
// Bootconfig & Mandatory Helpers
// =========================================================================

type otaBootconfigProperties struct {
	Bootconfig []string
}

type otaBootconfig struct {
	android.ModuleBase
	properties otaBootconfigProperties
	outputFile android.Path
}

func (m *otaBootconfig) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	out := android.PathForModuleOut(ctx, "ota_recovery.bootconfig")

	var bcLines []string
	for _, line := range m.properties.Bootconfig {
		if strings.Contains(line, "=") {
			parts := strings.SplitN(line, "=", 2)
			bcLines = append(bcLines, fmt.Sprintf("%s = %s", parts[0], parts[1]))
		} else {
			bcLines = append(bcLines, line)
		}
	}

	android.WriteFileRule(ctx, out, strings.Join(bcLines, "\n")+"\n")
	m.outputFile = out

	if ctx.Config().KatiEnabled() {
		installDir := android.PathForModuleInPartitionInstall(ctx, "", "")
		ctx.InstallFile(installDir, "ota_recovery.bootconfig", out)
	}
	ctx.SetOutputFiles(android.Paths{out}, "")
}

func (m *otaBootconfig) AndroidMkEntries() []android.AndroidMkEntries {
	return []android.AndroidMkEntries{{
		Class:      "ETC",
		OutputFile: android.OptionalPathForPath(m.outputFile),
		ExtraEntries: []android.AndroidMkExtraEntriesFunc{
			func(ctx android.AndroidMkExtraEntriesContext, entries *android.AndroidMkEntries) {
				entries.SetString("LOCAL_MODULE_PATH", "$(PRODUCT_OUT)")
				entries.SetString("LOCAL_INSTALLED_MODULE_STEM", "ota_recovery.bootconfig")
				entries.SetBool("LOCAL_UNINSTALLABLE_MODULE", false)
			},
		},
	}}
}

func OtaBootconfigFactory() android.Module {
	m := &otaBootconfig{}
	m.AddProperties(&m.properties)
	android.InitAndroidArchModule(m, android.DeviceSupported, android.MultilibFirst)
	return m
}

// =========================================================================
// Container Orchestrator
// =========================================================================

type otaContainerProperties struct {
	Boot                 *string
	Init_boot            proptools.Configurable[string] `android:"replace_instead_of_append,arch_variant"`
	Vendor_boot          *string
	Vbmeta               *string
	Ramdisk_module       *string
	Dlkm                 *string
	Pvmfw                *string
	Dtbo                 *string
	Stem                 *string
	Ota_recovery_ramdisk *bool
}

type otaContainer struct {
	android.ModuleBase
	otaContainerProps otaContainerProperties
	outputFile        android.Path
}

func (m *otaContainer) installFileName() string {
	return proptools.StringDefault(m.otaContainerProps.Stem, m.BaseModuleName()+".img")
}

func OtaContainerFactory() android.Module {
	m := &otaContainer{}
	m.AddProperties(&m.otaContainerProps)
	android.InitAndroidArchModule(m, android.DeviceSupported, android.MultilibFirst)
	return m
}

func (m *otaContainer) DepsMutator(ctx android.BottomUpMutatorContext) {
	addDep := func(prop *string) {
		if proptools.String(prop) != "" {
			ctx.AddVariationDependencies(nil, filesystemDepTag, *prop)
		}
	}
	addDep(m.otaContainerProps.Boot)
	initBoot := m.otaContainerProps.Init_boot.GetOrDefault(ctx, "")
	if initBoot != "" {
		ctx.AddVariationDependencies(nil, filesystemDepTag, initBoot)
	}
	addDep(m.otaContainerProps.Vendor_boot)
	addDep(m.otaContainerProps.Vbmeta)
	addDep(m.otaContainerProps.Pvmfw)
	addDep(m.otaContainerProps.Dtbo)

	host := ctx.Config().BuildOSTarget.Variations()
	ctx.AddFarVariationDependencies(host, android.HostToolDepTag,
		"avbtool", "gen_dynamic_ota_layout", "pack_ota_recovery_container", "sgdisk", "zipsync")
}

func (m *otaContainer) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	out := android.PathForModuleOut(ctx, m.installFileName())
	layout := android.PathForModuleOut(ctx, "ota_recovery_layout.json")

	var boot, initBoot, vendorBoot, vbmeta, pvmfw, dtbo android.Path
	ctx.VisitDirectDepsProxy(func(dep android.ModuleProxy) {
		tag := ctx.OtherModuleDependencyTag(dep)
		if tag != filesystemDepTag {
			return
		}

		name := ctx.OtherModuleName(dep)
		outputs := android.OutputFilesForModule(ctx, dep, "")
		if len(outputs) == 0 {
			return
		}

		if proptools.String(m.otaContainerProps.Boot) == name {
			boot = outputs[0]
		}
		if m.otaContainerProps.Init_boot.GetOrDefault(ctx, "") == name {
			initBoot = outputs[0]
		}
		if proptools.String(m.otaContainerProps.Vendor_boot) == name {
			vendorBoot = outputs[0]
		}
		if proptools.String(m.otaContainerProps.Vbmeta) == name {
			vbmeta = outputs[0]
		}
		if strings.Contains(name, "ota_recovery_pvmfw") || name == "pvmfw_img" || proptools.String(m.otaContainerProps.Pvmfw) == name {
			pvmfw = outputs[0]
		}
		if strings.Contains(name, "ota_recovery_dtbo") || name == "dtboimage" || proptools.String(m.otaContainerProps.Dtbo) == name {
			dtbo = outputs[0]
		}
	})

	rule := android.NewRuleBuilder(pctx, ctx)
	layoutCmd := rule.Command().BuiltTool("gen_dynamic_ota_layout").
		FlagWithOutput("--out ", layout).
		FlagWithInput("--boot ", boot).
		FlagWithInput("--vendor_boot ", vendorBoot).
		FlagWithInput("--vbmeta ", vbmeta)

	packCmd := rule.Command().BuiltTool("pack_ota_recovery_container").
		FlagWithArg("--layout ", layout.String()).
		FlagWithOutput("--out ", out).
		Text(" --sgdisk ").BuiltTool("sgdisk").
		FlagWithInput("--vbmeta ", vbmeta).
		FlagWithInput("--boot ", boot).
		FlagWithInput("--vendor_boot ", vendorBoot)

	if initBoot != nil {
		layoutCmd.FlagWithInput("--init_boot ", initBoot)
		packCmd.FlagWithInput("--init_boot ", initBoot)
	}

	if pvmfw != nil {
		layoutCmd.FlagWithInput("--pvmfw ", pvmfw)
		packCmd.FlagWithInput("--pvmfw ", pvmfw)
	}
	if dtbo != nil {
		layoutCmd.FlagWithInput("--dtbo ", dtbo)
		packCmd.FlagWithInput("--dtbo ", dtbo)
	}

	rule.Build("pack_ota_container", "Packing Transparent OTA Recovery Container")
	m.outputFile = out

	ctx.SetOutputFiles(android.Paths{out}, "")

	if ctx.Config().KatiEnabled() {
		installDir := android.PathForModuleInPartitionInstall(ctx, "", "")
		ctx.InstallFile(installDir, m.installFileName(), out)
	}
}

func (m *otaContainer) AndroidMkEntries() []android.AndroidMkEntries {
	return []android.AndroidMkEntries{{
		Class:      "ETC",
		OutputFile: android.OptionalPathForPath(m.outputFile),
		ExtraEntries: []android.AndroidMkExtraEntriesFunc{
			func(ctx android.AndroidMkExtraEntriesContext, entries *android.AndroidMkEntries) {
				entries.SetString("LOCAL_MODULE_PATH", "$(PRODUCT_OUT)")
				entries.SetString("LOCAL_INSTALLED_MODULE_STEM", m.installFileName())
				entries.SetBool("LOCAL_UNINSTALLABLE_MODULE", false)
			},
		},
	}}
}

func CreateOtaRecoveryFragments(ctx android.LoadHookContext, deps []string) {
	ctx.CreateModule(OtaRecoveryKernelFirmwareRamdiskFactory, &struct {
		Name            *string
		Deps            []string
		Type            *string
		No_full_install *bool
		Visibility      []string
	}{
		Name:            proptools.StringPtr("ota_recovery_generated_firmware_fragment"),
		Deps:            deps,
		Type:            proptools.StringPtr("cpio"),
		No_full_install: proptools.BoolPtr(true),
		Visibility:      []string{"//visibility:public"},
	})
}
