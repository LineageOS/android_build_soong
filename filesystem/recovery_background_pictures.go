// Copyright (C) 2025 The Android Open Source Project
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

package filesystem

import (
	"path/filepath"
	"strconv"
	"strings"

	"android/soong/android"
	java_config "android/soong/java/config"
)

type recoveryBackgroundPictures struct {
	android.ModuleBase
	properties recoveryBackgroundPicturesProperties
}

type recoveryBackgroundPicturesProperties struct {
	Image_width *int64
	Fonts       []string `android:"path"`
	Resources   []string `android:"path"`
}

func RecoveryBackgroundPicturesFactory() android.Module {
	module := &recoveryBackgroundPictures{}
	android.InitAndroidArchModule(module, android.DeviceSupported, android.MultilibCommon)
	module.AddProperties(&module.properties)
	return module
}

func (f *recoveryBackgroundPictures) InstallInRoot() bool {
	return true
}

func (f *recoveryBackgroundPictures) DepsMutator(ctx android.BottomUpMutatorContext) {
	ctx.AddHostToolDependencies("zopflipng", "sbox", "RecoveryImageGenerator")
}

var (
	recoveryBackgroundTextList = []string{
		"recovery_installing",
		"recovery_installing_security",
		"recovery_erasing",
		"recovery_error",
		"recovery_no_command",
	}
	recoveryWipeDataTextList = []string{
		"recovery_cancel_wipe_data",
		"recovery_factory_data_reset",
		"recovery_try_again",
		"recovery_wipe_data_menu_header",
		"recovery_wipe_data_confirmation",
	}
)

func (f *recoveryBackgroundPictures) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	rule := android.NewRuleBuilder(pctx, ctx).
		Sbox(android.PathForModuleOut(ctx, "images"),
			android.PathForModuleOut(ctx, "gen.sbox.textproto"))
	fontDir, resDir, fontsConf := f.assembleFontsAndRes(ctx, rule)
	var images android.Paths
	for _, name := range recoveryBackgroundTextList {
		image := f.addImageGenRule(ctx, rule, fontDir, resDir, fontsConf, name, true)
		images = append(images, image)
	}
	for _, name := range recoveryWipeDataTextList {
		image := f.addImageGenRule(ctx, rule, fontDir, resDir, fontsConf, name, false)
		images = append(images, image)
	}

	rule.Build("recovery_background_images", "recovery_background_images")

	for _, image := range images {
		ctx.InstallFile(android.PathForModuleInstall(ctx, "res", "images"), image.Base(), image)
	}
}

// Copies the fonts and resources to a well known location inside the sandbox.
// Returns the assembled font and res dir inside the sandbox.
func (f *recoveryBackgroundPictures) assembleFontsAndRes(ctx android.ModuleContext, rule *android.RuleBuilder) (android.Path, android.Path, android.Path) {
	fontDir := android.PathForModuleOut(ctx, "images", "fonts")
	fonts := android.PathsForModuleSrc(ctx, f.properties.Fonts)
	fontsConf := android.PathForModuleOut(ctx, "images", "fonts.conf")

	// Assemble the fonts at root.
	// Generate a custom fontconfig XML config pointing only to our sandboxed
	// font directory. This ensures Java's AWT font subsystem can load the Noto/Roboto
	// fonts hermetically inside the sandbox, without depending on host OS state.
	cmd := rule.Command()
	cmd.Text("echo '<?xml version=\"1.0\"?>\n<!DOCTYPE fontconfig SYSTEM \"fonts.dtd\">\n<fontconfig>\n  <dir>'$PWD'/" + cmd.PathForInput(fontDir) + "</dir>\n  <cachedir>/tmp</cachedir>\n</fontconfig>' >").
		Output(fontsConf)

	rule.Command().BuiltTool("mkdir").Flag("-p").Text(cmd.PathForInput(fontDir))

	cmd = rule.Command()
	cmd.BuiltTool("cp").Flag("-t").Text(cmd.PathForInput(fontDir))
	for _, f := range fonts {
		cmd.Input(f)
	}

	// Assemble the res by preserving rel paths.
	resDir := android.PathForModuleOut(ctx, "images", "res")

	cmd = rule.Command()
	cmd.BuiltTool("mkdir").Flag("-p").Text(cmd.PathForInput(resDir))
	for _, res := range android.PathsForModuleSrc(ctx, f.properties.Resources) {
		relDir := filepath.Dir(res.Rel())

		cmd = rule.Command()
		cmd.BuiltTool("mkdir").Flag("-p").Text(filepath.Join(cmd.PathForInput(resDir), relDir))

		cmd = rule.Command()
		cmd.BuiltTool("cp").Input(res).Text(filepath.Join(cmd.PathForInput(resDir), relDir))
	}

	return fontDir, resDir, fontsConf
}

// Adds rules to generate recovery images using RecoveryImageGenerator.jar
// Returns the paths of the generated recovery images.
func (f *recoveryBackgroundPictures) addImageGenRule(ctx android.ModuleContext,
	rule *android.RuleBuilder,
	fontDir android.Path,
	resDir android.Path,
	fontsConf android.Path,
	textName string,
	centerAlign bool) android.WritablePath {
	out := android.PathForModuleOut(ctx, "images", strings.TrimPrefix(textName, "recovery_")+"_text.png")
	generator := ctx.Config().HostJavaToolPath(ctx, "RecoveryImageGenerator.jar")
	javaCmd := java_config.JavaCmd(ctx)
	cmd := rule.Command()
	cmd.Text("FONTCONFIG_FILE=$PWD/" + cmd.PathForInput(fontsConf)).
		Tool(javaCmd).Flag("-jar").Input(generator)
	if jdkDeps, _, err := ctx.Config().DepsPathsFromHostTool(ctx, java_config.JavaCmdTool); err != nil {
		ctx.ModuleErrorf("failed to get JDK deps: %v", err)
	} else {
		cmd.ImplicitTools(jdkDeps)
	}
	cmd.Implicit(fontsConf)
	cmd.FlagWithArg("--image_width ", strconv.FormatInt(*(f.properties.Image_width), 10)).
		FlagWithArg("--text_name ", textName).
		FlagWithArg("--font_dir ", cmd.PathForInput(fontDir)).
		FlagWithArg("--resource_dir ", cmd.PathForInput(resDir)).
		Implicits(android.PathsForModuleSrc(ctx, f.properties.Resources))
	if centerAlign {
		cmd.Flag("--center_alignment ")
	}
	cmd.FlagWithOutput("--output_file ", out)

	rule.Command().BuiltTool("zopflipng").
		ImplicitTool(ctx.Config().HostCcSharedLibPath(ctx, "libc++")).
		Textf(" -y --iterations=1 --filters=0 %s %s > /dev/null", cmd.PathForInput(out), cmd.PathForInput(out))

	return out
}
