// Copyright 2026 Google Inc. All rights reserved.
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

package apex

import (
	"testing"

	"android/soong/android"
)

func TestApexAvailability(t *testing.T) {
	t.Parallel()

	preparer := android.FixtureMergeMockFs(android.MockFS{
		"system/sepolicy/apex/com.vendor.myapex-file_contexts":    nil,
		"system/sepolicy/apex/com.android.mainline-file_contexts": nil,
		"system/sepolicy/apex/com.vendor.updatable-file_contexts": nil,
		"system/sepolicy/apex/com.vendor.myapex2-file_contexts":   nil,
	})

	// 1. Pass: Module with no apex_available in a standard Vendor APEX (explicitly non-updatable)
	testApex(t, `
		apex {
			name: "com.vendor.myapex",
			key: "myapex.key",
			native_shared_libs: ["libvendor"],
			vendor: true,
			updatable: false,
		}
		apex_key {
			name: "myapex.key",
			public_key: "testkey.avbpubkey",
			private_key: "testkey.pem",
		}
		cc_library {
			name: "libvendor",
			stl: "none",
			system_shared_libs: [],
			vendor: true,
			// no apex_available means it defaults to platform and any_non_updatable_apex
		}
	`, preparer)

	// 1.1 Fail: Module with no apex_available in a standard System APEX (non-updatable)
	// This fails because we only allow any_non_updatable_apex for legacy (vendor/device/sdv) APEXes.
	testApexError(t, `requires "libsystem" that doesn't list the APEX under 'apex_available'.`, `
		apex {
			name: "com.android.system.nonupdatable",
			key: "myapex.key",
			native_shared_libs: ["libsystem"],
			updatable: false,
		}
		apex_key {
			name: "myapex.key",
			public_key: "testkey.avbpubkey",
			private_key: "testkey.pem",
		}
		cc_library {
			name: "libsystem",
			stl: "none",
			system_shared_libs: [],
		}
	`, android.FixtureMergeMockFs(android.MockFS{
		"system/sepolicy/apex/com.android.system.nonupdatable-file_contexts": nil,
	}))

	// 2. Fail: Module with no apex_available in an Updatable Mainline APEX
	testApexError(t, `requires "libmainline" that doesn't list the APEX under 'apex_available'.`, `
		apex {
			name: "com.android.mainline",
			key: "myapex.key",
			native_shared_libs: ["libmainline"],
			updatable: true,
			min_sdk_version: "31",
		}
		apex_key {
			name: "myapex.key",
			public_key: "testkey.avbpubkey",
			private_key: "testkey.pem",
		}
		cc_library {
			name: "libmainline",
			stl: "none",
			system_shared_libs: [],
			// no apex_available
		}
	`, preparer)

	// 3. Pass: Module with no apex_available in a Vendor APEX that is explicitly marked updatable: true
	// This passes because of the leniency fix for backward compatibility.
	testApex(t, `
		apex {
			name: "com.vendor.updatable",
			key: "myapex.key",
			native_shared_libs: ["libvendor_updatable"],
			vendor: true,
			updatable: true,
			min_sdk_version: "31",
		}
		apex_key {
			name: "myapex.key",
			public_key: "testkey.avbpubkey",
			private_key: "testkey.pem",
		}
		cc_library {
			name: "libvendor_updatable",
			stl: "none",
			system_shared_libs: [],
			vendor: true,
			min_sdk_version: "31",
		}
	`, preparer)
}
