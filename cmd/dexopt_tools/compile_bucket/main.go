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

// Executes the dex2oat commands for a specific bucket of APKs.
// It sets up a temporary sandboxed environment by extracting the common ART context
// and the bucket-specific dependencies. After running the compilation commands
// specified in the commands.json manifest, it packages the resulting .odex, .vdex,
// and .art files into a single output zip.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"android/soong/third_party/zip"
	soong_zip "android/soong/zip"
)

var (
	commonZip   = flag.String("common-zip", "", "Common ART context zip.")
	bucketZip   = flag.String("bucket-zip", "", "Bucket-specific dependency zip.")
	outZip      = flag.String("out-zip", "", "Output zip for compilation results.")
	symbolsZip  = flag.String("symbols-zip", "", "Output zip for symbols (.symbols.odex files).")
	dex2oatPath = flag.String("dex2oat-path", "", "Path to the dex2oat binary.")
)

type Manifest struct {
	Commands []Command `json:"commands"`
}

type Command struct {
	OutDir        string   `json:"out_dir"`
	SymbolsOutDir string   `json:"symbols_out_dir,omitempty"`
	Args          []string `json:"args"`
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func main() {
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: %s [options]\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()

	if *commonZip == "" || *bucketZip == "" || *outZip == "" || *dex2oatPath == "" {
		flag.Usage()
		log.Fatal("missing required arguments")
	}

	must(compile(*commonZip, *bucketZip, *outZip, *symbolsZip, *dex2oatPath))
}

func compile(commonZipPath, bucketZipPath, outZipPath, symbolsZipPath, dex2oatPath string) error {
	stagingDir, err := os.MkdirTemp("", "compile_bucket_*")
	if err != nil {
		return fmt.Errorf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(stagingDir)

	if err := extractZip(bucketZipPath, stagingDir); err != nil {
		return err
	}

	manifestPath := filepath.Join(stagingDir, "commands.json")
	if _, err := os.Stat(manifestPath); os.IsNotExist(err) {
		if symbolsZipPath != "" {
			createEmptyZip(symbolsZipPath)
		}
		return createEmptyZip(outZipPath)
	}

	manifestData, err := os.ReadFile(manifestPath)
	if err != nil {
		return err
	}

	var manifest Manifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return fmt.Errorf("failed to parse commands.json: %v", err)
	}

	if err := extractZip(commonZipPath, stagingDir); err != nil {
		return err
	}

	absDex2oatPath, err := filepath.Abs(dex2oatPath)
	if err != nil {
		return fmt.Errorf("failed to get absolute path for dex2oat: %v", err)
	}

	for _, cmd := range manifest.Commands {
		outDirPath := filepath.Join(stagingDir, cmd.OutDir)
		if err := os.MkdirAll(outDirPath, 0755); err != nil {
			return err
		}
		if cmd.SymbolsOutDir != "" {
			symbolsOutDirPath := filepath.Join(stagingDir, cmd.SymbolsOutDir)
			if err := os.MkdirAll(symbolsOutDirPath, 0755); err != nil {
				return err
			}
		}

		execCmd := exec.Command(absDex2oatPath, cmd.Args...)
		execCmd.Dir = stagingDir
		execCmd.Stdout = os.Stdout
		execCmd.Stderr = os.Stderr

		if err := execCmd.Run(); err != nil {
			return err
		}
	}

	var outputFiles []string
	var symbolFiles []string
	if err := filepath.Walk(stagingDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}

		relPath, err := filepath.Rel(stagingDir, path)
		if err != nil {
			return err
		}
		// Only collect files generated in an "oat/" directory to avoid packaging inputs.
		if strings.Contains(filepath.ToSlash(relPath), "/oat/") {
			if (strings.HasSuffix(info.Name(), ".odex") && !strings.HasSuffix(info.Name(), ".symbols.odex")) || strings.HasSuffix(info.Name(), ".vdex") || strings.HasSuffix(info.Name(), ".art") {
				outputFiles = append(outputFiles, relPath)
			} else if strings.HasSuffix(info.Name(), ".symbols.odex") || strings.HasSuffix(info.Name(), ".invocation") {
				symbolFiles = append(symbolFiles, relPath)
			}
		}
		return nil
	}); err != nil {
		return err
	}

	if symbolsZipPath != "" {
		if len(symbolFiles) > 0 {
			if err := writeOutputZip(symbolsZipPath, stagingDir, symbolFiles); err != nil {
				return err
			}
		} else {
			if err := createEmptyZip(symbolsZipPath); err != nil {
				return err
			}
		}
	}

	if len(outputFiles) > 0 {
		return writeOutputZip(outZipPath, stagingDir, outputFiles)
	} else {
		return createEmptyZip(outZipPath)
	}
}

func extractZip(zipPath string, destDir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("failed to open file %s: %v", zipPath, err)
	}
	defer r.Close()

	for _, f := range r.File {
		if filepath.IsAbs(f.Name) {
			return fmt.Errorf("absolute path in zip: %s", f.Name)
		}
		fpath := filepath.Join(destDir, f.Name)

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(fpath, 0755); err != nil {
				return err
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(fpath), 0755); err != nil {
			return err
		}

		out, err := os.OpenFile(fpath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode())
		if err != nil {
			return fmt.Errorf("failed to open output file %s: %v", fpath, err)
		}

		rc, err := f.Open()
		if err != nil {
			out.Close()
			return err
		}

		_, err = io.Copy(out, rc)
		rc.Close()
		out.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func writeOutputZip(outPath string, stagingDir string, outputFiles []string) error {
	builder := soong_zip.NewFileArgsBuilder().SourcePrefixToStrip(stagingDir)
	for _, relPath := range outputFiles {
		builder.File(filepath.Join(stagingDir, relPath))
	}

	return soong_zip.Zip(soong_zip.ZipArgs{
		FileArgs:         builder.FileArgs(),
		OutputFilePath:   outPath,
		WriteIfChanged:   true,
		NumParallelJobs:  runtime.NumCPU(),
		CompressionLevel: 5,
		StoreSymlinks:    true,
	})
}

func createEmptyZip(path string) error {
	return soong_zip.Zip(soong_zip.ZipArgs{
		OutputFilePath:   path,
		WriteIfChanged:   true,
		NumParallelJobs:  runtime.NumCPU(),
		CompressionLevel: 5,
		StoreSymlinks:    true,
	})
}
