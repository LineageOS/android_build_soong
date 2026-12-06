import os
import unittest
from unittest.mock import patch
from api.env import BuildContext
from interface.errors import ToolError

class TestEnvConsistency(unittest.TestCase):
    def setUp(self):
        self.product = "mock_product"
        self.release = "mock_release"
        self.variant = "mock_variant"
        self.ctx = BuildContext(self.product, self.release, self.variant)

    def test_restricted_env_vars(self):
        with self.assertRaises(ToolError) as cm:
            BuildContext("p", "r", "v", env_overrides={"TARGET_PRODUCT": "bad"})
        self.assertIn("reserved and cannot be passed in env_vars", str(cm.exception))

        with self.assertRaises(ToolError) as cm:
            BuildContext("p", "r", "v", env_overrides={"TARGET_RELEASE": "bad"})
        self.assertIn("reserved", str(cm.exception))

        with self.assertRaises(ToolError) as cm:
            BuildContext("p", "r", "v", env_overrides={"TARGET_BUILD_VARIANT": "bad"})
        self.assertIn("reserved", str(cm.exception))

    def test_env_property(self):
        self.assertEqual(self.ctx.env["TARGET_PRODUCT"], "mock_product")
        self.assertEqual(self.ctx.env["TARGET_RELEASE"], "mock_release")
        self.assertEqual(self.ctx.env["TARGET_BUILD_VARIANT"], "mock_variant")

        ctx_with_overrides = BuildContext("p", "r", "v", env_overrides={"EMMA_INSTRUMENT": "true"})
        self.assertEqual(ctx_with_overrides.env["EMMA_INSTRUMENT"], "true")

    @patch.dict(os.environ, {}, clear=True)
    def test_missing_target_config(self):
        with self.assertRaises(ToolError) as cm:
            BuildContext()
        self.assertIn("Target configuration missing", str(cm.exception))

if __name__ == "__main__":
    unittest.main()
