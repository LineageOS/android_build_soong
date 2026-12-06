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

package fsgen

import (
	"android/soong/android"
	"android/soong/filesystem"
	"android/soong/genrule"

	"strings"

	"github.com/google/blueprint/proptools"
)

type genruleOutProps struct {
	Out []string
}

type genruleCmdProps struct {
	Cmd               proptools.Configurable[string]
	Tools             []string
	Srcs              proptools.Configurable[[]string]
	Device_first_srcs proptools.Configurable[[]string]
}

type genruleDistProps struct {
	Dist android.Dist
}

type desktopGenruleParams struct {
	name            string
	srcs            []string
	deviceFirstSrcs []string
	tools           []string
	out             string
	cmd             string
	distTargets     []string
	distDest        *string
	phony           string
}

func createDesktopGenrule(ctx android.LoadHookContext, params desktopGenruleParams, generatedModules *[]filesystem.DesktopImageProperties) {
	bpOutProps := &genruleOutProps{
		Out: []string{params.out},
	}
	bpCmdProps := &genruleCmdProps{
		Cmd:               proptools.NewSimpleConfigurable(params.cmd),
		Tools:             params.tools,
		Srcs:              proptools.NewSimpleConfigurable(params.srcs),
		Device_first_srcs: proptools.NewSimpleConfigurable(params.deviceFirstSrcs),
	}

	var props []interface{}
	props = append(props, &struct{ Name *string }{Name: proptools.StringPtr(params.name)})
	props = append(props, bpOutProps)
	props = append(props, bpCmdProps)

	if len(params.distTargets) > 0 && !ctx.Config().KatiEnabled() {
		targets := append([]string(nil), params.distTargets...)
		if params.phony != "" {
			targets = append(targets, params.phony)
		}
		distProps := &genruleDistProps{}
		distProps.Dist.Targets = targets
		distProps.Dist.Dest = params.distDest
		props = append(props, distProps)
	}

	ctx.CreateModuleInDirectory(genrule.GenRuleFactory, ".", props...)

	if params.phony != "" && generatedModules != nil {
		*generatedModules = append(*generatedModules, filesystem.DesktopImageProperties{
			Module: proptools.StringPtr(params.name),
			Phony:  proptools.StringPtr(params.phony),
			Dest:   proptools.StringPtr(params.out),
		})
	}
}

func createDesktopImages(ctx android.LoadHookContext, partitions allGeneratedPartitionData) []filesystem.DesktopImageProperties {
	if ctx.Config().KatiEnabled() {
		return nil
	}
	partitionVars := ctx.Config().ProductVariables().PartitionVarsForSoongMigrationOnlyDoNotUse
	if !partitionVars.PackDesktopFilesystemImages {
		return nil
	}
	var desktopPartitions filesystem.DesktopPartitionsProperties

	setPartition := func(partitionType string, enabled bool, dest **string) {
		if !enabled {
			return
		}
		modName := partitions.nameForType(partitionType)
		if modName == "" {
			modName = generatedModuleNameForPartition(ctx.Config(), partitionType)
		}
		*dest = proptools.StringPtr(":" + modName)
	}

	setPartition("super", buildingSuperImage(partitionVars) || partitionVars.ProductUseDynamicPartitions, &desktopPartitions.Super)
	setPartition("boot", buildingBootImage(partitionVars) || partitions.nameForType("boot") != "", &desktopPartitions.Boot)
	setPartition("init_boot", buildingInitBootImage(partitionVars), &desktopPartitions.Init_boot)
	setPartition("vendor_boot", buildingVendorBootImage(partitionVars), &desktopPartitions.Vendor_boot)
	setPartition("vbmeta", partitionVars.BuildingVbmetaImage && partitionVars.BoardAvbEnable, &desktopPartitions.Vbmeta)
	setPartition("pvmfw", partitionVars.BoardUsesPvmfwImage, &desktopPartitions.Pvmfw)
	setPartition("dtbo", android.InList("dtbo", partitionVars.AbOtaPartitions), &desktopPartitions.Dtbo)

	if ctx.DeviceConfig().BuildingOtaRecoveryImage() {
		if modName := generatedModuleName(ctx.Config(), "ota_recovery_container_image"); modName != "" {
			desktopPartitions.Ota_recovery = proptools.StringPtr(":" + modName)
		}
	}

	for _, customPart := range partitionVars.CustomImagesPartitions {
		if strings.HasSuffix(customPart, "_signed_recovery_kernel") {
			continue
		}
		desktopPartitions.Custom_partitions = append(desktopPartitions.Custom_partitions, ":"+customPart)
	}

	var generatedModules []filesystem.DesktopImageProperties
	visibilityProps := &struct{ Visibility []string }{Visibility: []string{"//visibility:public"}}

	// 1. Pack Image
	packImageName := generatedModuleName(ctx.Config(), "desktop_image")
	ctx.CreateModule(
		filesystem.DesktopImageFactory,
		&struct{ Name *string }{Name: proptools.StringPtr(packImageName)},
		&filesystem.DesktopImageModuleProperties{
			Type:       proptools.StringPtr("main"),
			Partitions: desktopPartitions,
			Out:        proptools.StringPtr("android-desktop_image.bin"),
		},
		visibilityProps,
	)
	generatedModules = append(generatedModules, filesystem.DesktopImageProperties{
		Module: proptools.StringPtr(packImageName),
		Phony:  proptools.StringPtr("pack-image"),
		Dest:   proptools.StringPtr("android-desktop_image.bin"),
	})

	// 2. Pack Image Archive (depends on Pack Image)
	createDesktopGenrule(ctx, desktopGenruleParams{
		name:            generatedModuleName(ctx.Config(), "desktop_image_archive"),
		deviceFirstSrcs: []string{":" + packImageName},
		out:             "android-desktop_image.bin.gz",
		cmd:             "gzip -c $(in) > $(out)",
		distTargets:     []string{"dist_files"},
		phony:           "pack-image-archive",
	}, &generatedModules)

	firmwareModule := partitionVars.DesktopFirmwareModule
	if partitionVars.DesktopFirmwareModuleRecoveryIntercept != "" {
		firmwareModule = partitionVars.DesktopFirmwareModuleRecoveryIntercept
	}

	if partitionVars.ProductBuildDesktopRecoveryImage {
		if firmwareModule == "" {
			ctx.ModuleErrorf("ProductBuildDesktopRecoveryImage is enabled but firmware partition module is missing")
			return nil
		}

		var recoveryKernel *string
		if !partitionVars.ProductBuildRecoveryMedia {
			recoveryKernel = proptools.StringPtr(":" + ctx.Config().DeviceName() + "-recovery-kernel")
		}

		var rollbackIndex *string
		if partitionVars.BoardAvbRollbackIndex != "" {
			rollbackIndex = proptools.StringPtr(partitionVars.BoardAvbRollbackIndex)
		}

		// 3. Pack Recovery Image
		packRecoveryImageName := generatedModuleName(ctx.Config(), "desktop_recovery_image")
		ctx.CreateModule(
			filesystem.DesktopRecoveryImageFactory,
			&struct{ Name *string }{Name: proptools.StringPtr(packRecoveryImageName)},
			&filesystem.DesktopRecoveryImageProperties{
				Firmware_module: proptools.StringPtr(":" + firmwareModule),
				Recovery_kernel: recoveryKernel,
				Algorithm:       proptools.StringPtr("SHA256_RSA8192"),
				Key:             proptools.StringPtr(":desktop-testkey-recovery-rsa8192"),
				Rollback_index:  rollbackIndex,
				Partitions:      desktopPartitions,
				Partition_image: proptools.StringPtr(":gen-partition-image"),
				Out:             proptools.StringPtr("android-desktop_recovery_image.bin"),
				Experimental:    proptools.BoolPtr(true),
			},
			visibilityProps,
		)
		generatedModules = append(generatedModules, filesystem.DesktopImageProperties{
			Module: proptools.StringPtr(packRecoveryImageName),
			Phony:  proptools.StringPtr("pack-recovery-image"),
			Dest:   proptools.StringPtr("android-desktop_recovery_image.bin"),
		})

		// 4. Pack Recovery Image Archive (zstd)
		createDesktopGenrule(ctx, desktopGenruleParams{
			name:            generatedModuleName(ctx.Config(), "desktop_recovery_image_archive"),
			deviceFirstSrcs: []string{":" + packRecoveryImageName},
			tools:           []string{"zstd"},
			out:             "android-desktop_recovery_image.bin.zst",
			cmd:             "$(location zstd) -T0 -19 -cfk $(in) > $(out)",
			distTargets:     []string{"dist_files"},
			phony:           "pack-recovery-image-archive",
		}, &generatedModules)

		// 5. Pack Recovery Image Archive Zip
		createDesktopGenrule(ctx, desktopGenruleParams{
			name:            generatedModuleName(ctx.Config(), "desktop_recovery_image_archive_zip"),
			deviceFirstSrcs: []string{":" + packRecoveryImageName},
			tools:           []string{"soong_zip"},
			out:             "android-desktop_recovery_image.bin.zip",
			cmd:             "$(location soong_zip) -j -o $(out) -f $(in)",
			distTargets:     []string{"dist_files"},
			distDest:        proptools.StringPtr("recovery_util/recovery.zip"),
			phony:           "pack-recovery-image-archive-zip",
		}, &generatedModules)

		// Insecure Recovery Image (depends on Recovery Image)
		if partitionVars.BoardAvbDebugKeyPath != "" {
			// 6. Pack Insecure Recovery Image
			packInsecureRecoveryImageName := generatedModuleName(ctx.Config(), "desktop_insecure_recovery_image")
			ctx.CreateModule(
				filesystem.DesktopInsecureRecoveryImageFactory,
				&struct{ Name *string }{Name: proptools.StringPtr(packInsecureRecoveryImageName)},
				&filesystem.DesktopInsecureRecoveryImageProperties{
					Base_recovery_image: proptools.StringPtr(":" + packRecoveryImageName),
					Partitions:          desktopPartitions,
					Debug_key:           proptools.StringPtr(partitionVars.BoardAvbDebugKeyPath),
					Algorithm:           proptools.StringPtr("SHA256_RSA4096"),
					Out:                 proptools.StringPtr("android-desktop_insecure_recovery_image.bin"),
				},
				visibilityProps,
			)
			generatedModules = append(generatedModules, filesystem.DesktopImageProperties{
				Module: proptools.StringPtr(packInsecureRecoveryImageName),
				Phony:  proptools.StringPtr("pack-insecure-recovery-image"),
				Dest:   proptools.StringPtr("android-desktop_insecure_recovery_image.bin"),
			})

			// 7. Pack Insecure Recovery Image Archive (zstd)
			createDesktopGenrule(ctx, desktopGenruleParams{
				name:            generatedModuleName(ctx.Config(), "desktop_insecure_recovery_image_archive"),
				deviceFirstSrcs: []string{":" + packInsecureRecoveryImageName},
				tools:           []string{"zstd"},
				out:             "android-desktop_insecure_recovery_image.bin.zst",
				cmd:             "$(location zstd) -T0 -cfk $(in) > $(out)",
				distTargets:     []string{"dist_files"},
				phony:           "pack-insecure-recovery-image-archive",
			}, &generatedModules)
		}
	}

	// Provision Image
	if partitionVars.BoardUsesProvisionImage {
		// 11. Pack Provision Image
		packProvisionImageName := generatedModuleName(ctx.Config(), "desktop_provision_image")

		vendorRamdiskMod := generatedModuleNameForPartition(ctx.Config(), "vendor_ramdisk")
		var fragments []string
		if ctx.DeviceConfig().BoardIncludeRecoveryRamdiskInVendorBoot() {
			fragments = append(fragments, ":"+generatedModuleNameForPartition(ctx.Config(), "recovery"))
		}
		for _, frag := range partitionVars.BoardVendorRamdiskFragments {
			fragments = append(fragments, ":"+generatedModuleNameForPartition(ctx.Config(), "vendor_ramdisk_fragment_"+frag))
		}

		var boardMkbootimgArgs string
		if partitionVars.BoardMkbootimgArgs != "" {
			boardMkbootimgArgs = partitionVars.BoardMkbootimgArgs
		}
		if partitionVars.BoardBootHeaderVersion != "" {
			if boardMkbootimgArgs != "" {
				boardMkbootimgArgs += " "
			}
			boardMkbootimgArgs += "--header_version " + partitionVars.BoardBootHeaderVersion
		}

		futilityModule := "futility"
		if ctx.Config().VendorConfig("desktop_futility_wrapper").Bool("enabled") {
			futilityModule = "futility-wrapper"
		}

		var bootconfig *string
		if name := getVendorBootConfigImgName(ctx); name != "" {
			bootconfig = proptools.StringPtr(":" + name)
		}

		ctx.CreateModule(
			filesystem.DesktopProvisionImageFactory,
			&struct{ Name *string }{Name: proptools.StringPtr(packProvisionImageName)},
			&filesystem.DesktopProvisionImageProperties{
				Firmware_module:    proptools.StringPtr(":" + firmwareModule),
				Vendor_ramdisk_src: proptools.StringPtr(":" + vendorRamdiskMod),
				Fragments:          fragments,
				Out:                proptools.StringPtr("provision.bin"),

				Cmdline:                          partitionVars.InternalKernelCmdline,
				Bootconfig:                       bootconfig,
				Console_port:                     proptools.StringPtr(partitionVars.ProvisionConsolePort),
				Console_baud:                     proptools.StringPtr(partitionVars.ProvisionConsoleBaud),
				Board_mkbootimg_args:             proptools.StringPtr(boardMkbootimgArgs),
				Board_vendor_boot_partition_size: proptools.StringPtr(partitionVars.BoardVendorBootimagePartitionSize),
				Avb_enable:                       proptools.BoolPtr(partitionVars.BoardAvbEnable),
				Avb_key:                          proptools.StringPtr(partitionVars.BoardAvbProvisionKeyPath),
				Avb_algorithm:                    proptools.StringPtr(partitionVars.BoardAvbProvisionAlgorithm),
				Avb_add_hash_footer_args:         proptools.StringPtr(partitionVars.BoardAvbVendorBootAddHashFooterArgs),
				Provision_properties:             partitionVars.ProductProvisionProperties,

				Partitions:      desktopPartitions,
				Partition_image: proptools.StringPtr(":gen-partition-image"),

				Vendor_dev_tools: []string{
					"cgpt",
					futilityModule,
					"partition-common-device",
					"partition-script-device",
					"partition-common-cgpt-device",
				},
				System_dev_tools: []string{
					"curl",
				},
				Daemon:     proptools.StringPtr("provision_daemon"),
				Daemon_rc:  proptools.StringPtr("provision_daemon_init_rc_config"),
				Ui:         proptools.StringPtr("provision_ui"),
				Al_install: proptools.StringPtr("al-install"),
			},
			visibilityProps,
		)
		generatedModules = append(generatedModules, filesystem.DesktopImageProperties{
			Module: proptools.StringPtr(packProvisionImageName),
			Phony:  proptools.StringPtr("pack-provision-image"),
			Dest:   proptools.StringPtr("provision.bin"),
		})

		// 12. Pack Provision Image Archive (zstd)
		createDesktopGenrule(ctx, desktopGenruleParams{
			name:            generatedModuleName(ctx.Config(), "desktop_provision_image_archive"),
			deviceFirstSrcs: []string{":" + packProvisionImageName},
			tools:           []string{"zstd"},
			out:             "provision.bin.zst",
			cmd:             "$(location zstd) -T0 -19 -cfk $(in) > $(out)",
			distTargets:     []string{"dist_files"},
			phony:           "pack-provision-image-archive",
		}, &generatedModules)
	}

	// Desktop Migration Image Generation
	if partitionVars.AndroidDesktopMigrationImage {
		// 8. Pack Migration Image
		packMigrationImageName := generatedModuleName(ctx.Config(), "desktop_migration_image")
		ctx.CreateModule(
			filesystem.DesktopImageFactory,
			&struct{ Name *string }{Name: proptools.StringPtr(packMigrationImageName)},
			&filesystem.DesktopImageModuleProperties{
				Type:       proptools.StringPtr("migration"),
				Partitions: desktopPartitions,
				Out:        proptools.StringPtr("android-desktop_migration_image.bin"),
			},
			visibilityProps,
		)
		generatedModules = append(generatedModules, filesystem.DesktopImageProperties{
			Module: proptools.StringPtr(packMigrationImageName),
			Phony:  proptools.StringPtr("pack-migration-image"),
			Dest:   proptools.StringPtr("android-desktop_migration_image.bin"),
		})

		// 9. Pack Migration Image Archive (zstd)
		createDesktopGenrule(ctx, desktopGenruleParams{
			name:            generatedModuleName(ctx.Config(), "desktop_migration_image_archive"),
			deviceFirstSrcs: []string{":" + packMigrationImageName},
			tools:           []string{"zstd"},
			out:             "android-desktop_migration_image.bin.zst",
			cmd:             "$(location zstd) -T0 -19 -cfk $(in) > $(out)",
			distTargets:     []string{"dist_files"},
			phony:           "pack-migration-image-archive",
		}, &generatedModules)
	}

	// 10. Firmware Image for dist_files. Used by the lab for provisioning.
	if firmwareModule != "" {
		createDesktopGenrule(ctx, desktopGenruleParams{
			name:            generatedModuleName(ctx.Config(), "desktop_firmware_image"),
			deviceFirstSrcs: []string{":" + firmwareModule},
			out:             ctx.Config().DeviceName() + "-firmware.img",
			cmd:             "cp $(in) $(out)",
			distTargets:     []string{"dist_files"},
			phony:           "desktop-firmware-image",
		}, &generatedModules)
	}

	return generatedModules
}
