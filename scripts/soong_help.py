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

import os
import sys
import argparse

import soong_docs_pb2

MODULE_HELP_TEMPLATE = """
# {name}

{synopsis}

## Properties
{props_tree}

Use 'soong_help {name} <property_name>' to see details.
"""

PROPERTY_HELP_TEMPLATE = """
## {module_name} -> {property_name}
{doc}
"""

def get_top() -> str:
  path = '.'
  while not os.path.isfile(os.path.join(path, 'build/soong/soong_ui.bash')):
    if os.path.abspath(path) == '/':
      sys.exit('Could not find android source tree root.')
    path = os.path.join(path, '..')
  return os.path.abspath(path)

def find_soong_docs_pb():
    os.chdir(get_top())
    out_dir = os.environ.get("OUT_DIR", "out")

    soong_docs_pb_path = os.path.join(out_dir, "soong/docs/soong_docs.pb")
    if os.path.exists(soong_docs_pb_path):
        return soong_docs_pb_path

    return None

def format_property_name_tree(prop, indent=0):
    name = prop.name
    typ = prop.type
    children = prop.properties

    # Inline anonymous child type if parent has no type
    while not typ and len(children) == 1 and not children[0].name:
        typ = children[0].type
        children = children[0].properties

    lines = []
    prefix = "  " * indent
    lines.append(f"{prefix}- {name} ({typ})")

    for child in children:
        lines.extend(format_property_name_tree(child, indent + 1))

    return lines

def format_property(prop, indent=0):
    name = prop.name
    typ = prop.type
    text = prop.text
    children = prop.properties

    # Inline anonymous child documentation if parent has no type
    while not typ and len(children) == 1 and not children[0].name:
        typ = children[0].type
        if not text and children[0].text:
            text = children[0].text
        children = children[0].properties

    lines = []
    prefix = "  " * indent
    inner_prefix = "  " * (indent + 1)

    lines.append(f"{prefix}* **{name}** ({typ})")

    if prop.other_names:
        lines.append(f"{inner_prefix}Other names: {', '.join(prop.other_names)}")

    if text:
        text_content = text.strip()
        for line in text_content.split('\n'):
            lines.append(f"{inner_prefix}{line}")

    if prop.default:
        lines.append(f"{inner_prefix}Default: {prop.default}")

    for child in children:
        lines.append("") # Add a blank line before sub-properties for readability
        lines.extend(format_property(child, indent + 1))

    return lines

def lookup_property(properties, prop_name):
    if not prop_name:
        return None

    # 1. Try exact match (some properties may have dots in their names if flattened)
    for p in properties:
        if p.name == prop_name:
            return p

    # 2. Try dot-separated property traversal
    if '.' in prop_name:
        parts = prop_name.split('.')
        parent_name = '.'.join(parts[:-1])
        remainder = parts[-1]
        for p in properties:
            if p.name == parent_name:
                return lookup_property(p.properties, remainder)

    return None

def main():
    parser = argparse.ArgumentParser(description="Query Soong module documentation.")
    parser.add_argument("module", help="The module type name (e.g., cc_library)")
    parser.add_argument("property", nargs="?", help="Specific property to query (e.g., arch.arm.srcs)")
    args = parser.parse_args()

    docs_path = find_soong_docs_pb()
    if not docs_path:
        print("Error: soong_docs.pb not found. Run 'm soong_docs' first.", file=sys.stderr)
        sys.exit(1)

    docs = soong_docs_pb2.Docs()
    with open(docs_path, 'rb') as f:
        docs.ParseFromString(f.read())

    module_data = None
    for mt in docs.module_types:
        if mt.name == args.module:
            module_data = mt
            break

    if not module_data:
        sys.exit(f"Error: Module type '{args.module}' not found.")

    if not args.property:
        # Show module summary and property tree
        synopsis = module_data.synopsis.strip() if module_data.synopsis else ""
        props_tree = "\n".join("\n".join(format_property_name_tree(prop)) for prop in module_data.properties)
        print(MODULE_HELP_TEMPLATE.format(
            name=module_data.name,
            synopsis=synopsis,
            props_tree=props_tree
        ))
    else:
        # Search for a specific property
        match = lookup_property(module_data.properties, args.property)

        if match:
            doc = "\n".join(format_property(match))
            print(PROPERTY_HELP_TEMPLATE.format(
                module_name=module_data.name,
                property_name=args.property,
                doc=doc
            ))
        else:
            sys.exit(f"Error: Property '{args.property}' not found in '{module_data.name}'.")

if __name__ == "__main__":
    main()
