package fsgen

import (
	"testing"

	"android/soong/android"
	"android/soong/cc"
	sbox_proto "android/soong/cmd/sbox/sbox_proto"
	"android/soong/filesystem"
	"android/soong/genrule"
	"android/soong/golang"
	"android/soong/phony"

	"github.com/google/blueprint/proptools"
)

var desktopImagesTestPreparer = android.GroupFixturePreparers(
	android.PrepareForIntegrationTestWithAndroid,
	android.PrepareForTestWithAndroidBuildComponents,
	android.PrepareForTestWithAllowMissingDependencies,
	filesystem.PrepareForTestWithFilesystemBuildComponents,
	genrule.PrepareForTestWithGenRuleBuildComponents,
	cc.PrepareForTestWithCcBuildComponents,
	prepareForTestWithFsgenBuildComponents,
	phony.PrepareForTestWithPhony,
	android.FixtureRegisterWithContext(golang.RegisterGoModuleTypes),
	android.FixtureAddTextFile("zstd_bin", ""),
	android.FixtureAddTextFile("zstd.go", "package main\nfunc main() {}\n"),
	android.FixtureModifyConfig(func(config android.Config) {
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.PackDesktopFilesystemImages = true
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.AndroidDesktopMigrationImage = true
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.ProductBuildDesktopRecoveryImage = true
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.DesktopFirmwareModule = "firmware"
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.BoardAvbKeyPath = "external/avb/testkey.pem"
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.BoardAvbDebugKeyPath = "external/avb/testkey.pem"
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.BoardAvbEnable = true
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.BoardAvbRollbackIndex = "1342"
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.BoardBootHeaderVersion = "4"
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.BoardInitBootHeaderVersion = "4"
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.ProductBuildVendorBootImage = "true"
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.BuildingRamdiskImage = true
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.BuildingVbmetaImage = true
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.ProductBuildBootImage = true
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.ProductBuildInitBootImage = true
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.BoardPrebuiltBootImage = "boot.img"
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.BoardUsesProvisionImage = true
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.ProvisionConsolePort = "ttyS0"
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.ProvisionConsoleBaud = "115200"
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.BoardAvbProvisionKeyPath = "external/avb/testkey.pem"
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.BoardAvbProvisionAlgorithm = "SHA256_RSA4096"
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.ProductProvisionProperties = []string{"ro.provisionable=true"}
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.BoardVendorRamdiskFragments = []string{"dlkm"}
		config.TestProductVariables.BuildingRecoveryImage = proptools.BoolPtr(true)
		config.TestProductVariables.BoardIncludeRecoveryRamdiskInVendorBoot = proptools.BoolPtr(true)
		config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.PartitionQualifiedVariables = map[string]android.PartitionQualifiedVariablesType{
			"vendor_boot":    {BuildingImage: true},
			"vendor_ramdisk": {BuildingImage: true},
			"recovery":       {BuildingImage: true},
			"vbmeta":         {BuildingImage: true},
		}
	}),
	android.FixtureAddTextFile("external/avb/testkey.pem", ""),
	android.FixtureAddTextFile("external/avb/test/data/testkey_rsa4096.pem", ""),
	android.FixtureAddTextFile("device/google/desktop/common/testkeys/testkey_recovery_rsa8192.pem", ""),
	android.FixtureAddTextFile("boot.img", ""),
	android.FixtureAddTextFile("Image", ""),
	android.FixtureMergeMockFs(android.MockFS{
		"ramdisk_node_list/ramdisk_node_list": nil,
		"ramdisk_node_list/Android.bp": []byte(`
			filegroup {
				name: "ramdisk_node_list",
				srcs: ["ramdisk_node_list"],
			}
		`),
		"build/soong/fsgen/Android.bp": []byte(`
			soong_filesystem_creator {
				name: "soong_filesystem_creator",
			}
		`),
		"device/google/desktop/common/testkeys/Android.bp": []byte(`
			filegroup {
				name: "desktop-testkey-recovery-rsa8192",
				srcs: ["testkey_recovery_rsa8192.pem"],
			}
		`),
		"device/google/desktop/common/recovery_media/Android.bp": []byte(`
			filegroup {
				name: "recovery_media",
				srcs: ["recovery_media"],
			}
			filegroup {
				name: "recovery_media_init_rc_config",
				srcs: ["recovery_media.rc"],
			}
			filegroup {
				name: "cgpt",
				srcs: ["cgpt"],
			}
			filegroup {
				name: "dmctl",
				srcs: ["dmctl"],
			}
			filegroup {
				name: "partition-common-device",
				srcs: ["partition-common.sh"],
			}
			filegroup {
				name: "partition-script-device",
				srcs: ["partition-script.sh"],
			}
			filegroup {
				name: "partition-common-cgpt-device",
				srcs: ["partition-common-cgpt.sh"],
			}
		`),
		"device/google/desktop/common/recovery_media/recovery_media":           nil,
		"device/google/desktop/common/recovery_media/recovery_media.rc":        nil,
		"device/google/desktop/common/recovery_media/cgpt":                     nil,
		"device/google/desktop/common/recovery_media/dmctl":                    nil,
		"device/google/desktop/common/recovery_media/partition-common.sh":      nil,
		"device/google/desktop/common/recovery_media/partition-script.sh":      nil,
		"device/google/desktop/common/recovery_media/partition-common-cgpt.sh": nil,
		"device/google/desktop/common/provision/Android.bp": []byte(`
			filegroup {
				name: "provision_daemon",
				srcs: ["provision_daemon"],
			}
			filegroup {
				name: "provision_daemon_init_rc_config",
				srcs: ["provision_daemon.rc"],
			}
			filegroup {
				name: "provision_ui",
				srcs: ["provision_ui"],
			}
			filegroup {
				name: "curl",
				srcs: ["curl"],
			}
			filegroup {
				name: "futility",
				srcs: ["futility"],
			}
			filegroup {
				name: "al-install",
				srcs: ["al-install.sh"],
			}
		`),
		"device/google/desktop/common/provision/provision_daemon":    nil,
		"device/google/desktop/common/provision/provision_daemon.rc": nil,
		"device/google/desktop/common/provision/provision_ui":        nil,
		"device/google/desktop/common/provision/curl":                nil,
		"device/google/desktop/common/provision/futility":            nil,
		"device/google/desktop/common/provision/al-install.sh":       nil,
		"device/google/desktop/recovery/Android.bp": []byte(`
			filegroup {
				name: "test_device-recovery-kernel",
				srcs: ["recovery_kernel.img"],
			}
		`),
		"device/google/desktop/recovery/recovery_kernel.img": nil,
	}),
)

var desktopImagesTestBp = `
	phony {
		name: "pack_image",
		host_supported: true,
	}
	phony {
		name: "pack_migration_image",
		host_supported: true,
	}
	phony {
		name: "cpio",
		host_supported: true,
	}
	phony {
		name: "mkfs.erofs",
		host_supported: true,
	}
	phony {
		name: "desktop_insecure_recovery_image_builder",
		host_supported: true,
	}
	phony {
		name: "sgdisk",
		host_supported: true,
	}
	phony {
		name: "mkuserimg_mke2fs",
		host_supported: true,
	}
	blueprint_go_binary {
		name: "zstd",
		srcs: ["zstd.go"],
	}
	phony {
		name: "desktop_recovery_kernel_builder",
		host_supported: true,
	}
	phony {
		name: "gzip",
		host_supported: true,
	}
	phony {
		name: "toybox",
		host_supported: true,
	}
	filegroup {
		name: "firmware",
		srcs: ["firmware.squashfs"],
	}
	filegroup {
		name: "gen-partition-image",
		srcs: ["partition.img"],
	}
	phony {
		name: "make_provision_ramdisk",
		host_supported: true,
	}
	phony {
		name: "make_vendor_boot_provision",
		host_supported: true,
	}
	phony {
		name: "make_provision_image",
		host_supported: true,
	}
`

func TestDesktopImagesGenerationSpec(t *testing.T) {
	result := android.GroupFixturePreparers(
		desktopImagesTestPreparer,
		android.FixtureModifyConfig(func(config android.Config) {
			config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.ProductBuildRecoveryMedia = true
		}),
	).RunTestWithBp(t, desktopImagesTestBp)

	if len(result.Errs) > 0 {
		for _, err := range result.Errs {
			t.Errorf("Error during test run: %s", err)
		}
		t.FailNow()
	}

	// 1. Verify Main Desktop Image Targets (Makefile lines 8382-8399)
	mainModuleName := generatedModuleName(result.Config, "desktop_image")
	assertSboxCommand(t, result, mainModuleName, "android_arm64_armv8-a", "desktop_image.sbox.textproto", "pack_image")
	assertSboxCommand(t, result, mainModuleName, "android_arm64_armv8-a", "desktop_image.sbox.textproto", "--partition boot.img:")
	assertSboxCommand(t, result, mainModuleName, "android_arm64_armv8-a", "desktop_image.sbox.textproto", "--partition vbmeta.img:")
	assertSboxCommand(t, result, mainModuleName, "android_arm64_armv8-a", "desktop_image.sbox.textproto", "--partition vendor_boot.img:")
	assertSboxCommand(t, result, mainModuleName, "android_arm64_armv8-a", "desktop_image.sbox.textproto", "--partition init_boot.img:")

	mainArchiveName := generatedModuleName(result.Config, "desktop_image_archive")
	assertArchive(t, result, mainArchiveName, "gzip -c", []string{"dist_files", "pack-image-archive"}, nil)

	// 2. Verify Migration Desktop Image Targets (Makefile lines 8485-8501)
	migModuleName := generatedModuleName(result.Config, "desktop_migration_image")
	assertSboxCommand(t, result, migModuleName, "android_arm64_armv8-a", "desktop_image.sbox.textproto", "pack_migration_image")
	assertSboxCommand(t, result, migModuleName, "android_arm64_armv8-a", "desktop_image.sbox.textproto", "--partition boot.img:")
	assertSboxCommand(t, result, migModuleName, "android_arm64_armv8-a", "desktop_image.sbox.textproto", "--partition vbmeta.img:")
	assertSboxCommand(t, result, migModuleName, "android_arm64_armv8-a", "desktop_image.sbox.textproto", "--partition vendor_boot.img:")
	assertSboxCommand(t, result, migModuleName, "android_arm64_armv8-a", "desktop_image.sbox.textproto", "--partition init_boot.img:")

	migArchiveName := generatedModuleName(result.Config, "desktop_migration_image_archive")
	assertArchive(t, result, migArchiveName, "zstd", []string{"dist_files", "pack-migration-image-archive"}, nil)

	// 3. Verify Desktop Recovery Image Targets (Makefile lines 8404-8438)
	recModuleName := generatedModuleName(result.Config, "desktop_recovery_image")
	assertSboxCommand(t, result, recModuleName, "android_arm64_armv8-a", "recovery.sbox.textproto", "--recovery")
	assertSboxCommand(t, result, recModuleName, "android_arm64_armv8-a", "recovery.sbox.textproto", "--rollback_index=1342")

	recArchiveName := generatedModuleName(result.Config, "desktop_recovery_image_archive")
	assertArchive(t, result, recArchiveName, "zstd", []string{"dist_files", "pack-recovery-image-archive"}, nil)

	recZipName := generatedModuleName(result.Config, "desktop_recovery_image_archive_zip")
	assertArchive(t, result, recZipName, "soong_zip", []string{"dist_files", "pack-recovery-image-archive-zip"}, proptools.StringPtr("recovery_util/recovery.zip"))

	// 4. Verify Insecure Desktop Recovery Image Targets (Makefile lines 8443-8476)
	insecModuleName := generatedModuleName(result.Config, "desktop_insecure_recovery_image")
	assertSboxCommand(t, result, insecModuleName, "android_arm64_armv8-a", "insecure_recovery.sbox.textproto", "desktop_insecure_recovery_image_builder")

	insecArchiveName := generatedModuleName(result.Config, "desktop_insecure_recovery_image_archive")
	assertArchive(t, result, insecArchiveName, "zstd", []string{"dist_files", "pack-insecure-recovery-image-archive"}, nil)

	// 5. Verify Desktop Firmware Image (Makefile lines 8485-8491)
	firmwareName := generatedModuleName(result.Config, "desktop_firmware_image")
	assertArchive(t, result, firmwareName, "cp ", []string{"dist_files", "desktop-firmware-image"}, nil)

	// 6. Verify Phony Targets
	deviceModuleName := generatedModuleName(result.Config, "device")
	deviceMod := result.ModuleForTests(t, deviceModuleName, "android_arm64_armv8-a")
	deviceInfo := android.OtherModuleProviderOrDefault(result, deviceMod.Module(), android.CommonModuleInfoProvider)

	if deviceInfo.Phonies == nil {
		t.Fatal("No phony targets registered on device module")
	}
	phonies := deviceInfo.Phonies.Phonies

	assertPhonyTarget := func(t *testing.T, name string, expectedOutput string) {
		t.Helper()
		paths, ok := phonies[name]
		if !ok {
			t.Errorf("Phony target %q not found", name)
			return
		}
		android.AssertStringEquals(t, "phony target output", expectedOutput, paths[0].Base())
	}

	assertPhonyTarget(t, "pack-image", "android-desktop_image.bin")
	assertPhonyTarget(t, "pack-image-archive", "android-desktop_image.bin.gz")
	assertPhonyTarget(t, "pack-migration-image", "android-desktop_migration_image.bin")
	assertPhonyTarget(t, "pack-migration-image-archive", "android-desktop_migration_image.bin.zst")
	assertPhonyTarget(t, "pack-recovery-image", "android-desktop_recovery_image.bin")
	assertPhonyTarget(t, "pack-recovery-image-archive", "android-desktop_recovery_image.bin.zst")
	assertPhonyTarget(t, "pack-recovery-image-archive-zip", "android-desktop_recovery_image.bin.zip")
	assertPhonyTarget(t, "pack-insecure-recovery-image", "android-desktop_insecure_recovery_image.bin")
	assertPhonyTarget(t, "pack-insecure-recovery-image-archive", "android-desktop_insecure_recovery_image.bin.zst")
	assertPhonyTarget(t, "desktop-firmware-image", "test_device-firmware.img")

	// 7. Verify Desktop Provision Image Targets
	provModuleName := generatedModuleName(result.Config, "desktop_provision_image")
	recoveryModuleName := generatedModuleNameForPartition(result.Config, "recovery")
	assertSboxCommand(t, result, provModuleName, "android_arm64_armv8-a", "provision.sbox.textproto", "pack_image")
	assertSboxCommand(t, result, provModuleName, "android_arm64_armv8-a", "provision.sbox.textproto", recoveryModuleName)
	assertSboxCommand(t, result, provModuleName, "android_arm64_armv8-a", "provision.sbox.textproto", "vendor_ramdisk_fragment_dlkm")

	provArchiveName := generatedModuleName(result.Config, "desktop_provision_image_archive")
	assertArchive(t, result, provArchiveName, "zstd", []string{"dist_files", "pack-provision-image-archive"}, nil)

	assertPhonyTarget(t, "pack-provision-image", "provision.bin")
	assertPhonyTarget(t, "pack-provision-image-archive", "provision.bin.zst")
}

func getSboxProtoForTest(t *testing.T, result *android.TestResult, params android.TestingBuildParams) *sbox_proto.Manifest {
	t.Helper()
	return android.RuleBuilderSboxProtoForTests(t, result.TestContext, params)
}

func assertSboxCommand(t *testing.T, result *android.TestResult, name, variant, outputName, expectedCmd string) {
	t.Helper()
	mod := result.ModuleForTests(t, name, variant)
	sbox := getSboxProtoForTest(t, result, mod.Output(outputName))
	android.AssertStringDoesContain(t, name+" command", sbox.Commands[0].GetCommand(), expectedCmd)
}

func assertSboxCommandDoesNotContain(t *testing.T, result *android.TestResult, name, variant, outputName, unexpectedCmd string) {
	t.Helper()
	mod := result.ModuleForTests(t, name, variant)
	sbox := getSboxProtoForTest(t, result, mod.Output(outputName))
	android.AssertStringDoesNotContain(t, name+" command", sbox.Commands[0].GetCommand(), unexpectedCmd)
}

func assertArchive(t *testing.T, result *android.TestResult, name, expectedCmd string, distTargets []string, distDest *string) {
	t.Helper()
	mod := result.ModuleForTests(t, name, "")
	sbox := getSboxProtoForTest(t, result, mod.Output("genrule.sbox.textproto"))
	android.AssertStringDoesContain(t, name+" command", sbox.Commands[0].GetCommand(), expectedCmd)

	info := android.OtherModuleProviderOrDefault(result, mod.Module(), android.CommonModuleInfoProvider)
	android.AssertIntEquals(t, name+" dists count", 1, len(info.Dists))
	android.AssertArrayString(t, name+" dist targets", info.Dists[0].Targets, distTargets)
	if distDest != nil {
		android.AssertStringEquals(t, name+" dist dest", *distDest, *info.Dists[0].Dest)
	}
}

func TestCreateDesktopRecoveryImage_PrebuiltKernel(t *testing.T) {
	result := android.GroupFixturePreparers(
		desktopImagesTestPreparer,
		android.FixtureModifyConfig(func(config android.Config) {
			config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.ProductBuildRecoveryMedia = false
		}),
	).RunTestWithBp(t, desktopImagesTestBp)

	if len(result.Errs) > 0 {
		for _, err := range result.Errs {
			t.Errorf("Error during test run: %s", err)
		}
		t.FailNow()
	}

	recModuleName := generatedModuleName(result.Config, "desktop_recovery_image")
	assertSboxCommand(t, result, recModuleName, "android_arm64_armv8-a", "recovery.sbox.textproto", "cp ")
}

func TestDesktopProvisionImage_NoRecoveryRamdisk(t *testing.T) {
	t.Parallel()
	result := android.GroupFixturePreparers(
		desktopImagesTestPreparer,
		android.FixtureModifyConfig(func(config android.Config) {
			config.TestProductVariables.BoardIncludeRecoveryRamdiskInVendorBoot = proptools.BoolPtr(false)
		}),
	).RunTestWithBp(t, desktopImagesTestBp)

	if len(result.Errs) > 0 {
		for _, err := range result.Errs {
			t.Errorf("Error during test run: %s", err)
		}
		t.FailNow()
	}

	provModuleName := generatedModuleName(result.Config, "desktop_provision_image")
	recoveryModuleName := generatedModuleNameForPartition(result.Config, "recovery")
	assertSboxCommand(t, result, provModuleName, "android_arm64_armv8-a", "provision.sbox.textproto", "pack_image")
	assertSboxCommand(t, result, provModuleName, "android_arm64_armv8-a", "provision.sbox.textproto", "vendor_ramdisk_fragment_dlkm")
	assertSboxCommandDoesNotContain(t, result, provModuleName, "android_arm64_armv8-a", "provision.sbox.textproto", recoveryModuleName)
}

func TestDesktopImagesGeneration_CustomPartitions(t *testing.T) {
	result := android.GroupFixturePreparers(
		desktopImagesTestPreparer,
		android.FixtureModifyConfig(func(config android.Config) {
			config.TestProductVariables.PartitionVarsForSoongMigrationOnlyDoNotUse.CustomImagesPartitions = []string{
				"custom1",
				"test_device_signed_recovery_kernel",
			}
		}),
	).RunTestWithBp(t, desktopImagesTestBp+`
		android_filesystem {
			name: "custom1",
		}
		android_filesystem {
			name: "test_device_signed_recovery_kernel",
		}
	`)

	if len(result.Errs) > 0 {
		for _, err := range result.Errs {
			t.Errorf("Error during test run: %s", err)
		}
		t.FailNow()
	}

	mainModuleName := generatedModuleName(result.Config, "desktop_image")
	assertSboxCommand(t, result, mainModuleName, "android_arm64_armv8-a", "desktop_image.sbox.textproto", "--partition custom1.img:")
	assertSboxCommandDoesNotContain(t, result, mainModuleName, "android_arm64_armv8-a", "desktop_image.sbox.textproto", "test_device_signed_recovery_kernel")

	migModuleName := generatedModuleName(result.Config, "desktop_migration_image")
	assertSboxCommand(t, result, migModuleName, "android_arm64_armv8-a", "desktop_image.sbox.textproto", "--partition custom1.img:")
	assertSboxCommandDoesNotContain(t, result, migModuleName, "android_arm64_armv8-a", "desktop_image.sbox.textproto", "test_device_signed_recovery_kernel")
}
