/*
 * Copyright (C) 2026 The Android Open Source Project
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package android

import (
	"testing"
)

func TestFileExtensionSet(t *testing.T) {
	var s FileExtensionSet
	s.Add(FileExtensionAidl)
	s.AddExtensionIfNeeded(".proto")

	// Test String()
	AssertDeepEquals(t, "String() representation", `{".aidl", ".proto"}`, s.String())

	// Test AddExtensionIfNeeded() with unsupported extension
	s.AddExtensionIfNeeded(".txt")
	AssertDeepEquals(t, "String() after adding unsupported", `{".aidl", ".proto"}`, s.String())

	// Test Merge()
	var other FileExtensionSet
	other.Add(FileExtensionLogtags)
	merged := s.Merge(other)
	AssertDeepEquals(t, "Merged String()", `{".aidl", ".proto", ".logtags"}`, merged.String())

	// Test ContainsAny()
	var aidlSet FileExtensionSet
	aidlSet.Add(FileExtensionAidl)
	if !s.ContainsAny(aidlSet) {
		t.Error("expected set to contain .aidl")
	}

	var logtagsSet FileExtensionSet
	logtagsSet.Add(FileExtensionLogtags)
	if s.ContainsAny(logtagsSet) {
		t.Error("expected set NOT to contain .logtags")
	}

	if !merged.ContainsAny(logtagsSet) {
		t.Error("expected merged set to contain .logtags")
	}

	// Test NewFileExtensionSet
	set3 := NewFileExtensionSet(FileExtensionAidl, FileExtensionLogtags)
	AssertDeepEquals(t, "NewFileExtensionSet String()", `{".aidl", ".logtags"}`, set3.String())
}
