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
	"strconv"

	"github.com/google/blueprint/proptools"
	"path/filepath"
)

func generateOtaBaseProps(namePtr *string, config android.Config) *filesystemBaseProperty {
	props := generateBaseProps(namePtr, config)
	props.Unchecked_module = nil
	props.Native_bridge_supported = proptools.BoolPtr(false)
	return props
}

func (f *filesystemCreator) createOtaRecoveryModules(ctx android.LoadHookContext) {
	partitionVars := ctx.Config().ProductVariables().PartitionVarsForSoongMigrationOnlyDoNotUse
	otaRecoveryBuildInitBoot := ctx.Config().VendorConfig("ota_recovery").Bool("build_init_boot")

	// 1. Create the ota_recovery_ramdisk_image filesystem module
	otaRamdiskBaseProps := generateOtaBaseProps(proptools.StringPtr(generatedModuleName(ctx.Config(), "ota_recovery_ramdisk_image")), ctx.Config())

	ctx.CreateModule(filesystem.OtaRecoveryRamdiskFactory, otaRamdiskBaseProps, &struct {
		Defaults          []string
		Include_files_of  []string
		Type              *string
		Compile_multilib  *string
		Is_auto_generated *bool
	}{
		Defaults:          []string{"ota_recovery_ramdisk_defaults"},
		Include_files_of:  []string{"//:ota_recovery_generated_firmware_fragment"},
		Type:              proptools.StringPtr("compressed_cpio"),
		Compile_multilib:  proptools.StringPtr("first"),
		Is_auto_generated: proptools.BoolPtr(true),
	})

	// 2. Create the ota_recovery_dlkm_image filesystem module
	f.createPrebuiltKernelModules(ctx, "ota_recovery_dlkm")

	fsGenState := ctx.Config().Get(fsGenStateOnceKey).(*FsGenState)
	otaDlkmKernelModDeps := []string{}
	dlkmName := generatedModuleName(ctx.Config(), "ota_recovery_dlkm-kernel-modules")
	if _, ok := (*fsGenState.fsDeps["ota_recovery_dlkm"])[dlkmName]; ok {
		otaDlkmKernelModDeps = append(otaDlkmKernelModDeps, dlkmName)
	}

	otaDlkmBaseProps := generateOtaBaseProps(proptools.StringPtr(generatedModuleName(ctx.Config(), "ota_recovery_dlkm_image")), ctx.Config())
	ctx.CreateModule(filesystem.OtaRecoveryDlkmFactory, otaDlkmBaseProps, &struct {
		Deps              []string
		Type              *string
		Is_auto_generated *bool
	}{
		Deps:              otaDlkmKernelModDeps,
		Type:              proptools.StringPtr("compressed_cpio"),
		Is_auto_generated: proptools.BoolPtr(true),
	})

	// 3. Create the ota_recovery_boot_image bootimg module
	var bootCmdline []string
	bootCmdline = append(bootCmdline, partitionVars.InternalKernelCmdline...)
	bootCmdline = append(bootCmdline, ctx.Config().ProductVariables().BoardOtaRecoveryKernelCmdline...)

	bootimgBaseProps := generateOtaBaseProps(proptools.StringPtr(generatedModuleName(ctx.Config(), "ota_recovery_boot_image")), ctx.Config())

	// Create AVB key filegroup dynamically
	keyPath := partitionVars.BoardAvbKeyPath
	var keyFilegroup string
	if keyPath != "" {
		keyFilegroup = generatedModuleName(ctx.Config(), "soong_generated_ota_recovery_avb_key")
		ctx.CreateModuleInDirectory(android.FileGroupFactory, filepath.Dir(keyPath), &struct {
			Name       *string
			Srcs       []string
			Visibility []string
		}{
			Name:       proptools.StringPtr(keyFilegroup),
			Srcs:       []string{filepath.Base(keyPath)},
			Visibility: []string{"//visibility:public"},
		})
	}

	vbmetaKeyPath := partitionVars.BoardAvbOtaRecoveryKeyPath
	var vbmetaKeyFilegroup string
	if vbmetaKeyPath != "" {
		vbmetaKeyFilegroup = generatedModuleName(ctx.Config(), "soong_generated_ota_recovery_vbmeta_key")
		ctx.CreateModuleInDirectory(android.FileGroupFactory, filepath.Dir(vbmetaKeyPath), &struct {
			Name       *string
			Srcs       []string
			Visibility []string
		}{
			Name:       proptools.StringPtr(vbmetaKeyFilegroup),
			Srcs:       []string{filepath.Base(vbmetaKeyPath)},
			Visibility: []string{"//visibility:public"},
		})
	}

	// Dynamic Kernel alias discovery
	processedProductCopyFilesMap := uniqueExistingProductCopyFileMap(ctx)
	var kernelPath string
	for _, srcPath := range android.SortedKeys(processedProductCopyFilesMap) {
		for _, destPath := range processedProductCopyFilesMap[srcPath] {
			if destPath.DestPath == "kernel" {
				kernelPath = srcPath
				break
			}
		}
		if kernelPath != "" {
			break
		}
	}
	if kernelPath == "" {
		prebuiltBootImage := partitionVars.BoardPrebuiltBootImage
		if prebuiltBootImage != "" {
			dir := filepath.Dir(prebuiltBootImage)
			for _, kernelName := range []string{"bzImage", "Image", "Image.lz4"} {
				p := filepath.Join(dir, kernelName)
				if optionalPath := android.ExistentPathForSource(ctx, p); optionalPath.Valid() {
					kernelPath = p
					break
				}
			}
		}
	}

	var kernelFilegroup string
	if kernelPath != "" {
		kernelFilegroup = generatedModuleName(ctx.Config(), "soong_generated_ota_recovery_kernel")
		ctx.CreateModuleInDirectory(android.FileGroupFactory, filepath.Dir(kernelPath), &struct {
			Name       *string
			Srcs       []string
			Visibility []string
		}{
			Name:       proptools.StringPtr(kernelFilegroup),
			Srcs:       []string{filepath.Base(kernelPath)},
			Visibility: []string{"//visibility:public"},
		})
	}

	var kernelProp *string
	if kernelFilegroup != "" {
		kernelProp = proptools.StringPtr(":" + kernelFilegroup)
	}

	var keyProp *string
	var useAvb *bool
	var avbAlgorithm *string
	var avbMode *string
	if keyFilegroup != "" {
		keyProp = proptools.StringPtr(":" + keyFilegroup)
		useAvb = proptools.BoolPtr(true)
		avbAlgorithm = proptools.StringPtr("SHA256_RSA4096")
		avbMode = proptools.StringPtr("make_legacy")
	}

	// Create boot image
	ctx.CreateModule(filesystem.OtaRecoveryBootimgFactory, bootimgBaseProps, &struct {
		Boot_image_type *string
		Kernel_prebuilt *string
		Header_version  *string
		Use_avb         *bool
		Avb_private_key *string
		Avb_algorithm   *string
		Avb_mode        *string
		Cmdline         []string
	}{
		Boot_image_type: proptools.StringPtr("boot"),
		Kernel_prebuilt: kernelProp,
		Header_version:  proptools.StringPtr("4"),
		Use_avb:         useAvb,
		Avb_private_key: keyProp,
		Avb_algorithm:   avbAlgorithm,
		Avb_mode:        avbMode,
		Cmdline:         bootCmdline,
	})

	// 4. Create ota_recovery_init_boot_image
	if otaRecoveryBuildInitBoot {
		initBootBaseProps := generateOtaBaseProps(proptools.StringPtr(generatedModuleName(ctx.Config(), "ota_recovery_init_boot_image")), ctx.Config())
		ctx.CreateModule(filesystem.OtaRecoveryBootimgFactory, initBootBaseProps, &struct {
			Stem            *string
			Boot_image_type *string
			Ramdisk_module  *string
			Header_version  *string
			Use_avb         *bool
			Avb_private_key *string
			Avb_algorithm   *string
			Avb_mode        *string
		}{
			Stem:            proptools.StringPtr("ota_recovery_init_boot.img"),
			Boot_image_type: proptools.StringPtr("init_boot"),
			Ramdisk_module:  proptools.StringPtr(generatedModuleNameForPartition(ctx.Config(), "ramdisk")),
			Header_version:  proptools.StringPtr("4"),
			Use_avb:         useAvb,
			Avb_private_key: keyProp,
			Avb_algorithm:   avbAlgorithm,
			Avb_mode:        avbMode,
		})
	}

	// 5. Create ota_recovery_bootconfig
	bootconfigBaseProps := generateOtaBaseProps(proptools.StringPtr(generatedModuleName(ctx.Config(), "ota_recovery_bootconfig")), ctx.Config())
	ctx.CreateModule(filesystem.OtaBootconfigFactory, bootconfigBaseProps, &struct {
		Bootconfig []string
	}{
		Bootconfig: partitionVars.BoardBootconfig,
	})

	// Create ota_recovery_pvmfw and ota_recovery_dtbo dynamically if configured
	var pvmfwName *string
	if ctx.DeviceConfig().BoardUsesPvmfwImage() || android.InList("pvmfw", partitionVars.AbOtaPartitions) {
		pvmfwName = proptools.StringPtr(generatedModuleName(ctx.Config(), "ota_recovery_pvmfw"))
		pvmfwPath := partitionVars.BoardPvmfwBinPrebuilt
		if pvmfwPath != "" {
			ctx.CreateModuleInDirectory(filesystem.OtaRecoveryPvmfwPrebuiltFactory, filepath.Dir(pvmfwPath), &struct {
				Name *string
				Srcs []string
			}{
				Name: pvmfwName,
				Srcs: []string{filepath.Base(pvmfwPath)},
			})
		} else {
			ctx.CreateModule(filesystem.OtaRecoveryPvmfwPrebuiltFactory, &struct {
				Name *string
				Srcs []string
			}{
				Name: pvmfwName,
				Srcs: []string{":pvmfw_img"},
			})
		}
	}

	var dtboName *string
	if ctx.DeviceConfig().BoardPrebuiltDtboImage() != "" || android.InList("dtbo", partitionVars.AbOtaPartitions) {
		dtboName = proptools.StringPtr(generatedModuleName(ctx.Config(), "ota_recovery_dtbo"))
		dtboPath := ctx.DeviceConfig().BoardPrebuiltDtboImage()
		size, _ := strconv.ParseInt(partitionVars.BoardDtboPartitionSize, 0, 64)
		var partitionSize *int64
		if size > 0 {
			partitionSize = proptools.Int64Ptr(size)
		}
		if dtboPath != "" {
			ctx.CreateModuleInDirectory(filesystem.PrebuiltDtboImgFactory, filepath.Dir(dtboPath), &struct {
				Name           *string
				Src            *string
				Partition_size *int64
			}{
				Name:           dtboName,
				Src:            proptools.StringPtr(filepath.Base(dtboPath)),
				Partition_size: partitionSize,
			})
		} else {
			ctx.CreateModule(filesystem.PrebuiltDtboImgFactory, &struct {
				Name           *string
				Src            *string
				Partition_size *int64
			}{
				Name:           dtboName,
				Src:            proptools.StringPtr(":dtboimage"),
				Partition_size: partitionSize,
			})
		}
	}

	// 6. Create ota_recovery_vendor_boot_image
	vendorBootimgBaseProps := generateOtaBaseProps(proptools.StringPtr(generatedModuleName(ctx.Config(), "ota_recovery_vendor_boot_image")), ctx.Config())
	ctx.CreateModule(filesystem.OtaRecoveryBootimgFactory, vendorBootimgBaseProps, &struct {
		Boot_image_type          *string
		Header_version           *string
		Ramdisk_fragment_modules []string
		Bootconfig               *string
		Use_avb                  *bool
		Avb_private_key          *string
		Avb_algorithm            *string
		Avb_mode                 *string
		Cmdline                  []string
		Required                 []string
	}{
		Boot_image_type: proptools.StringPtr("vendor_boot"),
		Header_version:  proptools.StringPtr("4"),
		Ramdisk_fragment_modules: []string{
			generatedModuleName(ctx.Config(), "ota_recovery_ramdisk_image"),
			generatedModuleName(ctx.Config(), "ota_recovery_dlkm_image"),
		},
		Bootconfig:      proptools.StringPtr(":" + generatedModuleName(ctx.Config(), "ota_recovery_bootconfig")),
		Use_avb:         proptools.BoolPtr(true),
		Avb_private_key: proptools.StringPtr(":" + keyFilegroup),
		Avb_algorithm:   proptools.StringPtr("SHA256_RSA4096"),
		Avb_mode:        proptools.StringPtr("make_legacy"),
		Cmdline:         bootCmdline,
		Required:        []string{generatedModuleName(ctx.Config(), "ota_recovery_bootconfig")},
	})

	// 7. Create ota_recovery_vbmeta_image
	vbmetaPartitions := []string{
		generatedModuleName(ctx.Config(), "ota_recovery_boot_image"),
		generatedModuleName(ctx.Config(), "ota_recovery_vendor_boot_image"),
	}
	if otaRecoveryBuildInitBoot {
		vbmetaPartitions = append(vbmetaPartitions, generatedModuleName(ctx.Config(), "ota_recovery_init_boot_image"))
	}
	if pvmfwName != nil {
		vbmetaPartitions = append(vbmetaPartitions, *pvmfwName)
	}
	if dtboName != nil {
		vbmetaPartitions = append(vbmetaPartitions, *dtboName)
	}

	vbmetaBaseProps := generateOtaBaseProps(proptools.StringPtr(generatedModuleName(ctx.Config(), "ota_recovery_vbmeta_image")), ctx.Config())
	var vbmetaKeyProp *string
	if vbmetaKeyFilegroup != "" {
		vbmetaKeyProp = proptools.StringPtr(":" + vbmetaKeyFilegroup)
	}
	ctx.CreateModule(filesystem.OtaRecoveryVbmetaFactory, vbmetaBaseProps, &struct {
		Stem        *string
		Algorithm   *string
		Private_key *string
		Partitions  []string
	}{
		Stem:        proptools.StringPtr("ota_recovery_vbmeta.img"),
		Algorithm:   proptools.StringPtr("SHA256_RSA8192"),
		Private_key: vbmetaKeyProp,
		Partitions:  vbmetaPartitions,
	})

	// 8. Create ota_recovery_container_image
	containerBaseProps := generateOtaBaseProps(proptools.StringPtr(generatedModuleName(ctx.Config(), "ota_recovery_container_image")), ctx.Config())

	var initBootName string
	if otaRecoveryBuildInitBoot {
		initBootName = generatedModuleName(ctx.Config(), "ota_recovery_init_boot_image")
	}

	ctx.CreateModule(filesystem.OtaContainerFactory, containerBaseProps, &struct {
		Stem           *string
		Boot           *string
		Init_boot      *string
		Vendor_boot    *string
		Vbmeta         *string
		Ramdisk_module *string
		Dlkm           *string
		Pvmfw          *string
		Dtbo           *string
	}{
		Stem:           proptools.StringPtr("ota_recovery.img"),
		Boot:           proptools.StringPtr(generatedModuleName(ctx.Config(), "ota_recovery_boot_image")),
		Init_boot:      proptools.StringPtr(initBootName),
		Vendor_boot:    proptools.StringPtr(generatedModuleName(ctx.Config(), "ota_recovery_vendor_boot_image")),
		Vbmeta:         proptools.StringPtr(generatedModuleName(ctx.Config(), "ota_recovery_vbmeta_image")),
		Ramdisk_module: proptools.StringPtr(generatedModuleName(ctx.Config(), "ota_recovery_ramdisk_image")),
		Dlkm:           proptools.StringPtr(generatedModuleName(ctx.Config(), "ota_recovery_dlkm_image")),
		Pvmfw:          pvmfwName,
		Dtbo:           dtboName,
	})

	// 9. Generate the prebuilt kernel modules using f.createPrebuiltKernelModules
	f.createPrebuiltKernelModules(ctx, "ota_recovery_ramdisk")
}
