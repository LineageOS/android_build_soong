// Copyright 2026 The Android Open Source Project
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

	"github.com/google/blueprint"
)

//go:generate go run ../../blueprint/gobtools/codegen

func init() {
	RegisterTestOwnershipBuildComponents(InitRegistrationContext)
}

func RegisterTestOwnershipBuildComponents(ctx RegistrationContext) {
	ctx.RegisterModuleType("test_ownership", TestOwnershipFactory)
	ctx.RegisterModuleType("test_ownership_defaults", TestOwnershipDefaultsFactory)
	ctx.RegisterParallelSingletonType("test_ownership_validator", TestOwnershipValidatorFactory)
}

// @auto-generate: gob
type classOwnersProperties struct {
	Class_pattern *string
	Team          *string
	Component_id  *int64
}

// @auto-generate: gob
type testOwnershipProperties struct {
	Test_module  *string
	Component_id *int64
	Team         *string
	Class_owners []classOwnersProperties
}

// @auto-generate: gob
type TestOwnershipInfo struct {
	Properties testOwnershipProperties
}

var TestOwnershipInfoProvider = blueprint.NewProvider[TestOwnershipInfo]()

type testOwnershipModule struct {
	ModuleBase
	DefaultableModuleBase
	properties testOwnershipProperties
}

func (t *testOwnershipModule) GenerateAndroidBuildActions(ctx ModuleContext) {
	if t.properties.Test_module == nil {
		ctx.PropertyErrorf("test_module", "test_module must be specified")
		return
	}

	if t.properties.Team != nil {
		ctx.PropertyErrorf("team", "top-level team is not supported on test_ownership modules; define team on test module %q instead", *t.properties.Test_module)
	}

	for i, classOwner := range t.properties.Class_owners {
		if classOwner.Class_pattern == nil {
			ctx.PropertyErrorf(fmt.Sprintf("class_owners[%d].class_pattern", i), "class_pattern must be specified")
		}
		if classOwner.Team == nil && classOwner.Component_id == nil {
			ctx.PropertyErrorf(fmt.Sprintf("class_owners[%d]", i), "At least one of team or component_id must be specified")
		}
	}

	SetProvider(ctx, TestOwnershipInfoProvider, TestOwnershipInfo{
		Properties: t.properties,
	})
}

func (t *testOwnershipModule) DepsMutator(ctx BottomUpMutatorContext) {
	for _, classOwner := range t.properties.Class_owners {
		if classOwner.Team != nil {
			ctx.AddDependency(ctx.Module(), nil, *classOwner.Team)
		}
	}
}

func TestOwnershipFactory() Module {
	module := &testOwnershipModule{}
	module.AddProperties(&module.properties)
	InitAndroidModule(module)
	InitDefaultableModule(module)
	return module
}

type TestOwnershipDefaults struct {
	ModuleBase
	DefaultsModuleBase
}

func TestOwnershipDefaultsFactory() Module {
	module := &TestOwnershipDefaults{}
	module.AddProperties(&testOwnershipProperties{})
	InitDefaultsModule(module)
	return module
}

type testOwnershipValidatorSingleton struct {
}

func TestOwnershipValidatorFactory() Singleton {
	return &testOwnershipValidatorSingleton{}
}

func (t *testOwnershipValidatorSingleton) GenerateBuildActions(ctx SingletonContext) {
	observedBindings := make(map[string]string)

	ctx.VisitAllModuleProxies(func(module ModuleProxy) {
		if ctx.ModuleType(module) == "test_ownership" {
			if info, ok := OtherModuleProvider(ctx, module, TestOwnershipInfoProvider); ok {
				if info.Properties.Test_module != nil {
					testModuleName := *info.Properties.Test_module
					if previousModule, duplicate := observedBindings[testModuleName]; duplicate {
						ctx.OtherModulePropertyErrorf(module, "test_module",
							"Duplicate test_ownership definitions found for test_module %q: also defined in module %q",
							testModuleName, previousModule)
					} else {
						observedBindings[testModuleName] = module.Name()
					}
				}
			}
		}
	})
}
