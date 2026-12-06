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

import unittest
import tempfile
import os
import xml.etree.ElementTree as ET
from merge_sysconfig import merge_sysconfigs

class TestMergeSysconfig(unittest.TestCase):

    def setUp(self):
        self.test_dir = tempfile.TemporaryDirectory()

    def tearDown(self):
        self.test_dir.cleanup()

    def create_temp_file(self, content):
        fd, path = tempfile.mkstemp(dir=self.test_dir.name, suffix=".xml")
        with os.fdopen(fd, 'w') as f:
            f.write(content)
        return path

    def test_merge_basic(self):
        xml1 = """<?xml version="1.0" encoding="utf-8"?>
<config>
    <install-in-user-type package="com.android.foo">
        <install-in user-type="SYSTEM" />
    </install-in-user-type>
</config>
"""
        xml2 = """<?xml version="1.0" encoding="utf-8"?>
<config>
    <install-in-user-type package="com.android.bar">
        <install-in user-type="FULL" />
    </install-in-user-type>
</config>
"""
        path1 = self.create_temp_file(xml1)
        path2 = self.create_temp_file(xml2)
        out_path = os.path.join(self.test_dir.name, "merged.xml")

        merge_sysconfigs(out_path, [path1, path2])

        self.assertTrue(os.path.exists(out_path))
        tree = ET.parse(out_path)
        root = tree.getroot()
        self.assertEqual(root.tag, "config")

        packages = [child.attrib["package"] for child in root if child.tag == "install-in-user-type"]
        self.assertEqual(sorted(packages), ["com.android.bar", "com.android.foo"])

    def test_merge_skip_invalid_root(self):
        xml1 = """<?xml version="1.0" encoding="utf-8"?>
<not-config>
    <install-in-user-type package="com.android.foo">
        <install-in user-type="SYSTEM" />
    </install-in-user-type>
</not-config>
"""
        xml2 = """<?xml version="1.0" encoding="utf-8"?>
<config>
    <install-in-user-type package="com.android.bar">
        <install-in user-type="FULL" />
    </install-in-user-type>
</config>
"""
        path1 = self.create_temp_file(xml1)
        path2 = self.create_temp_file(xml2)
        out_path = os.path.join(self.test_dir.name, "merged.xml")

        merge_sysconfigs(out_path, [path1, path2])

        self.assertTrue(os.path.exists(out_path))
        tree = ET.parse(out_path)
        root = tree.getroot()
        self.assertEqual(root.tag, "config")

        packages = [child.attrib["package"] for child in root if child.tag == "install-in-user-type"]
        self.assertEqual(packages, ["com.android.bar"])

    def test_merge_malformed_xml_exits(self):
        xml1 = """<?xml version="1.0" encoding="utf-8"?>
<config>
    <install-in-user-type package="com.android.foo">
        <!-- Missing closing tag -->
    </install-in-user-type>
"""
        path1 = self.create_temp_file(xml1)
        out_path = os.path.join(self.test_dir.name, "merged.xml")

        with self.assertRaises(SystemExit) as cm:
            merge_sysconfigs(out_path, [path1])
        self.assertEqual(cm.exception.code, 1)

if __name__ == '__main__':
    unittest.main()
