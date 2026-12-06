package dexpreopt

import (
	"android/soong/android"

	"github.com/google/blueprint"
)

func init() {
	android.InitRegistrationContext.RegisterModuleType("dexpreopt_tools_zip", DexpreoptToolsZipFactory)
}

type dexpreoptToolsZipModule struct {
	android.ModuleBase
}

func DexpreoptToolsZipFactory() android.Module {
	m := &dexpreoptToolsZipModule{}
	android.InitAndroidArchModule(m, android.HostSupportedNoCross, android.MultilibFirst)
	return m
}

type dexpreoptToolsDepTagType struct {
	blueprint.DependencyTag
}

var dexpreoptToolsDepTag = dexpreoptToolsDepTagType{}

func (dexpreoptToolsDepTagType) ExcludeFromVisibilityEnforcement() {}

func (m *dexpreoptToolsZipModule) DepsMutator(ctx android.BottomUpMutatorContext) {
	tools := []string{
		"dexpreopt_gen",
		"dexdump",
		"oatdump",
		"profman",
		"dex2oatd",
		"aapt2",
		"soong_zip",
		"zip2zip",
		"manifest_check",
		"construct_context",
	}
	ctx.AddDependency(ctx.Module(), dexpreoptToolsDepTag, tools...)

	// Add BuiltTool dependencies
	ctx.AddHostToolDependencies("soong_zip")
}

func (m *dexpreoptToolsZipModule) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	if ctx.ModuleName() != "dexpreopt_tools_zip" || ctx.ModuleDir() != "build/soong/dexpreopt" {
		ctx.ModuleErrorf("Multiple dexpreopt_tools_zip modules are not supported.")
	}
	// The mac build doesn't build dex2oat, so create the zip file only if the build OS is linux.
	if !ctx.Config().BuildOS.Linux() {
		return
	}
	global := GetGlobalConfig(ctx)
	if global.DisablePreopt {
		return
	}

	out := android.PathForOutput(ctx, "dexpreopt_tools.zip")
	builder := android.NewRuleBuilder(pctx, ctx)

	cmd := builder.Command().BuiltTool("soong_zip").
		Flag("-d").
		FlagWithOutput("-o ", out).
		Flag("-j")

	ctx.VisitDirectDepsProxyWithTag(dexpreoptToolsDepTag, func(tool android.ModuleProxy) {
		installFiles := android.GetInstallFiles(ctx, tool).InstallFiles
		// Some of the dexpreopt tools like dex2oatd is a symlink to dex2oatd64.
		// Include both the symlink source and target in the zip file.
		cmd.FlagForEachInput("-f ", installFiles.Paths())
	})

	// getUffdGcFlagPath is created by a singleton.
	// TODO(b/515499924): Add a check that the singleton does not get skipped if `dexpreopt_tools_zip`
	// is requested in partial analysis.
	cmd.FlagWithInput("-f ", getUffdGcFlagPath(ctx))

	builder.Build("dexpreopt_tools_zip", "building dexpreopt_tools.zip")

	ctx.DistForGoal("droidcore", out)
}
