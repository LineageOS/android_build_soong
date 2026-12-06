// Copyright 2021 Google Inc. All rights reserved.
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
	"android/soong/cc"
	"android/soong/etc"
	"android/soong/phony"
)

var PrepareForTestWithFilesystemBuildComponents = android.GroupFixturePreparers(
	android.FixtureRegisterWithContext(registerBuildComponents),
	android.PrepareForTestWithHostTools(
		"conv_linker_config", "avbtool", "aapt2", "apksigner", "soong_zip", "sbox", "mkbootimg", "verity_utils", "avb_openssl", "unpack_bootimg", "sefcontext_compile",
		"build_image", "fec", "apexd_host", "checkvintf", "zipsync", "dexopt_generate_common_context", "dexopt_generate_bucket_context", "dexopt_compile_bucket", "profman", "derive_classpath", "aprotoc", "openssl", "fileslist", "merge_sysconfig", "host_init_verifier", "mkbootfs", "lz4", "mtools",
		"debugfs", "fsck.erofs", "aconfig", "dep_fixer", "file_list_diff", "zopflipng", "fs_config", "fsverity_metadata_generator", "fsverity_manifest_generator", "fsverity",
	),
)
var PrepareForTestWithAndroidDeviceComponents = android.GroupFixturePreparers(
	android.FixtureRegisterWithContext(func(ctx android.RegistrationContext) {
		ctx.RegisterModuleType("android_device", AndroidDeviceFactory)
		ctx.RegisterModuleType("build_prop", android.BuildPropFactory)
	}),
	phony.PrepareForTestWithPhony,
	cc.PrepareForTestWithCcBuildComponents,
	cc.PrepareForTestWithCcDefaultModules,
	etc.PrepareForTestWithPrebuiltEtc,
	android.PrepareForTestWithHostTools(
		"host_init_verifier",
		"acp",
		"merge_zips",
		"soong_zip",
		"symbols_map",
		"check_partition_sizes",
		"file_list_diff",
		"check_radio_versions",
		"apex-ls",
		"apex_sepolicy_tests",
		"extract_kernel",
		"lz4",
		"img_from_target_files",
		"build_super_image",
		"zip2zip",
		"lpmake",
		"treble_labeling_tests",
		"aapt2",
		"generate-self-extracting-archive",
		"zipsync",
		"fontchain_linter",
		"find_shareduid_violation",
		"apexd_host",
		"checkvintf",
		"ota_from_target_files",
		"delta_generator",
		"simg2img",
		"signapk",
		"sbox",
		"dep_fixer",
		"mkbootfs",
		"merge_sysconfig",
		"aconfig",
		"acp",
		"add_img_to_target_files",
		"fs_config",
		"mkfs.erofs",
		"mkbootimg",
		"libcutils",
	),
	android.SetBuildDateFileEnvVarForTests(),
	android.PrepareForTestWithHostTools(
		"gen_build_prop",
		"post_process_props",
	),
	android.FixtureMergeMockFs(android.MockFS{
		"images/Android.bp": []byte(`
			android_filesystem {
				name: "system_image",
				base_dir: "system",
			}
			android_filesystem {
				name: "vendor_image",
			}
			android_filesystem {
				name: "product_image",
			}
			android_filesystem {
				name: "odm_image",
			}
			android_filesystem {
				name: "system_ext_image",
			}

			prebuilt_etc { name: "passwd_system", src: "passwd" }
			prebuilt_etc { name: "passwd_system_ext", src: "passwd" }
			prebuilt_etc { name: "passwd_vendor", src: "passwd" }
			prebuilt_etc { name: "passwd_odm", src: "passwd" }
			prebuilt_etc { name: "passwd_product", src: "passwd" }

			prebuilt_etc { name: "plat_property_contexts", src: "props" }
			prebuilt_etc { name: "system_ext_property_contexts", src: "props" }
			prebuilt_etc { name: "vendor_property_contexts", src: "props" }
			prebuilt_etc { name: "odm_property_contexts", src: "props" }
			prebuilt_etc { name: "product_property_contexts", src: "props" }
		`),
		"android_device_files/Android.bp": []byte(`
			phony {
				name: "file_contexts_bin_gen",
			}
			cc_library {
				name: "liblz4",
				host_supported: true,
				stl: "none",
				system_shared_libs: [],
			}
			phony {
				name: "precompiled_sepolicy_without_vendor",
			}
		`),
		"prop/Android.bp": []byte(`
            build_prop {
                name: "system-build.prop",
                stem: "build.prop",
            }
		`),
		"build/make/target/product/security/test_key": nil,
	}),
)
