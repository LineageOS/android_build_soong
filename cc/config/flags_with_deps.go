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

package config

import (
	"android/soong/android"
	"slices"
)

//go:generate go run ../../../blueprint/gobtools/codegen

// @auto-generate: gob
type FlagsWithDeps struct {
	Flags      []string
	Deps       android.Paths
	OrderOnlys android.Paths
}

// Returns the length of the string you'd get if you joined all Flags with a single space.
func (f FlagsWithDeps) FlagsLen() int {
	result := 0
	for _, flag := range f.Flags {
		result += len(flag) + 1
	}
	// Remove the last space.
	if len(f.Flags) > 0 {
		result -= 1
	}
	return result
}

func (f FlagsWithDeps) Append(other FlagsWithDeps) FlagsWithDeps {
	return FlagsWithDeps{
		Flags:      slices.Concat(f.Flags, other.Flags),
		Deps:       slices.Concat(f.Deps, other.Deps),
		OrderOnlys: slices.Concat(f.OrderOnlys, other.OrderOnlys),
	}
}

func (f FlagsWithDeps) Prepend(other FlagsWithDeps) FlagsWithDeps {
	return FlagsWithDeps{
		Flags:      slices.Concat(other.Flags, f.Flags),
		Deps:       slices.Concat(other.Deps, f.Deps),
		OrderOnlys: slices.Concat(other.OrderOnlys, f.OrderOnlys),
	}
}

func (f FlagsWithDeps) AppendNoDeps(flags ...string) FlagsWithDeps {
	return FlagsWithDeps{
		Flags:      slices.Concat(f.Flags, flags),
		Deps:       f.Deps,
		OrderOnlys: f.OrderOnlys,
	}
}

func (f FlagsWithDeps) PrependNoDeps(flags ...string) FlagsWithDeps {
	return FlagsWithDeps{
		Flags:      slices.Concat(flags, f.Flags),
		Deps:       f.Deps,
		OrderOnlys: f.OrderOnlys,
	}
}

func ConcatFlagsWithDeps(list ...FlagsWithDeps) FlagsWithDeps {
	var result FlagsWithDeps
	for _, f := range list {
		result = result.Append(f)
	}
	return result
}
