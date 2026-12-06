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

package dexopt_tools_lib

import (
	"path/filepath"
	"testing"
)

func TestDevicePath(t *testing.T) {
	dp := DevicePath("/system/framework/foo.jar")

	if dp.String() != "/system/framework/foo.jar" {
		t.Errorf("expected /system/framework/foo.jar, got %s", dp.String())
	}

	if dp.Base() != "foo.jar" {
		t.Errorf("expected foo.jar, got %s", dp.Base())
	}

	if dp.Dir() != DevicePath("/system/framework") {
		t.Errorf("expected /system/framework, got %s", dp.Dir())
	}

	if dp.Ext() != ".jar" {
		t.Errorf("expected .jar, got %s", dp.Ext())
	}

	joined := dp.Dir().Join("bar.jar")
	if joined != DevicePath("/system/framework/bar.jar") {
		t.Errorf("expected /system/framework/bar.jar, got %s", joined)
	}
}

func TestHostPath(t *testing.T) {
	hp := HostPath(filepath.Join("/mock_host", "system", "app", "MyApp.apk"))

	if hp.String() != filepath.Join("/mock_host", "system", "app", "MyApp.apk") {
		t.Errorf("unexpected string representation: %s", hp.String())
	}

	if hp.Base() != "MyApp.apk" {
		t.Errorf("expected MyApp.apk, got %s", hp.Base())
	}

	expectedDir := HostPath(filepath.Join("/mock_host", "system", "app"))
	if hp.Dir() != expectedDir {
		t.Errorf("expected %s, got %s", expectedDir, hp.Dir())
	}

	if hp.Ext() != ".apk" {
		t.Errorf("expected .apk, got %s", hp.Ext())
	}

	joined := hp.Dir().Join("OtherApp.apk")
	expectedJoined := HostPath(filepath.Join("/mock_host", "system", "app", "OtherApp.apk"))
	if joined != expectedJoined {
		t.Errorf("expected %s, got %s", expectedJoined, joined)
	}
}

func TestToolPathAndCommand(t *testing.T) {
	tp := ToolPath("/usr/bin/echo")
	if tp.String() != "/usr/bin/echo" {
		t.Errorf("expected /usr/bin/echo, got %s", tp.String())
	}

	cmd := Command(tp, "hello")
	if cmd.Path != "/usr/bin/echo" {
		t.Errorf("expected command path to be /usr/bin/echo, got %s", cmd.Path)
	}
	if len(cmd.Args) != 2 || cmd.Args[1] != "hello" {
		t.Errorf("unexpected command args: %v", cmd.Args)
	}
}
