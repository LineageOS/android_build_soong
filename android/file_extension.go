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

//go:generate go run ../../blueprint/gobtools/codegen

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/google/blueprint"
	"github.com/google/blueprint/proptools"
)

// FileExtension represents the enum of file extensions tracked by the build system.
type FileExtension int

const (
	FileExtensionAidl FileExtension = iota
	FileExtensionProto
	FileExtensionLogtags
	fileExtensionCount
)

func (e FileExtension) String() string {
	switch e {
	case FileExtensionAidl:
		return ".aidl"
	case FileExtensionProto:
		return ".proto"
	case FileExtensionLogtags:
		return ".logtags"
	default:
		return ""
	}
}

// stringToFileExtension maps file extension strings to their corresponding enum value.
var stringToFileExtension = make(map[string]FileExtension)

func init() {
	for i := FileExtension(0); i < fileExtensionCount; i++ {
		stringToFileExtension[i.String()] = i
	}
}

// FileExtensionSet is a memory-efficient bit set representing a collection of FileExtensions.
type FileExtensionSet uint32

// Add adds the given FileExtension enum value to the set.
func (s *FileExtensionSet) Add(val FileExtension) {
	*s |= 1 << val
}

// AddExtensionIfNeeded maps the string file extension to a FileExtension and adds it to the set.
// If the extension is not tracked, it is ignored.
func (s *FileExtensionSet) AddExtensionIfNeeded(ext string) {
	if val, ok := stringToFileExtension[ext]; ok {
		s.Add(val)
	}
}

// NewFileExtensionSet creates a new FileExtensionSet populated with the given FileExtension values.
func NewFileExtensionSet(exts ...FileExtension) FileExtensionSet {
	var s FileExtensionSet
	for _, ext := range exts {
		s.Add(ext)
	}
	return s
}

// String returns a human-readable representation of the set, e.g. `{".aidl", ".proto"}`.
func (s FileExtensionSet) String() string {
	var list []string
	for i := FileExtension(0); i < fileExtensionCount; i++ {
		if s&(1<<i) != 0 {
			list = append(list, fmt.Sprintf("%q", i.String()))
		}
	}
	return "{" + strings.Join(list, ", ") + "}"
}

// Merge combines the receiver set with another FileExtensionSet and returns the resulting set.
func (s FileExtensionSet) Merge(other FileExtensionSet) FileExtensionSet {
	return s | other
}

// ContainsAny returns true if there is any overlapping extension between the receiver and another set.
func (s FileExtensionSet) ContainsAny(other FileExtensionSet) bool {
	return s&other != 0
}

// @auto-generate: gob
// FileExtensionInfo is the payload structure stored in the file extension mutator provider.
type FileExtensionInfo struct {
	Extensions FileExtensionSet
}

// FileExtensionInfoProvider defines the mutator provider key for FileExtensionInfo.
var FileExtensionInfoProvider = blueprint.NewMutatorProvider[FileExtensionInfo]("file_extension")

// PrepareForTestWithFileExtension registers the file extension mutator in test contexts.
var PrepareForTestWithFileExtension = FixtureRegisterWithContext(func(ctx RegistrationContext) {
	ctx.PostDepsMutators(RegisterFileExtensionMutator)
})

func init() {
	PostDepsMutators(RegisterFileExtensionMutator)
}

// RegisterFileExtensionMutator registers the BottomUp file_extension mutator pass.
func RegisterFileExtensionMutator(ctx RegisterMutatorsContext) {
	ctx.BottomUp("file_extension", FileExtensionMutator)
}

// FileExtensionTracker is the interface modules implement to participate in
// file extension tracking.
type FileExtensionTracker interface {
	TrackFileExtensions(ctx BottomUpMutatorContext)
}

// FileExtensionMutator runs bottom-up, delegating tracking work to modules
// implementing FileExtensionTracker.
func FileExtensionMutator(ctx BottomUpMutatorContext) {
	if !ctx.Module().Enabled(ctx) {
		return
	}
	if tracker, ok := ctx.Module().(FileExtensionTracker); ok {
		tracker.TrackFileExtensions(ctx)
	}
}

// MergeFileExtensionsFromSourceDeps traverses direct dependencies matching IsSourceDepTag
// and merges their extensions.
func MergeFileExtensionsFromSourceDeps(ctx BottomUpMutatorContext, set FileExtensionSet) FileExtensionSet {
	ctx.VisitDirectDepsProxy(func(dep ModuleProxy) {
		tag := ctx.OtherModuleDependencyTag(dep)
		if IsSourceDepTag(tag) {
			if info, ok := OtherModuleProvider(ctx, dep, FileExtensionInfoProvider); ok {
				set = set.Merge(info.Extensions)
			}
		}
	})
	return set
}

// SetFileExtensionProvider writes the computed FileExtensionSet to the module's provider.
func SetFileExtensionProvider(ctx BottomUpMutatorContext, set FileExtensionSet) {
	SetProvider(ctx, FileExtensionInfoProvider, FileExtensionInfo{
		Extensions: set,
	})
}

// CollectExtensions parses the sources of a configurable property block and
// returns their gathered FileExtensionSet.
func CollectExtensions(ctx BottomUpMutatorContext, configurable proptools.Configurable[[]string]) FileExtensionSet {
	var set FileExtensionSet
	for _, path := range configurable.GetOrDefault(ctx, nil) {
		if SrcIsModule(path) == "" {
			ext := filepath.Ext(path)
			if ext != "" {
				set.AddExtensionIfNeeded(ext)
			}
		}
	}
	return set
}
