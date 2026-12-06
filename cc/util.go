// Copyright 2015 Google Inc. All rights reserved.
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

package cc

import (
	"fmt"
	"path/filepath"
	"strings"

	"android/soong/android"
	"android/soong/cc/config"
)

type IncludeDirType int

const (
	IncludeDirTypeRegular IncludeDirType = iota
	IncludeDirTypeSystem
)

// Efficiently converts a list of include directories to cflags with -I or -isystem prepended to
// each directory.
func IncludeDirsToFlags(ctx android.ModuleContext, dirs []string, dirType IncludeDirType) config.FlagsWithDeps {
	var flags config.FlagsWithDeps
	for _, dir := range dirs {
		phony := config.CCIncludeDirPhony(ctx, dir)

		var flag string
		switch dirType {
		case IncludeDirTypeRegular:
			flag = "-I"
		case IncludeDirTypeSystem:
			flag = "-isystem "
		default:
			panic(fmt.Sprintf("unknown include dir type: %d", dirType))
		}

		flags.Flags = append(flags.Flags, flag+dir)
		// Use an order only because these globs could include much more than necessary, rely on
		// scandeps, depfiles, or 2-phase caching to get a more accurate list at execution time.
		flags.OrderOnlys = append(flags.OrderOnlys, phony)
	}
	return flags
}

var indexList = android.IndexList[string]
var inList = android.InList[string]
var filterList = android.FilterList
var removeListFromList = android.RemoveListFromList
var removeFromList = android.RemoveFromList

func flagsToBuilderFlags(in Flags) builderFlags {
	return builderFlags{
		globalCommonFlags:     in.Global.CommonFlags,
		globalAsFlags:         in.Global.AsFlags,
		globalYasmFlags:       in.Global.YasmFlags,
		globalCFlags:          in.Global.CFlags,
		globalToolingCFlags:   in.Global.ToolingCFlags,
		globalToolingCppFlags: in.Global.ToolingCppFlags,
		globalConlyFlags:      in.Global.ConlyFlags,
		globalCppFlags:        in.Global.CppFlags,
		globalLdFlags:         in.Global.LdFlags,

		localCommonFlags:     in.Local.CommonFlags,
		localAsFlags:         in.Local.AsFlags,
		localYasmFlags:       in.Local.YasmFlags,
		localCFlags:          in.Local.CFlags,
		localToolingCFlags:   in.Local.ToolingCFlags,
		localToolingCppFlags: in.Local.ToolingCppFlags,
		localConlyFlags:      in.Local.ConlyFlags,
		localCppFlags:        in.Local.CppFlags,
		localLdFlags:         in.Local.LdFlags,

		noOverrideFlags: strings.Join(in.NoOverrideFlags, " "),
		aidlFlags:       strings.Join(in.aidlFlags, " "),
		aidlFlagsDeps:   in.aidlFlagsDeps,
		rsFlags:         strings.Join(in.rsFlags, " "),
		extraLibFlags:   strings.Join(in.extraLibFlags, " "),
		tidyFlags:       strings.Join(in.TidyFlags, " "),
		sAbiFlags:       in.SAbiFlags,
		toolchain:       in.Toolchain,
		gcovCoverage:    in.GcovCoverage,
		tidy:            in.Tidy,
		needTidyFiles:   in.NeedTidyFiles,
		sAbiDump:        in.SAbiDump,
		emitXrefs:       in.EmitXrefs,
		clangVerify:     in.ClangVerify,

		systemIncludeFlags: in.SystemIncludeFlags,

		assemblerWithCpp: in.AssemblerWithCpp,

		proto:            in.proto,
		protoC:           in.protoC,
		protoOptionsFile: in.protoOptionsFile,

		yacc: in.Yacc,
		lex:  in.Lex,
	}
}

func flagsToStripFlags(in Flags) StripFlags {
	return StripFlags{Toolchain: in.Toolchain}
}

func addPrefix(list []string, prefix string) []string {
	for i := range list {
		list[i] = prefix + list[i]
	}
	return list
}

// linkDirOnDevice/linkName -> target
func makeSymlinkCmd(linkDirOnDevice string, linkName string, target string) string {
	dir := filepath.Join("$(PRODUCT_OUT)", linkDirOnDevice)
	return "mkdir -p " + dir + " && " +
		"ln -sf " + target + " " + filepath.Join(dir, linkName)
}

func WriteStringToFileRule(ctx android.SingletonContext, content, out string) android.OutputPath {
	outPath := android.PathForOutput(ctx, out)
	android.WriteFileRule(ctx, outPath, content)
	return outPath
}

// Dump a map to a list file as:
//
// {key1} {value1}
// {key2} {value2}
// ...
func installMapListFileRule(ctx android.SingletonContext, m map[string]string, path string) android.OutputPath {
	var txtBuilder strings.Builder
	for idx, k := range android.SortedKeys(m) {
		if idx > 0 {
			txtBuilder.WriteString("\n")
		}
		txtBuilder.WriteString(k)
		txtBuilder.WriteString(" ")
		txtBuilder.WriteString(m[k])
	}
	return WriteStringToFileRule(ctx, txtBuilder.String(), path)
}
