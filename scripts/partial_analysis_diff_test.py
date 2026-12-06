#!/usr/bin/env python3
#
# Copyright 2026 The Android Open Source Project
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#      http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.
#

"""Diff test for verifying correctness of Soong Partial Analysis.

This script compares the output partition image files generated under
partial analysis (SOONG_PARTIAL_ANALYSIS=droid) against those generated
by a standard full build.

Workflow:
  1. Performs a partial analysis build (SOONG_PARTIAL_ANALYSIS=droid) of the 'droid' target for a given target product.
  2. Computes SHA256 hashes of all partition image files in $ANDROID_PRODUCT_OUT.
  3. Performs a standard full build of the same target.
  4. Computes SHA256 hashes of all partition image files from the standard build.
  5. Compares the image SHA256 hashes between the two builds and reports any non-allowlisted diffs.
  6. Archives build logs and Ninja build graphs into the dist directory for triage.
"""

import argparse
import hashlib
import os
import shutil
import subprocess
import sys
import zipfile

from ninja_determinism_test import Product, get_top, transitively_included_ninja_files

# List of partition image files in $ANDROID_PRODUCT_OUT to compare between builds.
_INSTALLED_IMG_FILES = [
    "boot.img",
    "bootloader.img",
    "dtbo.img",
    "product.img",
    "pvmfw.img",
    "ramdisk.img",
    "super.img",
    "system_dlkm.img",
    "system_ext.img",
    "system_other.img",
    "system.img",
    "userdata.img",
    "vbmeta.img",
    "vbmeta_system.img",
    "vbmeta_vendor.img",
    "vendor_boot.img",
    "vendor_dlkm.img",
    "vendor.img",
    "vendor_kernel_boot.img",
    "vendor_ramdisk.img",
]

# Allowlist of image files whose SHA256 hashes are allowed to differ between builds
# (e.g. userdata.img which may contain non-deterministic timestamps or seed data).
# TODO (b/435530838): Remove or shrink this allowlist as non-determinism is eliminated.
_INSTALLED_IMG_FILES_SHA_DIFF_ALLOWLIST = [
    "userdata.img",
]


def is_env_true(e: str) -> bool:
    """Returns True if the specified environment variable represents a truthy value (1, y, yes, true, on)."""
    value = os.environ.get(e, '').lower()
    return value in ('1', 'y', 'yes', 'on', 'true')


def run_build_droid(product: Product, partial_analysis: bool) -> bool:
    """Executes a clean build of the 'droid' target.

    Args:
        product: The target Product configuration (product name, release, variant).
        partial_analysis: If True, sets SOONG_PARTIAL_ANALYSIS=droid during the build.

    Returns:
        True if both the 'installclean' and 'droid' build steps succeed, False otherwise.
    """
    # Configure SOONG_PARTIAL_ANALYSIS=droid when requested.
    partial_analysis_args = ['SOONG_PARTIAL_ANALYSIS=droid'] if partial_analysis else []

    out_dir = os.getenv('OUT_DIR', 'out')
    if not os.path.exists(out_dir):
        os.mkdir(out_dir)

    # Inner function captures execution and logging so we can ensure
    # move_artifacts_to_subfolder() runs regardless of success or failure.
    def inner() -> bool:
        build_log_path = os.path.join(out_dir, 'build.log')
        with open(build_log_path, 'wb') as f:
            # Step 1: Run 'installclean' to ensure a clean partition state before building.
            result = subprocess.run([
                'build/soong/soong_ui.bash',
                '--make-mode',
                'USE_RBE=true',
                'BUILD_DATETIME=1',
                'USE_FIXED_TIMESTAMP_IMG_FILES=true',
                'DISABLE_NOTICE_XML_GENERATION=true',
                # TODO: re-enable this- 'RUN_BUILD_TESTS=true',
                f'TARGET_PRODUCT={product.product}',
                f'TARGET_RELEASE={product.release}',
                f'TARGET_BUILD_VARIANT={product.variant}',
                'installclean',
                *partial_analysis_args,
            ], stdout=f, stderr=subprocess.STDOUT, env=os.environ)

            if result.returncode != 0:
                return False

            # Step 2: Run the full 'droid' build target.
            result = subprocess.run([
                'build/soong/soong_ui.bash',
                '--make-mode',
                'USE_RBE=true',
                'BUILD_DATETIME=1',
                'USE_FIXED_TIMESTAMP_IMG_FILES=true',
                'DISABLE_NOTICE_XML_GENERATION=true',
                # TODO: re-enable this- 'RUN_BUILD_TESTS=true',
                f'TARGET_PRODUCT={product.product}',
                f'TARGET_RELEASE={product.release}',
                f'TARGET_BUILD_VARIANT={product.variant}',
                'droid',
                *partial_analysis_args,
            ], stdout=f, stderr=subprocess.STDOUT, env=os.environ)

            if result.returncode != 0:
                return False

        return True

    succeeded = inner()
    # Save build logs and Ninja graph to dist subfolder for post-mortem analysis.
    move_artifacts_to_subfolder(product, partial_analysis)
    return succeeded


def get_sub_dist_dir(product: Product, partial_analysis: bool = None) -> str:
    """Computes the dist output subdirectory for archiving test artifacts for a given product and build mode.

    Args:
        product: The Product configuration.
        partial_analysis: True for partial analysis build artifacts, False for standard build artifacts,
                          None for the base comparison directory.

    Returns:
        Absolute path to the distribution subdirectory (e.g. out/dist/partial_analysis_diffs/<product>/standard).
    """
    subdir = os.path.join('partial_analysis_diffs', product.product)
    if partial_analysis is not None:
        subdir = os.path.join(subdir, "partial_analysis" if partial_analysis else "standard")

    out_dir = os.getenv('OUT_DIR', 'out')
    dist_dir = os.getenv('DIST_DIR', os.path.join(out_dir, 'dist'))
    return os.path.join(dist_dir, subdir)


def zip_ninja_files(subdistdir: str, product: Product):
    """Archives all transitively included Ninja files into ninja_files.zip within subdistdir.

    This helps debug any structural build graph differences between standard and partial analysis builds.
    """
    out_dir = os.getenv('OUT_DIR', 'out')
    root_dir = os.path.dirname(out_dir)
    root_ninja_name = f'combined-{product.product}.ninja'
    if is_env_true('EMMA_INSTRUMENT'):
        root_ninja_name = f'combined-{product.product}.coverage.ninja'
    root_ninja_name = os.path.join(out_dir, root_ninja_name)
    if not os.path.isfile(root_ninja_name):
        return

    files_to_zip = transitively_included_ninja_files(out_dir, root_ninja_name, {})
    zip_filename = os.path.join(subdistdir, "ninja_files.zip")
    with zipfile.ZipFile(zip_filename, 'w', compression=zipfile.ZIP_DEFLATED) as zipf:
        for file in files_to_zip:
            zipf.write(filename=file, arcname=os.path.relpath(file, root_dir))


def move_artifacts_to_subfolder(product: Product, partial_analysis: bool):
    """Copies build logs and archives Ninja build graphs to the designated distribution subfolder."""
    out_dir = os.getenv('OUT_DIR', 'out')
    subdistdir = get_sub_dist_dir(product, partial_analysis)
    if os.path.exists(subdistdir):
        shutil.rmtree(subdistdir)
    os.makedirs(subdistdir)

    # Archive Ninja build graph.
    zip_ninja_files(subdistdir, product)

    # Copy build log file to subdistdir.
    build_log = os.path.join(out_dir, 'build.log')
    if os.path.isfile(build_log):
        shutil.copy(build_log, os.path.join(subdistdir, os.path.basename(build_log)))


def get_comparison_report_path(product: Product) -> str:
    """Returns the path to the text file where comparison differences are logged."""
    return os.path.join(get_sub_dist_dir(product), 'comparison_report.txt')


def get_installed_img_sha(path: str) -> str:
    """Computes and returns the SHA256 checksum of a file, reading in 1 MB chunks."""
    sha256_hash = hashlib.sha256()
    chunk_size = 1024 * 1024  # 1 MB
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(chunk_size), b""):
            sha256_hash.update(chunk)
    return sha256_hash.hexdigest()


def get_installed_img_sha_map(product: Product) -> dict[str, str]:
    """Scans $ANDROID_PRODUCT_OUT for installed partition image files and returns a dictionary of filename -> SHA256 hash.

    Args:
        product: The Product configuration.

    Returns:
        Dictionary mapping image filenames (e.g. 'system.img') to their SHA256 hex string.
    """
    out_dir = os.getenv('OUT_DIR', 'out')
    install_dir = os.path.join(out_dir, "target", "product", product.product)
    img_sha_map = {}
    for img in _INSTALLED_IMG_FILES:
        img_path = os.path.join(install_dir, img)
        # Skip optional images that are not built for this target product (e.g., dtbo.img).
        if os.path.exists(img_path):
            img_sha_map[img] = get_installed_img_sha(img_path)

    return img_sha_map


def compare_installed_img_sha_maps(product: Product,
                                   partial_analysis_map: dict[str, str],
                                   standard_map: dict[str, str]) -> bool:
    """Compares partition image SHA256 hashes between partial analysis and standard builds.

    Writes detailed diff results to the comparison report file. Non-allowlisted differences
    or missing image files will cause this function to return False.

    Args:
        product: The Product configuration.
        partial_analysis_map: Map of image filename -> SHA256 hash from the partial analysis build.
        standard_map: Map of image filename -> SHA256 hash from the standard build.

    Returns:
        True if all non-allowlisted image files are identical, False if any non-allowlisted diffs exist.
    """
    all_keys = sorted(list(partial_analysis_map.keys() | standard_map.keys()))
    all_identical = True

    # Append comparison results to report file.
    with open(get_comparison_report_path(product), 'at') as file:
        for key in all_keys:
            allowlisted = key in _INSTALLED_IMG_FILES_SHA_DIFF_ALLOWLIST
            allowlisted_str = "ALLOWLISTED" if allowlisted else "NOT ALLOWLISTED"
            if key not in partial_analysis_map:
                print(f'$ANDROID_PRODUCT_OUT/{key} not found in partial analysis droid builds ({allowlisted_str})', file=file)
                all_identical = all_identical and allowlisted
            elif key not in standard_map:
                print(f'$ANDROID_PRODUCT_OUT/{key} not found in standard droid builds ({allowlisted_str})', file=file)
                all_identical = all_identical and allowlisted
            elif partial_analysis_map[key] != standard_map[key]:
                print(f'$ANDROID_PRODUCT_OUT/{key} sha value differ between partial analysis build and standard build ({allowlisted_str})', file=file)
                all_identical = all_identical and allowlisted

    return all_identical


def parse_args():
    """Parses command-line arguments."""
    parser = argparse.ArgumentParser(
        description="Diff test for verifying correctness of Soong Partial Analysis."
    )
    parser.add_argument("products", nargs='+', help="One or more target product names (e.g. aosp_cf_x86_64_only_phone)")
    parser.add_argument("--release", "-r", default="trunk_staging", help="Target release configuration (default: trunk_staging)")
    return parser.parse_args()


def main():
    """Main entrypoint for running the partial analysis diff test."""
    os.chdir(get_top())
    args = parse_args()

    products = [
        Product(
            p,
            args.release,
            'userdebug',
        ) for p in args.products
    ]

    target_files_differ_products = []
    standard_build_failed_products = []
    partial_analysis_build_failed_products = []

    for product in products:
        # Step 1: Run partial analysis build and collect image SHA map.
        partial_analysis = True
        partial_analysis_success = run_build_droid(product, partial_analysis)
        partial_analysis_installed_img_sha_map = None
        if partial_analysis_success:
            partial_analysis_installed_img_sha_map = get_installed_img_sha_map(product)
        else:
            partial_analysis_build_failed_products.append(product)

        # Step 2: Run standard build and collect image SHA map.
        partial_analysis = False
        standard_success = run_build_droid(product, partial_analysis)
        standard_installed_img_sha_map = None
        if standard_success:
            standard_installed_img_sha_map = get_installed_img_sha_map(product)
        else:
            standard_build_failed_products.append(product)

        # Step 3: Compare image SHA maps if both builds completed successfully.
        if partial_analysis_installed_img_sha_map and standard_installed_img_sha_map:
            if not compare_installed_img_sha_maps(product, partial_analysis_installed_img_sha_map, standard_installed_img_sha_map):
                target_files_differ_products.append(product)

        print(f"Diff test for {product.product} completed.")

    # Print error summary for any failed builds or image diffs.
    for p in partial_analysis_build_failed_products:
        print(f"{p.product}: partial analysis build failed. Please check build log in out/dist/partial_analysis_diffs/{p.product}/partial_analysis/build.log", file=sys.stderr)
    for p in standard_build_failed_products:
        print(f"{p.product}: standard build failed. Please check build log in out/dist/partial_analysis_diffs/{p.product}/standard/build.log", file=sys.stderr)
    for p in target_files_differ_products:
        print(f"{p.product}: image files in $ANDROID_PRODUCT_OUT differ", file=sys.stderr)

    # Print comparison report if testing a single product.
    if len(products) == 1:
        report = get_comparison_report_path(products[0])
        if os.path.isfile(report):
            with open(report) as f:
                print(f.read(), file=sys.stderr)

    # Exit with failure status if any builds failed or images differed.
    if standard_build_failed_products or partial_analysis_build_failed_products or target_files_differ_products:
        sys.exit(1)
    else:
        print("Image files in $ANDROID_PRODUCT_OUT are identical between standard build and partial analysis build")


if __name__ == "__main__":
    main()
