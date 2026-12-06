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

// Generates dexopt buckets of a given partition for build-time dexopt.
// It extracts the necessary context from the filesystem images (like boot jars,
// properties, and supported ISAs), reads the dexpreopt_config.json configuration,
// groups the target APKs into separate buckets, and dispatches them to be processed
// in parallel. By partitioning the workload into buckets, it ensures that Ninja
// can distribute the compilation actions and maintain incremental build performance.
package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"android/soong/cmd/dexopt_tools/dexopt_tools_lib"
	"android/soong/third_party/zip"
	soong_zip "android/soong/zip"
)

var sdkRegex = regexp.MustCompile(`targetSdkVersion:'(.+)'`)
var libRegex = regexp.MustCompile(`uses-library(-not-required)?:'(.+)'`)

type config struct {
	SystemImg             string
	SystemExtImg          string
	ProductImg            string
	VendorImg             string
	OdmImg                string
	Partition             string
	NumBuckets            int
	OutDir                string
	Threads               int
	FsckErofsPath         string
	Aapt2Path             string
	AprotocPath           string
	DeriveClasspathPath   string
	ApexManifestProtoPath string
	DebugfsPath           string
	IsPrebuilt            bool
	Bootconfig            string
	BootconfigFile        string
	DefaultCompilerFilter string
}

func parseConfig() config {
	var cfg config
	flag.StringVar(&cfg.SystemImg, "system-img", "", "Path to system image.")
	flag.StringVar(&cfg.SystemExtImg, "system-ext-img", "", "Path to system_ext image.")
	flag.StringVar(&cfg.ProductImg, "product-img", "", "Path to product image.")
	flag.StringVar(&cfg.VendorImg, "vendor-img", "", "Path to vendor image.")
	flag.StringVar(&cfg.OdmImg, "odm-img", "", "Path to odm image.")
	flag.StringVar(&cfg.Partition, "partition", "", "Partition to scan (e.g., system).")
	flag.IntVar(&cfg.NumBuckets, "num-buckets", 64, "Number of buckets.")
	flag.StringVar(&cfg.OutDir, "out-dir", "", "Output directory.")
	flag.IntVar(&cfg.Threads, "threads", 4, "Number of threads.")
	flag.StringVar(&cfg.FsckErofsPath, "fsck-erofs-path", "", "Path to fsck.erofs tool.")
	flag.StringVar(&cfg.Aapt2Path, "aapt2-path", "", "Path to aapt2 tool.")
	flag.StringVar(&cfg.AprotocPath, "aprotoc-path", "", "Path to aprotoc tool.")
	flag.StringVar(&cfg.DeriveClasspathPath, "derive-classpath-path", "", "Path to derive_classpath tool.")
	flag.StringVar(&cfg.ApexManifestProtoPath, "apex-manifest-proto-path", "", "Path to apex_manifest.proto.")
	flag.StringVar(&cfg.DebugfsPath, "debugfs-path", "", "Path to debugfs tool.")
	flag.BoolVar(&cfg.IsPrebuilt, "is-prebuilt", false, "Whether it's a prebuilt build.")
	flag.StringVar(&cfg.Bootconfig, "bootconfig", "", "Space-separated bootconfig parameters.")
	flag.StringVar(&cfg.BootconfigFile, "bootconfig-file", "", "Path to bootconfig file.")
	flag.StringVar(&cfg.DefaultCompilerFilter, "default-compiler-filter", "verify", "Default compiler filter.")
	flag.Parse()
	return cfg
}

type appInfo struct {
	DevicePath  dexopt_tools_lib.DevicePath
	AppType     string
	IsSubdirApk bool
}

type command struct {
	OutDir        string   `json:"out_dir"`
	SymbolsOutDir string   `json:"symbols_out_dir,omitempty"`
	Args          []string `json:"args"`
}

type manifest struct {
	Commands []command `json:"commands"`
}

type dexpreoptConfig struct {
	Excluded        []string `json:"excluded"`
	StayInPartition []string `json:"stay_in_partition"`
	SpeedApps       []string `json:"speed_apps"`
}

type bucketProcessor struct {
	tempDir               string
	outDir                string
	partitionName         string
	isPrebuilt            bool
	ctx                   *dexopt_tools_lib.Context
	bcpJars               []dexopt_tools_lib.DevicePath
	bootImages            []string
	defaultIsa            string
	supportedIsas         map[string]bool
	speedApps             map[string]bool
	defaultCompilerFilter string
}

func getIsasForApk(hostApkPath string, defaultIsa string, supportedIsas map[string]bool) []string {
	r, err := zip.OpenReader(hostApkPath)
	if err != nil {
		return []string{defaultIsa}
	}
	defer r.Close()

	libAbis := make(map[string]bool)
	for _, f := range r.File {
		if strings.HasPrefix(f.Name, "lib/") && strings.Contains(f.Name[4:], "/") {
			parts := strings.Split(f.Name, "/")
			if len(parts) > 1 {
				libAbis[parts[1]] = true
			}
		}
	}

	apkIsas := make(map[string]bool)
	for abi := range libAbis {
		if isa, ok := dexopt_tools_lib.AbiToIsa[abi]; ok && supportedIsas[isa] {
			apkIsas[isa] = true
		}
	}

	if len(apkIsas) > 0 {
		var res []string
		for isa := range apkIsas {
			res = append(res, isa)
		}
		sort.Strings(res)
		return res
	}

	return []string{defaultIsa}
}

func getBucketId(devicePath string, numBuckets int) int {
	sum := sha256.Sum256([]byte(devicePath))
	// Take the last 8 bytes of the 32-byte hash (Binary Big Endian)
	// sum[24:32] represents the least significant bits
	val := binary.BigEndian.Uint64(sum[24:])
	return int(val % uint64(numBuckets))
}

func hasCode(hostApk string) bool {
	r, err := zip.OpenReader(hostApk)
	if err != nil {
		return false
	}
	defer r.Close()
	for _, f := range r.File {
		if f.Name == "classes.dex" {
			return true
		}
	}
	return false
}

func main() {
	cfg := parseConfig()

	if cfg.SystemImg == "" || cfg.Partition == "" || cfg.OutDir == "" || cfg.FsckErofsPath == "" ||
		cfg.Aapt2Path == "" || cfg.AprotocPath == "" ||
		cfg.DeriveClasspathPath == "" || cfg.DebugfsPath == "" {
		flag.Usage()
		log.Fatal("missing required arguments")
	}

	tempDir, err := os.MkdirTemp("", "generate_bucket_context_*")
	if err != nil {
		log.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	toolPaths := map[string]dexopt_tools_lib.ToolPath{
		"fsck.erofs":       dexopt_tools_lib.ToolPath(cfg.FsckErofsPath),
		"aapt2":            dexopt_tools_lib.ToolPath(cfg.Aapt2Path),
		"aprotoc":          dexopt_tools_lib.ToolPath(cfg.AprotocPath),
		"derive_classpath": dexopt_tools_lib.ToolPath(cfg.DeriveClasspathPath),
		"debugfs":          dexopt_tools_lib.ToolPath(cfg.DebugfsPath),
	}

	partitionImgs := map[string]dexopt_tools_lib.HostPath{
		"/system": dexopt_tools_lib.HostPath(cfg.SystemImg),
	}
	if cfg.SystemExtImg != "" {
		partitionImgs["/system_ext"] = dexopt_tools_lib.HostPath(cfg.SystemExtImg)
	}
	if cfg.ProductImg != "" {
		partitionImgs["/product"] = dexopt_tools_lib.HostPath(cfg.ProductImg)
	}
	if cfg.VendorImg != "" {
		partitionImgs["/vendor"] = dexopt_tools_lib.HostPath(cfg.VendorImg)
	}
	if cfg.OdmImg != "" {
		partitionImgs["/odm"] = dexopt_tools_lib.HostPath(cfg.OdmImg)
	}

	fs := dexopt_tools_lib.NewZipFilesystem(dexopt_tools_lib.HostPath(tempDir), partitionImgs, toolPaths, dexopt_tools_lib.HostPath(cfg.ApexManifestProtoPath))

	if err := run(fs, cfg, tempDir); err != nil {
		log.Fatal(err)
	}
}

func run(fs dexopt_tools_lib.Filesystem, cfg config, tempDir string) error {
	if err := os.MkdirAll(cfg.OutDir, 0755); err != nil {
		return fmt.Errorf("failed to create output dir: %v", err)
	}

	toolPaths := map[string]dexopt_tools_lib.ToolPath{
		"fsck.erofs":       dexopt_tools_lib.ToolPath(cfg.FsckErofsPath),
		"aapt2":            dexopt_tools_lib.ToolPath(cfg.Aapt2Path),
		"aprotoc":          dexopt_tools_lib.ToolPath(cfg.AprotocPath),
		"derive_classpath": dexopt_tools_lib.ToolPath(cfg.DeriveClasspathPath),
	}

	bootconfig := cfg.Bootconfig
	if cfg.BootconfigFile != "" {
		if content, err := os.ReadFile(cfg.BootconfigFile); err == nil {
			bootconfig = bootconfig + " " + string(content)
		} else {
			return fmt.Errorf("failed to read bootconfig file %s: %v", cfg.BootconfigFile, err)
		}
	}

	ctx, err := dexopt_tools_lib.NewContext(
		dexopt_tools_lib.HostPath(filepath.Join(tempDir, "boot_images")),
		toolPaths,
		fs,
		bootconfig,
	)
	if err != nil {
		return fmt.Errorf("failed to initialize context: %v", err)
	}

	bcpJars := ctx.GetClasspath("BOOTCLASSPATH")

	dex2oatBcp := ctx.GetClasspath("DEX2OATBOOTCLASSPATH")

	primaryBootImage := "boot.art"
	bootImages := []string{primaryBootImage}

	dex2oatBcpSet := make(map[dexopt_tools_lib.DevicePath]bool)
	for _, jar := range dex2oatBcp {
		dex2oatBcpSet[jar] = true
	}

	var extensionJars []dexopt_tools_lib.DevicePath
	for _, jar := range bcpJars {
		if !dex2oatBcpSet[jar] {
			extensionJars = append(extensionJars, jar)
		}
	}
	if len(extensionJars) > 0 {
		extName := strings.TrimSuffix(extensionJars[0].Base(), extensionJars[0].Ext())
		bootImages = append(bootImages, fmt.Sprintf("boot-%s.art", extName))
	}

	var isas []string

	// Grab the first ISA from the 64bit and 32bit lists to filter out native bridge ISAs
	if abilist64 := ctx.GetProperty("ro.product.cpu.abilist64"); abilist64 != "" {
		isas = append(isas, strings.Split(abilist64, ",")[0])
	}

	if abilist32 := ctx.GetProperty("ro.product.cpu.abilist32"); abilist32 != "" {
		isas = append(isas, strings.Split(abilist32, ",")[0])
	}

	if len(isas) == 0 {
		return fmt.Errorf("no supported ISAs found in abilist64 or abilist32")
	}

	supportedIsas := make(map[string]bool)
	for idx, isa := range isas {
		if mappedIsa, ok := dexopt_tools_lib.AbiToIsa[isa]; ok {
			isas[idx] = mappedIsa
		}
		supportedIsas[isas[idx]] = true
	}
	defaultIsa := isas[0]

	excludeList := make(map[string]bool)
	stayInPartitionList := make(map[string]bool)
	speedApps := make(map[string]bool)

	// Use path for device locations
	configFilePath := dexopt_tools_lib.DevicePath("/").Join(cfg.Partition, "etc/dexpreopt_config.json")
	if exists, _ := fs.Exists(configFilePath); exists {
		hostPaths, err := fs.PullFiles([]dexopt_tools_lib.DevicePath{configFilePath})
		if err == nil && len(hostPaths) > 0 {
			data, err := os.ReadFile(hostPaths[0].String())
			if err != nil {
				log.Printf("Warning: failed to read config file: %v", err)
			} else {
				var cfg dexpreoptConfig
				if err := json.Unmarshal(data, &cfg); err != nil {
					log.Printf("Warning: failed to parse config JSON: %v", err)
				} else {
					for _, line := range cfg.Excluded {
						excludeList[line] = true
					}
					for _, line := range cfg.StayInPartition {
						stayInPartitionList[line] = true
					}
					for _, line := range cfg.SpeedApps {
						speedApps[line] = true
					}
				}
			}
		}
	}

	appsByBucket := make(map[string][]appInfo)

	for _, appType := range []string{"app", "priv-app"} {
		// Use path.Join for device partitions
		rootPath := dexopt_tools_lib.DevicePath("/").Join(cfg.Partition, appType)
		if exists, _ := fs.Exists(rootPath); !exists {
			continue
		}

		apks, err := scanApks(fs, rootPath)
		if err != nil {
			return err
		}

		for _, item := range apks {
			relPath, err := filepath.Rel(path.Join("/", cfg.Partition), item.String())
			if err != nil {
				return fmt.Errorf("failed to get relative path for %s: %v", item, err)
			}
			if excludeList[relPath] {
				continue
			}

			if _, err := fs.PullFiles([]dexopt_tools_lib.DevicePath{item}); err != nil {
				return fmt.Errorf("failed to pull %s: %v", item, err)
			}

			hostApk := fs.GetFileOnHost(item).String()
			if !hasCode(hostApk) {
				continue
			}

			bid := ""
			// Prebuilt flows don't support stay-in-partition because we can't easily merge
			// artifacts back into a pre-signed, pre-compiled partition image.
			if !cfg.IsPrebuilt && stayInPartitionList[relPath] {
				bid = "dexopt" // Special bucket that gets merged back to the source partition
			} else {
				// Stable assignment ensures incremental changes don't cause massive recompilation
				bid = strconv.Itoa(getBucketId(item.String(), cfg.NumBuckets))
			}
			isSubdir := isSubdirectoryApk(relPath)
			appsByBucket[bid] = append(appsByBucket[bid], appInfo{
				DevicePath:  item,
				AppType:     appType,
				IsSubdirApk: isSubdir,
			})
		}
	}

	processor := &bucketProcessor{
		tempDir:               tempDir,
		outDir:                cfg.OutDir,
		partitionName:         cfg.Partition,
		isPrebuilt:            cfg.IsPrebuilt,
		ctx:                   ctx,
		bcpJars:               bcpJars,
		bootImages:            bootImages,
		defaultIsa:            defaultIsa,
		supportedIsas:         supportedIsas,
		speedApps:             speedApps,
		defaultCompilerFilter: cfg.DefaultCompilerFilter,
	}

	var wg sync.WaitGroup
	semaphore := make(chan struct{}, cfg.Threads)

	// Explicitly iterate over all possible buckets to ensure empty zip artifacts are generated for the build graph.
	var allBids []string
	for i := 0; i < cfg.NumBuckets; i++ {
		allBids = append(allBids, strconv.Itoa(i))
	}
	if !cfg.IsPrebuilt {
		allBids = append(allBids, "dexopt")
	}

	errChan := make(chan error, len(allBids))

	for _, bid := range allBids {
		apks := appsByBucket[bid] // This will be safely nil/empty if no apps
		wg.Go(func() {
			semaphore <- struct{}{}
			defer func() { <-semaphore }()
			if err := processor.processBucket(bid, apks); err != nil {
				errChan <- err
			}
		})
	}
	wg.Wait()
	close(errChan)

	for err := range errChan {
		return err
	}
	return nil
}

func (p *bucketProcessor) processBucket(bid string, apks []appInfo) error {
	zipMap := make(map[string]string)
	commands := []command{}

	for _, app := range apks {
		appId := strings.TrimSuffix(app.DevicePath.Base(), ".apk")
		relPath, err := filepath.Rel(path.Join("/", p.partitionName), app.DevicePath.String())
		if err != nil {
			return fmt.Errorf("failed to get relative path for %s: %v", app.DevicePath, err)
		}
		if _, err := p.ctx.Fs.PullFiles([]dexopt_tools_lib.DevicePath{app.DevicePath}); err != nil {
			return fmt.Errorf("failed to pull %s in bucket %s: %w", app.DevicePath, bid, err)
		}

		hostApk := p.ctx.GetFileOnHost(app.DevicePath).String()

		profilePath := dexopt_tools_lib.DevicePath(app.DevicePath.String() + ".prof")
		hasProfile, _ := p.ctx.Fs.Exists(profilePath)
		if hasProfile {
			p.ctx.Fs.PullFiles([]dexopt_tools_lib.DevicePath{profilePath})
		}

		compilerFilter := p.defaultCompilerFilter
		if compilerFilter == "" {
			compilerFilter = "verify"
		}
		if p.speedApps[relPath] {
			compilerFilter = "speed"
		} else if hasProfile {
			compilerFilter = "speed-profile"
		}

		targetSdkVersion := "10000"
		var sharedLibraryDeps []string

		if app.IsSubdirApk {
			compilerFilter = "verify"
		} else {
			badging, err := runAapt2Badging(p.ctx, hostApk)
			if err != nil {
				return err
			}
			targetSdkVersion = badging.targetSdkVersion
			sharedLibraryDeps, err = resolveSharedLibraryDeps(p.ctx, badging)
			if err != nil {
				return fmt.Errorf("failed to resolve shared library deps for %s: %w", app.DevicePath, err)
			}

			// Recursively track and bundle all shared libraries in the CLC dependency tree
			// so that dex2oat has local access to them during compilation.
			_, clcFiles, err := dexopt_tools_lib.EncodeClc(p.ctx, nil, sharedLibraryDeps, true)
			if err != nil {
				return fmt.Errorf("failed to encode host CLC for %s: %w", app.DevicePath, err)
			}
			for _, h := range clcFiles {
				zipMap[h] = strings.TrimPrefix(h, p.tempDir+"/")
			}
		}

		targetIsas := getIsasForApk(hostApk, p.defaultIsa, p.supportedIsas)
		relApk := path.Join("apps", relPath)
		zipMap[hostApk] = relApk

		for _, isa := range targetIsas {
			// Using standard string concatenation for paths since this must match the expected format string exactly
			appOutDir := path.Join(p.partitionName, path.Dir(relPath), "oat", isa)
			appSymbolsOutDir := appOutDir
			if bid == "dexopt" {
				appOutDir = path.Join(path.Dir(relPath), "oat", isa)
			}

			dex2oatCmd := []string{
				"--dex-file=" + relApk,
				"--dex-location=" + app.DevicePath.String(),
			}

			// bcpPaths are packed into the common context zip. No need to pack to buckets.
			var bcpPaths []string
			var bcpLocations []string
			for _, jar := range p.bcpJars {
				h := p.ctx.GetFileOnHost(jar).String()
				bcpPaths = append(bcpPaths, strings.TrimPrefix(h, p.tempDir+"/"))
				bcpLocations = append(bcpLocations, jar.String())
			}
			dex2oatCmd = append(dex2oatCmd, "--runtime-arg", "-Xbootclasspath:"+strings.Join(bcpPaths, ":"))
			dex2oatCmd = append(dex2oatCmd, "--runtime-arg", "-Xbootclasspath-locations:"+strings.Join(bcpLocations, ":"))

			// We generate two versions of the CLC:
			// 1. clcHost: Uses relative paths matching the staging directory structure so dex2oat can resolve files locally.
			// 2. clcDevice: Uses absolute device paths which gets recorded into the .odex file for runtime validation.
			clcHost, _, _ := dexopt_tools_lib.EncodeClc(p.ctx, nil, sharedLibraryDeps, true)
			clcHost = strings.ReplaceAll(clcHost, p.tempDir+"/", "")
			clcDevice, _, _ := dexopt_tools_lib.EncodeClc(p.ctx, nil, sharedLibraryDeps, false)

			dex2oatCmd = append(dex2oatCmd, "--class-loader-context="+clcHost)
			dex2oatCmd = append(dex2oatCmd, "--stored-class-loader-context="+clcDevice)

			// bootImagePaths are packed into the common context zip. No need to pack to buckets.
			var bootImagePaths []string
			for _, img := range p.bootImages {
				hostPath := p.ctx.GetBootImage(img, false).String()
				relPath := strings.TrimPrefix(hostPath, p.tempDir+"/")
				bootImagePaths = append(bootImagePaths, relPath)
			}
			dex2oatCmd = append(dex2oatCmd, "--boot-image="+strings.Join(bootImagePaths, ":"))

			dex2oatCmd = append(dex2oatCmd, "--compiler-filter="+compilerFilter)
			if hasProfile {
				profHost := p.ctx.GetFileOnHost(profilePath).String()
				relProf := strings.TrimPrefix(profHost, p.tempDir+"/")
				zipMap[profHost] = relProf
				dex2oatCmd = append(dex2oatCmd, "--profile-file="+relProf)
			}

			dex2oatCmd = append(dex2oatCmd, "--oat-file="+appOutDir+"/"+appId+".odex")
			if compilerFilter == "speed-profile" {
				dex2oatCmd = append(dex2oatCmd, "--app-image-file="+appOutDir+"/"+appId+".art")
			}
			dex2oatCmd = append(dex2oatCmd, "--instruction-set="+isa)

			if feat := p.ctx.GetProperty(fmt.Sprintf("dalvik.vm.isa.%s.features", isa)); feat != "" {
				dex2oatCmd = append(dex2oatCmd, "--instruction-set-features="+feat)
			}
			if vari := p.ctx.GetProperty(fmt.Sprintf("dalvik.vm.isa.%s.variant", isa)); vari != "" {
				dex2oatCmd = append(dex2oatCmd, "--instruction-set-variant="+vari)
			}

			if xms := p.ctx.GetProperty("dalvik.vm.dex2oat-Xms"); xms != "" {
				dex2oatCmd = append(dex2oatCmd, "--runtime-arg", "-Xms"+xms)
			}
			if xmx := p.ctx.GetProperty("dalvik.vm.dex2oat-Xmx"); xmx != "" {
				dex2oatCmd = append(dex2oatCmd, "--runtime-arg", "-Xmx"+xmx)
			}
			if p.ctx.GetProperty("ro.dalvik.vm.enable_uffd_gc") == "true" {
				dex2oatCmd = append(dex2oatCmd, "--runtime-arg", "-Xgc:CMC")
			}

			dex2oatCmd = append(dex2oatCmd, "--android-root=out/empty", "--compilation-reason=prebuilt", "--force-determinism")
			dex2oatCmd = append(dex2oatCmd, "--runtime-arg", "-Xtarget-sdk-version:"+targetSdkVersion)
			dex2oatCmd = append(dex2oatCmd, "--no-inline-from=core-oj.jar")

			if p.ctx.GetProperty("dalvik.vm.allow_profile_code") == "true" {
				dex2oatCmd = append(dex2oatCmd, "--allow-profile-code")
			}
			if sdk := p.ctx.GetProperty("ro.build.version.sdk"); sdk != "" {
				dex2oatCmd = append(dex2oatCmd, fmt.Sprintf("--assume-value=Landroid/os/Build$VERSION;->SDK_INT:%s", sdk))
			}
			dex2oatCmd = append(dex2oatCmd, "--generate-build-id", "--abort-on-hard-verifier-error")

			if fmt := p.ctx.GetProperty("dalvik.vm.appimageformat"); fmt != "" {
				dex2oatCmd = append(dex2oatCmd, "--image-format="+fmt)
			}
			if rscs := p.ctx.GetProperty("dalvik.vm.dex2oat-resolve-startup-strings"); rscs != "" {
				dex2oatCmd = append(dex2oatCmd, "--resolve-startup-const-strings="+rscs)
			}
			dex2oatCmd = append(dex2oatCmd, "--oat-symbols="+appSymbolsOutDir+"/"+appId+".symbols.odex")
			dex2oatCmd = append(dex2oatCmd, "--generate-debug-info")
			dex2oatCmd = append(dex2oatCmd, "--strip")
			if p.ctx.GetProperty("dalvik.vm.dex2oat-minidebuginfo") == "true" {
				dex2oatCmd = append(dex2oatCmd, "--generate-mini-debug-info")
			}
			if mibs := p.ctx.GetProperty("dalvik.vm.dex2oat-max-image-block-size"); mibs != "" {
				dex2oatCmd = append(dex2oatCmd, "--max-image-block-size="+mibs)
			}
			if vlat := p.ctx.GetProperty("dalvik.vm.dex2oat-very-large"); vlat != "" {
				dex2oatCmd = append(dex2oatCmd, "--very-large-app-threshold="+vlat)
			}
			dex2oatCmd = append(dex2oatCmd, "--runtime-arg", "-Xhidden-api-policy:enabled")
			dex2oatCmd = append(dex2oatCmd, "--avoid-storing-invocation")
			dex2oatCmd = append(dex2oatCmd, "--write-invocation-to="+appSymbolsOutDir+"/"+appId+".invocation")

			commands = append(commands, command{
				OutDir:        appOutDir,
				SymbolsOutDir: appSymbolsOutDir,
				Args:          dex2oatCmd,
			})
		}
	}

	manifest := manifest{Commands: commands}
	manifestData, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal JSON for bucket %s: %v", bid, err)
	}

	jsonPath := filepath.Join(p.tempDir, fmt.Sprintf("commands_%s.json", bid))
	if err := os.WriteFile(jsonPath, manifestData, 0644); err != nil {
		return fmt.Errorf("failed to write commands.json for bucket %s: %v", bid, err)
	}

	zipName := fmt.Sprintf("dependencies_and_metadata_%s_%s.zip", p.partitionName, bid)
	zipPath := filepath.Join(p.outDir, zipName)

	if err := writeBucketZip(zipPath, zipMap, jsonPath); err != nil {
		return fmt.Errorf("failed to write bucket zip to %s: %v", zipPath, err)
	}

	return nil
}

func writeBucketZip(outPath string, zipMap map[string]string, manifestPath string) error {
	builder := soong_zip.NewFileArgsBuilder()

	builder.ExplicitPathInZip("commands.json").File(manifestPath)

	var hosts []string
	for h := range zipMap {
		hosts = append(hosts, h)
	}
	sort.Strings(hosts)

	for _, host := range hosts {
		rel := zipMap[host]
		builder.ExplicitPathInZip(rel).File(host)
	}

	err := soong_zip.Zip(soong_zip.ZipArgs{
		FileArgs:         builder.FileArgs(),
		OutputFilePath:   outPath,
		WriteIfChanged:   true,
		NumParallelJobs:  runtime.NumCPU(),
		CompressionLevel: 5, // 5 uses less space and (surprisingly) takes less time.
		StoreSymlinks:    true,
	})
	if err != nil {
		return fmt.Errorf("failed to create zip %s: %w", outPath, err)
	}
	return nil
}

func scanApks(fs dexopt_tools_lib.Filesystem, root dexopt_tools_lib.DevicePath) ([]dexopt_tools_lib.DevicePath, error) {
	var apks []dexopt_tools_lib.DevicePath
	hostRoot := fs.GetFileOnHost(root).String()

	err := filepath.WalkDir(hostRoot, func(hostPath string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && filepath.Ext(hostPath) == ".apk" {
			rel, err := filepath.Rel(hostRoot, hostPath)
			if err != nil {
				return err
			}
			apks = append(apks, root.Join(filepath.ToSlash(rel)))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return apks, nil
}

var standardAppPattern = regexp.MustCompile(`^(priv-)?app/[^/]+/[^/]+\.apk$`)

func isSubdirectoryApk(relPath string) bool {
	return !standardAppPattern.MatchString(relPath)
}

type badgingInfo struct {
	targetSdkVersion string
	requiredLibs     []string
	optionalLibs     []string
}

func runAapt2Badging(ctx *dexopt_tools_lib.Context, hostApk string) (*badgingInfo, error) {
	aapt2, err := ctx.GetHostTool("aapt2")
	if err != nil {
		return nil, fmt.Errorf("aapt2 tool not found: %w", err)
	}
	cmd := dexopt_tools_lib.Command(aapt2, "dump", "badging", hostApk)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("aapt2 dump badging failed for %s: %v", hostApk, err)
	}

	info := &badgingInfo{
		targetSdkVersion: "10000",
	}

	if match := sdkRegex.FindSubmatch(output); len(match) > 1 {
		if _, err := strconv.Atoi(string(match[1])); err == nil {
			info.targetSdkVersion = string(match[1])
		}
	}

	matches := libRegex.FindAllSubmatch(output, -1)
	for _, m := range matches {
		libName := string(m[2])
		isRequired := (string(m[1]) == "")
		if isRequired {
			info.requiredLibs = append(info.requiredLibs, libName)
		} else {
			info.optionalLibs = append(info.optionalLibs, libName)
		}
	}

	return info, nil
}

func resolveSharedLibraryDeps(ctx *dexopt_tools_lib.Context, info *badgingInfo) ([]string, error) {
	requiredLibs := slices.Clone(info.requiredLibs)
	optionalLibs := slices.Clone(info.optionalLibs)
	targetSdkVersionInt, _ := strconv.Atoi(info.targetSdkVersion)

	// 1. WearSdkUpdater: Remove wear-sdk unconditionally
	removeLibrary(&requiredLibs, &optionalLibs, "wear-sdk")

	// 2. AndroidNetIpSecIkeUpdater: Remove android.net.ipsec.ike unconditionally
	removeLibrary(&requiredLibs, &optionalLibs, "android.net.ipsec.ike")

	// 3. ComGoogleAndroidMapsUpdater: Remove com.google.android.maps unconditionally
	removeLibrary(&requiredLibs, &optionalLibs, "com.google.android.maps")

	// 4. OrgApacheHttpLegacyUpdater: Add org.apache.http.legacy if target < 28 (P)
	if targetSdkVersionInt < 28 {
		prefixRequiredLibrary(&requiredLibs, &optionalLibs, "org.apache.http.legacy")
	}

	// 5. AndroidHidlUpdater: Add android.hidl.base/manager if target < 29 (Q), else remove them
	if targetSdkVersionInt < 29 {
		prefixRequiredLibrary(&requiredLibs, &optionalLibs, "android.hidl.base-V1.0-java")
		prefixRequiredLibrary(&requiredLibs, &optionalLibs, "android.hidl.manager-V1.0-java")
	} else {
		removeLibrary(&requiredLibs, &optionalLibs, "android.hidl.base-V1.0-java")
		removeLibrary(&requiredLibs, &optionalLibs, "android.hidl.manager-V1.0-java")
	}

	// 6. AndroidTestRunnerSplitUpdater: Add android.test.mock if android.test.runner is present
	if hasLibrary(requiredLibs, optionalLibs, "android.test.runner") {
		prefixImplicitDependency(&requiredLibs, &optionalLibs, "android.test.runner", "android.test.mock")
	}

	// 7. AndroidTestBaseUpdater: Add android.test.base if target < 30 (R), else if runner is present
	if targetSdkVersionInt < 30 {
		prefixRequiredLibrary(&requiredLibs, &optionalLibs, "android.test.base")
	} else {
		if hasLibrary(requiredLibs, optionalLibs, "android.test.runner") {
			prefixImplicitDependency(&requiredLibs, &optionalLibs, "android.test.runner", "android.test.base")
		}
	}

	// 8. TODO: WindowManagerExtensionsUpdater

	// ApexSharedLibraryUpdater
	var sharedLibraryDeps []string
	for _, libName := range requiredLibs {
		lib := ctx.GetSharedLibrary(libName)
		if lib == nil {
			return nil, fmt.Errorf("required shared library %q not found in context (missing library or jar)", libName)
		}
		if !ctx.CanBeSafelyIgnored(lib) {
			sharedLibraryDeps = append(sharedLibraryDeps, libName)
		}
	}

	for _, libName := range optionalLibs {
		lib := ctx.GetSharedLibrary(libName)
		if lib == nil {
			// Optional library is missing, skip it
			continue
		}
		if !ctx.CanBeSafelyIgnored(lib) {
			sharedLibraryDeps = append(sharedLibraryDeps, libName)
		}
	}

	return sharedLibraryDeps, nil
}

func removeLibrary(required, optional *[]string, libName string) {
	*required = slices.DeleteFunc(*required, func(s string) bool { return s == libName })
	*optional = slices.DeleteFunc(*optional, func(s string) bool { return s == libName })
}

func hasLibrary(required, optional []string, libName string) bool {
	return slices.Contains(required, libName) || slices.Contains(optional, libName)
}

func prefixRequiredLibrary(required, optional *[]string, libName string) {
	if !hasLibrary(*required, *optional, libName) {
		*required = append([]string{libName}, *required...)
	}
}

// Add an implicit dependency.
//
// If the package has an existing dependency on `existing`, then prefix it with the `implicit` if it
// is not already in the list of libraries.
func prefixImplicitDependency(required, optional *[]string, existing, implicit string) {
	if hasLibrary(*required, *optional, implicit) {
		return
	}

	if slices.Contains(*required, existing) {
		*required = append([]string{implicit}, *required...)
	} else if slices.Contains(*optional, existing) {
		*optional = append([]string{implicit}, *optional...)
	}
}
