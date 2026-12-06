package filesystem

import (
	"path/filepath"
	"strings"

	"android/soong/android"
	"github.com/google/blueprint"
)

//go:generate go run ../../blueprint/gobtools/codegen

func init() {
	registerSourceGroupComponents(android.InitRegistrationContext)
}

func registerSourceGroupComponents(ctx android.RegistrationContext) {
	ctx.RegisterModuleType("source_group", sourceGroupFactory)
	ctx.RegisterModuleType("source_group_defaults", sourceGroupDefaultsFactory)
}

// @auto-generate: gob
type sourceGroupInfo struct {
	groupName string
	projects  []string
}

var sourceGroupInfoProvider = blueprint.NewProvider[sourceGroupInfo]()

type sourceGroupProperties struct {
	// Group_name specifies an optional override name for the source group.
	// If omitted, the module name (`name`) is used as the group name.
	// This is the name of the tag to checkout partially from the full tree.
	// For example, it is the name of groups in repo manifest.
	Group_name *string

	// Projects lists the relative source paths included in this source group.
	// The paths must be the roots of repositories that can be checked out individually.
	Projects []string
}

type sourceGroupModule struct {
	android.ModuleBase
	android.DefaultableModuleBase
	properties sourceGroupProperties
}

func (p *sourceGroupModule) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	groupName := p.Name()
	if p.properties.Group_name != nil && *p.properties.Group_name != "" {
		groupName = *p.properties.Group_name
	}

	for _, proj := range p.properties.Projects {
		// Explicitly check for empty strings because ExistentPathForSource treats "" as "."
		// (root directory) and returns Valid() == true, and IsAncestor("", "art") is false.
		if proj == "" {
			ctx.PropertyErrorf("projects", "empty project path is not allowed")
			continue
		}
		if proj != filepath.Clean(proj) {
			ctx.PropertyErrorf("projects", "project path %q is not normalized (should be %q)", proj, filepath.Clean(proj))
			continue
		}
		if !android.ExistentPathForSource(ctx, proj).Valid() {
			ctx.PropertyErrorf("projects", "project path %q does not exist in source tree", proj)
		}
	}

	// In ASCII sort order, hyphens '-' (45) and dots '.' (46) sort before '/' (47).
	// For example, ["art", "art-ext", "art/compiler"] sorts sibling directory "art-ext"
	// between an ancestor ("art") and its descendant ("art/compiler").
	// To ensure no descendant is shadowed by an intermediate sibling, the inner loop
	// checks all subsequent paths that share the string prefix of sortedProjs[i]
	// before breaking.
	sortedProjs := android.SortedUniqueStrings(p.properties.Projects)
	for i := 0; i < len(sortedProjs)-1; i++ {
		for j := i + 1; j < len(sortedProjs); j++ {
			if !strings.HasPrefix(sortedProjs[j], sortedProjs[i]) {
				break
			}
			if android.IsAncestor(sortedProjs[i], sortedProjs[j]) {
				ctx.PropertyErrorf("projects", "overlapping project directories in source_group: %q is a subdirectory of %q", sortedProjs[j], sortedProjs[i])
			}
		}
	}

	android.SetProvider(ctx, sourceGroupInfoProvider, sourceGroupInfo{
		groupName: groupName,
		projects:  p.properties.Projects,
	})
}

func sourceGroupFactory() android.Module {
	module := &sourceGroupModule{}
	module.AddProperties(&module.properties)
	android.InitAndroidModule(module)
	android.InitDefaultableModule(module)
	return module
}

type sourceGroupDefaultsModule struct {
	android.ModuleBase
	android.DefaultsModuleBase
}

func sourceGroupDefaultsFactory() android.Module {
	module := &sourceGroupDefaultsModule{}
	module.AddProperties(&sourceGroupProperties{})
	android.InitDefaultsModule(module)
	return module
}

// getProjectPath returns the matching Git project path for the given moduleDir.
// Since repository roots in manifest files are disjoint subdirectories,
// matching terminates immediately upon the first prefix match.
func getProjectPath(moduleDir string, allowedProjects map[string]bool) string {
	for projPath := range allowedProjects {
		if android.IsAncestor(projPath, moduleDir) {
			return projPath
		}
	}
	return ""
}

// verifyImageBoundary checks if all packaging specs belong to the allowed group.
func verifyImageBoundary(ctx android.ModuleContext, specs map[string]android.PackagingSpec, info sourceGroupInfo) {
	allowedProjects := make(map[string]bool)
	for _, proj := range info.projects {
		allowedProjects[proj] = true
	}

	for _, specRel := range android.SortedKeys(specs) {
		spec := specs[specRel]
		if spec.SkipInstall() {
			continue
		}

		ownerDir := spec.OwnerDir()
		if ownerDir == "" {
			continue
		}

		projPath := getProjectPath(ownerDir, allowedProjects)
		if projPath == "" || !allowedProjects[projPath] {
			ctx.ModuleErrorf("Module %q in project %q is installed in system partition but not in source_group %q", spec.Owner(), ownerDir, info.groupName)
		}
	}
}
