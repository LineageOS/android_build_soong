#!/usr/bin/env python3
#
# Copyright (C) 2026 The Android Open Source Project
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

"""Populates `cipd_cache` with the packages needed to build Android.

This script can be used to populate `cipd_cache` with the packages needed
to build a given set of product configurations. Once this is done, the
build can run with no network access by configuring this as the CIPD cache
directory.

Typical usage for this script:
$ build/soong/scripts/update_cipd_cache.py aosp_cf_x86_64_phone-trunk_staging
"""

import argparse
import json
import os
import subprocess
import sys
import tempfile


def get_top() -> str:
  path = '.'
  while not os.path.isfile(os.path.join(path, 'build/soong/soong_ui.bash')):
    if os.path.abspath(path) == '/':
      sys.exit('Could not find android source tree root.')
    path = os.path.join(path, '..')
  return os.path.abspath(path)


def parse_args():
  parser = argparse.ArgumentParser()
  parser.add_argument('target', nargs='+', help='one or more target names')
  return parser.parse_args()


def main():
  try:
    cipd_dir = {
        'linux': 'linux-x86',
        'darwin': 'darwin-x86',
    }[sys.platform]
  except KeyError as e:
    raise NotImplementedError(f'Unsupported platform: {sys.platform}') from e

  os.chdir(get_top())

  args = parse_args()
  targets = set()
  for t in args.target:
    c = t.count('-')
    if c == 0:
      raise ValueError(
          f'malformed target {t}: must be product-release or'
          ' product-release-variant'
      )
    elif c == 1:
      # If just a product-release is given, include all variants.
      for variant in ['eng', 'userdebug', 'user']:
        targets.add(f'{t}-{variant}')
    else:
      # This is a specific variant
      targets.add(t)

  packages = []
  with tempfile.TemporaryDirectory(dir=os.getcwd()) as soong_cipd_out:
    manifest = os.path.join(
        soong_cipd_out, 'soong', 'cipd_manifest', 'cipd_packages.json'
    )
    for t in sorted(targets):
      print(f'Generating packages for {t}...')
      product, release, variant = t.split('-', 2)
      try:
        subprocess.run(
            [
                os.path.join(os.getcwd(), 'build', 'soong', 'soong_ui.bash'),
                '--make-mode',
                'cipd_manifest',
            ],
            # Only print output on error, since it is very verbose.
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            check=True,
            text=True,
            env=os.environ
            | {
                'SOONG_CIPD_ONLY_MODE': '1',
                'SOONG_RUN_CIPD_PROXY_SERVER': 'false',
                'USE_RBE': 'false',
                'TARGET_PRODUCT': product,
                'TARGET_RELEASE': release,
                'TARGET_VARIANT': variant,
                'OUT_DIR': os.path.basename(soong_cipd_out),
            },
        )
      except subprocess.CalledProcessError as e:
        raise RuntimeError(
            f'soong_ui failed with error {e.returncode}:\noutput: {e.stdout}'
        ) from e

      # manifest will be regenerated for each target.
      with open(manifest, 'r') as package_manifest:
        packages.extend(json.load(package_manifest))

    # Merge all of the resolved versions files. We assume they do not contain
    # any conflicting tag-to-instance mappings.
    resolved_versions_files = set(p['resolved_versions_file'] for p in packages)
    resolved_versions_out = os.path.join(
        soong_cipd_out, 'resolved_versions.txt'
    )
    with open(resolved_versions_out, 'w') as f:
      for rvf in resolved_versions_files:
        with open(rvf, 'r') as g:
          for l in g:
            f.write(l)
          f.write('\n')

    # Write a merged ensure file with all of the packages, placed in a
    # per-package+version subdirectory.
    package_versions = set((p['package'], p['version']) for p in packages)
    ensure_out = os.path.join(soong_cipd_out, 'ensure.txt')
    with open(ensure_out, 'w') as f:
      f.write('$ResolvedVersions resolved_versions.txt\n')
      for p in package_versions:
        f.write(f'{p[0]} {p[1]}\n')

    print('Downloading packages...')
    subprocess.run(
        [
            os.path.join('prebuilts', 'cipd', cipd_dir, 'cipd'),
            'cache-prepare',
            '-trim',
            '-ensure-file',
            ensure_out,
            '-log-level',
            'error',
            'cipd_cache',
        ],
        check=True,
    )
    print('All packages downloaded to `cipd_cache`')


if __name__ == '__main__':
  main()
