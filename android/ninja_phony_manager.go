// Copyright 2020 Google Inc. All rights reserved.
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

package android

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/google/blueprint"
	"github.com/google/blueprint/pathtools"
	"github.com/google/blueprint/uniquelist"
)

func init() {
	RegisterParallelSingletonType("ninja_phony_manager", ninjaPhonyManagerFactory).SupportsPartial()
}

type CreateNinjaPhonyOnceContext interface {
	CreateNinjaPhonyOnce(args CNPOArgs) Path
}

// CNPOArgs is the set of arguments that can be passed to CreateNinjaPhonyOnce().
// Name and Globs are required, the rest of the fields are optional.
type CNPOArgs struct {
	Name                   string
	Globs                  []string
	Deps                   Paths
	FilterDanglingSymlinks bool
	ExpandBraces           bool
}

// CreateNinjaPhonyOnce creates a ninja phony with the given name and the dependencies
// returned from globbing all files with the given globs, or from explicit Deps.
// It will only create the phony once even if this function is called multiple times.
// Thus you have to ensure that the mapping from name -> globs and name -> deps remains consistent.
//
// This can be used to make the ninja file smaller, by creating aliases for many dependency files.
// Then many different modules can reuse the same alias.
//
// This function returns the PathForPhony(name).
func (m *moduleContext) CreateNinjaPhonyOnce(args CNPOArgs) Path {
	name := args.Name
	globs := args.Globs
	deps := args.Deps

	for _, glob := range globs {
		if strings.HasPrefix(glob, m.Config().soongOutDir) {
			panic(fmt.Errorf("globs in output directory not allowed: %q", glob))
		}

		// Prevent whole-tree globs because they are very slow.
		// Exempt unit tests because there are many existing unit tests that place modules at the
		// root of the virtual filesystem, which leads to whole-tree globs.
		if !m.bp.IsUnitTest() {
			if strings.HasPrefix(glob, "**") || strings.HasPrefix(glob, "./**") {
				panic(fmt.Sprintf("%s: Whole tree globs are not allowed: %s", m.ModuleName(), glob))
			}
		}
	}

	info := NinjaPhoniesGlobsInfo{
		Globs:                  uniquelist.Make(globs),
		FilterDanglingSymlinks: args.FilterDanglingSymlinks,
		Deps:                   uniquelist.Make(deps),
		ExpandBraces:           args.ExpandBraces,
	}
	if m.ninjaPhonies == nil {
		m.ninjaPhonies = make(map[string]NinjaPhoniesGlobsInfo)
	} else if oldInfo, ok := m.ninjaPhonies[name]; ok {
		if oldInfo != info {
			m.ModuleErrorf("CreateNinjaPhonyOnce called twice with different parameters for phony %q:\n  %s\nand:\n  %s\n",
				name, oldInfo.String(), info.String())
		}
		return PathForPhony(m, name)
	}
	m.ninjaPhonies[name] = info
	return PathForPhony(m, name)
}

func ninjaPhonyManagerFactory() Singleton {
	return &ninjaPhonyManager{}
}

type ninjaPhonyManager struct{}

// We use a singleton to actually create the phonies, because in builds with
// AllowMissingDependencies enabled, a module missing dependencies will have all its ctx.Build()
// calls replaced with error rules. So a module with missing dependencies may create a phony,
// and then a module without missing dependencies tries to use it if we create the phonies
// directly in CreateNinjaPhonyOnce().
func (n *ninjaPhonyManager) GenerateBuildActions(ctx SingletonContext) {
	type phonyInfo struct {
		name string
		args NinjaPhoniesGlobsInfo
		deps []Path
	}

	// Start these datastructures with 2048 capacity to skip some of the early reallocations.
	// It's an arbitrary number, and will grown much larger than that in a full android build
	// anyways.
	seenPhonies := make(map[string]*phonyInfo, 2048)
	phoniesChan := make(chan *phonyInfo)

	placeholderFile := PathForSource(ctx, "build/soong/android/ninja_phony_manager.go")

	var wg sync.WaitGroup
	for i := 0; i < runtime.NumCPU(); i++ {
		wg.Go(func() {
			for phonyInfo := range phoniesChan {
				globs := phonyInfo.args.Globs
				globResults := make([][]string, 0, globs.Len())
				globResultCount := 0
				for glob := range globs.Iter() {
					globResult, err := ctx.Glob(pathtools.GlobArgs{
						Pattern:                glob,
						FilterDanglingSymlinks: phonyInfo.args.FilterDanglingSymlinks,
						ExpandBraces:           phonyInfo.args.ExpandBraces,
					})
					if err != nil {
						ctx.Errorf("%s", err)
						continue
					}
					// ignore directories
					globResult = slices.DeleteFunc(globResult, func(p string) bool {
						return strings.HasSuffix(p, "/")
					})
					globResults = append(globResults, globResult)
					globResultCount += len(globResult)
				}
				deps := make([]Path, 0, max(globResultCount, 1))
				for _, globResult := range globResults {
					for _, p := range globResult {
						path, err := pathForSource(ctx, p)
						if err != nil {
							ctx.Errorf("%s", err)
							continue
						}
						deps = append(deps, path)
					}
				}

				if len(deps) == 0 {
					// ninja phonies must have at least one dependency, add a placeholder file as a dep
					// if there are no other deps.
					deps = append(deps, placeholderFile)
				}
				deps = append(deps, phonyInfo.args.Deps.ToSlice()...)

				phonyInfo.deps = FirstUniquePaths(deps)
			}
		})
	}

	ctx.VisitAllModuleProxies(func(proxy ModuleProxy) {
		commoninfo, ok := OtherModuleProvider(ctx, proxy, CommonModuleInfoProvider)
		if !ok {
			return
		}
		for name, info := range commoninfo.NinjaPhonies {
			if oldInfo, ok := seenPhonies[name]; ok {
				if oldInfo.args != info {
					ctx.Errorf("CreateNinjaPhonyOnce called twice with different parameters for phony %q:\n  %s\nand:\n  %s\n",
						name, oldInfo.args.String(), info.String())
				}
				continue
			}
			phony := &phonyInfo{
				name: name,
				args: info,
			}
			seenPhonies[name] = phony
			phoniesChan <- phony
		}
	})
	close(phoniesChan)

	phonyNames := SortedKeys(seenPhonies)

	wg.Wait()

	for _, phonyName := range phonyNames {
		phony := seenPhonies[phonyName]
		ctx.Build(pctx, BuildParams{
			Rule:   blueprint.Phony,
			Output: PathForPhony(ctx, phony.name),
			Inputs: phony.deps,
		})
	}
}
