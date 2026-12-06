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

package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	var infile = flag.String("i", "", "input file (required)")
	var outfile = flag.String("o", "", "output file (required)")
	var symbolsToKeep = flag.String("k", "", "symbols to keep (optional)")
	var depfile = flag.String("d", "", "Dependency file (optional)")
	var addGnuDebuglink = flag.Bool("add-gnu-debuglink", false, "Add a gnu-debuglink section to out-file")
	var keepMiniDebugInfo = flag.Bool("keep-mini-debug-info", false, "Keep compressed debug info in out-file")
	var keepSymbols = flag.Bool("keep-symbols", false, "Keep symbols in out-file")
	var keepSymbolsAndDebugFrame = flag.Bool("keep-symbols-and-debug-frame", false, "Keep symbols and .debug_frame in out-file")
	var removeBuildId = flag.Bool("remove-build-id", false, "Remove the gnu build-id section in out-file")
	var windows = flag.Bool("windows", false, "Input file is Windows DLL or executable")

	flag.Parse()

	if *infile == "" || *outfile == "" {
		return fmt.Errorf("-i and -o arguments are required")
	}

	if *keepSymbols && *keepMiniDebugInfo {
		return fmt.Errorf("--keep-symbols and --keep-mini-debug-info cannot be used together")
	}
	if *keepSymbols && *keepSymbolsAndDebugFrame {
		return fmt.Errorf("--keep-symbols and --keep-symbols-and-debug-frame cannot be used together")
	}
	if *keepMiniDebugInfo && *keepSymbolsAndDebugFrame {
		return fmt.Errorf("--keep-mini-debug-info and --keep-symbols-and-debug-frame cannot be used together")
	}
	if *symbolsToKeep != "" && *keepSymbols {
		return fmt.Errorf("--keep-symbols and -k cannot be used together")
	}
	if *addGnuDebuglink && *keepMiniDebugInfo {
		return fmt.Errorf("--add-gnu-debuglink cannot be used with --keep-mini-debug-info")
	}

	clangBin := os.Getenv("CLANG_BIN")
	if clangBin == "" {
		return fmt.Errorf("CLANG_BIN environment variable is required")
	}

	outfileTmp := *outfile + ".tmp"
	os.Remove(outfileTmp)
	os.Remove(*outfile)

	var err error
	if *keepSymbols {
		err = doStripKeepSymbols(*infile, outfileTmp, clangBin, false)
	} else if *symbolsToKeep != "" {
		err = doStripKeepSymbolList(*infile, outfileTmp, clangBin, *symbolsToKeep)
	} else if *keepMiniDebugInfo {
		switch runtime.GOOS {
		case "darwin":
			err = doStripKeepMiniDebugInfoDarwin(*infile, outfileTmp, clangBin, os.Getenv("XZ"))
		case "linux":
			err = doStripKeepMiniDebugInfoLinux(*infile, outfileTmp, clangBin, os.Getenv("CREATE_MINIDEBUGINFO"), *windows)
		default:
			return fmt.Errorf("unknown OS: %s", runtime.GOOS)
		}
	} else if *keepSymbolsAndDebugFrame {
		err = doStripKeepSymbols(*infile, outfileTmp, clangBin, true)
	} else {
		err = doStrip(*infile, outfileTmp, clangBin, *windows)
	}

	if err != nil {
		return err
	}

	if *addGnuDebuglink {
		if err := doAddGnuDebuglink(*infile, outfileTmp, clangBin); err != nil {
			return err
		}
	}

	if *removeBuildId {
		if err := doRemoveBuildId(outfileTmp, clangBin); err != nil {
			return err
		}
	}

	// This depfile is not complete (it's missing create_minidebuginfo for example),
	// but we're no longer using the depfile in soong. This is kept for legacy make code.
	if *depfile != "" {
		contents := fmt.Sprintf(`%s: \
  %s \
  %s/llvm-nm \
  %s/llvm-objcopy \
  %s/llvm-readelf \
  %s/llvm-strip

`, *outfile, *infile, clangBin, clangBin, clangBin, clangBin)
		if err := os.WriteFile(*depfile, []byte(contents), 0644); err != nil {
			return err
		}
	}

	return os.Rename(outfileTmp, *outfile)
}

func doStrip(infile, outfileTmp, clangBin string, windows bool) error {
	args := []string{"--strip-all"}
	if !windows {
		// GNU strip --strip-all does not strip .ARM.attributes,
		// so we tell llvm-strip to keep it too.
		args = append(args, "--keep-section=.ARM.attributes")
	}
	args = append(args, infile, "-o", outfileTmp)
	return execCommand(filepath.Join(clangBin, "llvm-strip"), args...)
}

func doStripKeepSymbols(infile, outfileTmp, clangBin string, keepDebugFrame bool) error {
	cmd := exec.Command(filepath.Join(clangBin, "llvm-readelf"), "-S", infile)
	out, err := cmd.Output()
	if err != nil {
		return err
	}
	var removeSections []string
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		fields := strings.Fields(line)
		for _, f := range fields {
			if strings.HasPrefix(f, ".debug_") {
				if keepDebugFrame && f == ".debug_frame" {
					continue
				}
				removeSections = append(removeSections, "--remove-section", f)
			}
		}
	}
	args := []string{infile, outfileTmp}
	args = append(args, removeSections...)
	return execCommand(filepath.Join(clangBin, "llvm-objcopy"), args...)
}

func doStripKeepSymbolList(infile, outfileTmp, clangBin, symbolsToKeep string) error {
	symbolList := outfileTmp + ".symbolList"
	content := strings.ReplaceAll(symbolsToKeep, ",", "\n")
	if err := os.WriteFile(symbolList, []byte(content), 0644); err != nil {
		return err
	}
	defer os.Remove(symbolList)
	args := []string{"-w", infile, outfileTmp, "--strip-unneeded-symbol=*", "--keep-symbols=" + symbolList}
	return execCommand(filepath.Join(clangBin, "llvm-objcopy"), args...)
}

func doStripKeepMiniDebugInfoLinux(infile, outfileTmp, clangBin, createMiniDebugInfo string, windows bool) error {
	// --keep-section not supported for Windows COFF.
	if windows {
		return copyFile(infile, outfileTmp)
	}
	if createMiniDebugInfo == "" {
		return fmt.Errorf("CREATE_MINIDEBUGINFO environment variable is required")
	}
	args := []string{"--strip-all", "--keep-section=.ARM.attributes", "--remove-section=.comment", infile, "-o", outfileTmp}
	if err := execCommand(filepath.Join(clangBin, "llvm-strip"), args...); err != nil {
		return copyFile(infile, outfileTmp)
	}

	tmpFile, err := os.CreateTemp("", "decompressed")
	if err != nil {
		return err
	}
	defer os.Remove(tmpFile.Name())
	tmpFile.Close()

	// create_minidebuginfo has issues with compressed debug sections. Just
	// decompress them for now using objcopy which understands compressed
	// debug sections.
	// b/306150780 tracks supporting this directly in create_minidebuginfo
	if err := execCommand(filepath.Join(clangBin, "llvm-objcopy"), "--decompress-debug-sections", infile, tmpFile.Name()); err != nil {
		return err
	}

	miniDebugInfoXz := outfileTmp + ".mini_debuginfo.xz"
	if err := execCommand(createMiniDebugInfo, tmpFile.Name(), miniDebugInfoXz); err != nil {
		return err
	}
	defer os.Remove(miniDebugInfoXz)

	return execCommand(filepath.Join(clangBin, "llvm-objcopy"), "--add-section", ".gnu_debugdata="+miniDebugInfoXz, outfileTmp)
}

func doStripKeepMiniDebugInfoDarwin(infile, outfileTmp, clangBin, xz string) error {
	if xz == "" {
		return fmt.Errorf("XZ environment variable is required")
	}
	args := []string{"--strip-all", "--keep-section=.ARM.attributes", "--remove-section=.comment", infile, "-o", outfileTmp}
	if err := execCommand(filepath.Join(clangBin, "llvm-strip"), args...); err != nil {
		return copyFile(infile, outfileTmp)
	}

	outfileDebug := outfileTmp + ".debug"
	defer os.Remove(outfileDebug)
	if err := execCommand(filepath.Join(clangBin, "llvm-objcopy"), "--only-keep-debug", infile, outfileDebug); err != nil {
		return err
	}

	dynsyms, err := getDynSyms(infile, clangBin)
	if err != nil {
		return err
	}

	funcsyms, err := getFuncSyms(infile, clangBin)
	if err != nil {
		return err
	}

	var keepSymbols []string
	for sym := range funcsyms {
		if !dynsyms[sym] {
			keepSymbols = append(keepSymbols, sym)
		}
	}
	sort.Strings(keepSymbols)
	keepSymbolsFile := outfileTmp + ".keep_symbols"
	defer os.Remove(keepSymbolsFile)

	err = os.WriteFile(keepSymbolsFile, []byte(strings.Join(keepSymbols, "\n")+"\n\n"), 0o666)
	if err != nil {
		return err
	}

	miniDebugInfo := outfileTmp + ".mini_debuginfo"
	defer os.Remove(miniDebugInfo)
	if err := execCommand(filepath.Join(clangBin, "llvm-objcopy"), "-S", "--keep-section", ".debug_frame", "--keep-symbols="+keepSymbolsFile, outfileDebug, miniDebugInfo); err != nil {
		return err
	}

	if err := execCommand(xz, "--keep", "--block-size=64k", "--threads=0", miniDebugInfo); err != nil {
		return err
	}
	miniDebugInfoXz := miniDebugInfo + ".xz"
	defer os.Remove(miniDebugInfoXz)

	return execCommand(filepath.Join(clangBin, "llvm-objcopy"), "--add-section", ".gnu_debugdata="+miniDebugInfoXz, outfileTmp)
}

func getDynSyms(infile, clangBin string) (map[string]bool, error) {
	cmd := exec.Command(filepath.Join(clangBin, "llvm-nm"), "-D", infile, "--format=posix", "--defined-only")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	dynsyms := make(map[string]bool)
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) > 0 {
			dynsyms[fields[0]] = true
		}
	}
	return dynsyms, nil
}

func getFuncSyms(infile, clangBin string) (map[string]bool, error) {
	cmd := exec.Command(filepath.Join(clangBin, "llvm-nm"), infile, "--format=posix", "--defined-only")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	funcsyms := make(map[string]bool)
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) > 1 {
			if fields[1] == "T" || fields[1] == "t" || fields[1] == "D" {
				funcsyms[fields[0]] = true
			}
		}
	}
	return funcsyms, nil
}

func doAddGnuDebuglink(infile, outfileTmp, clangBin string) error {
	return execCommand(filepath.Join(clangBin, "llvm-objcopy"), "--add-gnu-debuglink="+infile, outfileTmp)
}

func doRemoveBuildId(outfileTmp, clangBin string) error {
	outfileTmpNoBuildId := outfileTmp + ".no-build-id"
	if err := execCommand(filepath.Join(clangBin, "llvm-strip"), "--remove-section=.note.gnu.build-id", outfileTmp, "-o", outfileTmpNoBuildId); err != nil {
		return err
	}
	return os.Rename(outfileTmpNoBuildId, outfileTmp)
}

func execCommand(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}
