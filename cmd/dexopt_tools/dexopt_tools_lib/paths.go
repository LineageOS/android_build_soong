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
	"os/exec"
	"path"
	"path/filepath"
	"strings"
)

// DevicePath represents an absolute path on the Android device.
// Device paths always use Unix-style forward slashes.
type DevicePath string

func (d DevicePath) String() string {
	return string(d)
}

// Join joins path elements into a DevicePath using Unix-style separators.
func (d DevicePath) Join(elem ...string) DevicePath {
	return DevicePath(path.Join(append([]string{d.String()}, elem...)...))
}

// Dir returns the directory of a DevicePath.
func (d DevicePath) Dir() DevicePath {
	return DevicePath(path.Dir(d.String()))
}

// Base returns the base name of a DevicePath.
func (d DevicePath) Base() string {
	return path.Base(d.String())
}

// Ext returns the file name extension used by a DevicePath.
func (d DevicePath) Ext() string {
	return path.Ext(d.String())
}

// HostPath represents an absolute path on the host machine to a file that has been
// extracted ("pulled") from a device filesystem image.
type HostPath string

func (h HostPath) String() string {
	return string(h)
}

// Join joins path elements into a HostPath using host OS separators.
func (h HostPath) Join(elem ...string) HostPath {
	return HostPath(filepath.Join(append([]string{h.String()}, elem...)...))
}

// Dir returns the directory of a HostPath.
func (h HostPath) Dir() HostPath {
	return HostPath(filepath.Dir(h.String()))
}

// Base returns the base name of a HostPath.
func (h HostPath) Base() string {
	return filepath.Base(h.String())
}

// Ext returns the file name extension used by a HostPath.
func (h HostPath) Ext() string {
	return filepath.Ext(h.String())
}

// TrimPrefix returns a DevicePath with the provided leading prefix string removed.
func (d DevicePath) TrimPrefix(prefix string) DevicePath {
	return DevicePath(strings.TrimPrefix(d.String(), prefix))
}

// TrimSuffix returns a DevicePath with the provided trailing suffix string removed.
func (d DevicePath) TrimSuffix(suffix string) DevicePath {
	return DevicePath(strings.TrimSuffix(d.String(), suffix))
}

// ReplaceAll returns a copy of the DevicePath with all non-overlapping instances of old replaced by new.
func (d DevicePath) ReplaceAll(old, new string) DevicePath {
	return DevicePath(strings.ReplaceAll(d.String(), old, new))
}

// TrimPrefix returns a HostPath with the provided leading prefix string removed.
func (h HostPath) TrimPrefix(prefix string) HostPath {
	return HostPath(strings.TrimPrefix(h.String(), prefix))
}

// TrimSuffix returns a HostPath with the provided trailing suffix string removed.
func (h HostPath) TrimSuffix(suffix string) HostPath {
	return HostPath(strings.TrimSuffix(h.String(), suffix))
}

// ReplaceAll returns a copy of the HostPath with all non-overlapping instances of old replaced by new.
func (h HostPath) ReplaceAll(old, new string) HostPath {
	return HostPath(strings.ReplaceAll(h.String(), old, new))
}

// ToolPath represents an absolute path on the host machine to a native executable tool.
type ToolPath string

func (t ToolPath) String() string {
	return string(t)
}

// Command creates an exec.Cmd ensuring a valid ToolPath is executed.
func Command(tool ToolPath, args ...string) *exec.Cmd {
	return exec.Command(string(tool), args...)
}
