#!/usr/bin/env python3
# Copyright 2026 Google Inc. All rights reserved.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

import sys
import xml.etree.ElementTree as ET

import argparse

def merge_sysconfigs(output_path, input_paths):
    root = ET.Element('config')

    for path in input_paths:
        try:
            tree = ET.parse(path)
            file_root = tree.getroot()
            if file_root.tag != 'config':
                print(f"Warning: Skipping {path} as root tag is not 'config'")
                continue
            for child in file_root:
                # Note: Build-time duplicate/conflict resolution is intentionally omitted here.
                # Resolution for duplicate or conflicting entries is handled at runtime by
                # SystemConfig.java or further downstream, e.g. by UserSystemPackageInstaller.java.
                root.append(child)

        except Exception as e:
            print(f"Error parsing {path}: {e}", file=sys.stderr)
            sys.exit(1)

    # Try to indent for readability (Python 3.9+)
    try:
        ET.indent(root, space="    ", level=0)
    except AttributeError:
        pass

    tree = ET.ElementTree(root)
    tree.write(output_path, encoding='utf-8', xml_declaration=True)

if __name__ == '__main__':
    parser = argparse.ArgumentParser(description="Merge multiple SysConfig XML files into a single output file.")
    parser.add_argument("output_file", help="Path to the merged XML output file.")
    parser.add_argument("input_files", nargs='+', help="One or more XML input files to merge.")
    args = parser.parse_args()

    merge_sysconfigs(args.output_file, args.input_files)

