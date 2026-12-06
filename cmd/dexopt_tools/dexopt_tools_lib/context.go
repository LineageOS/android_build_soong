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

// context.go defines the Context struct, which represents the runtime environment
// required by dex2oat. It constructs this environment by reading configuration files
// directly from the EROFS images. This includes parsing system properties, identifying
// the bootclasspath from protobuf files, extracting the primary and extension boot images,
// and resolving shared library dependencies from permission XMLs.
package dexopt_tools_lib

import (
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// SharedLibrary represents a shared Java library on the device, parsed from
// system configuration files (e.g., /system/etc/permissions/*.xml).
type SharedLibrary struct {
	Name                  string
	Path                  DevicePath
	Deps                  []string
	OnBootclasspathSince  string
	OnBootclasspathBefore string
}

// Filesystem abstracts the device's partitions, allowing the host to query
// and extract ("pull") files from the compressed partition images on-demand.
// This allows tools to interact with device paths as if the partition was mounted.
type Filesystem interface {
	// PullFiles extracts the requested device paths from the partition images
	// into a local host staging directory and returns their corresponding HostPaths.
	// It only extracts what is requested, minimizing disk I/O.
	PullFiles(devicePaths []DevicePath) ([]HostPath, error)

	// GetFileOnHost translates a device absolute path into its expected
	// absolute path in the host staging directory, without performing any extraction.
	GetFileOnHost(devicePath DevicePath) HostPath

	// ListDir returns a list of device paths contained within the given directory.
	// If dirsOnly is true, it filters out files and only returns subdirectories.
	ListDir(devicePath DevicePath, dirsOnly bool) ([]DevicePath, error)

	// Exists checks whether a given path exists within the device filesystem.
	Exists(devicePath DevicePath) (bool, error)
}

// Context holds the runtime environment state required by dex2oat.
// It bundles the boot images, classpaths, and extracted shared libraries needed
// to replicate the on-device compilation environment on the host.
type Context struct {
	BootImageDir    HostPath
	BootImages      []string
	ToolPaths       map[string]ToolPath
	Properties      map[string]string
	Classpaths      map[string][]DevicePath
	SharedLibraries map[string]*SharedLibrary
	Fs              Filesystem
}

// NewContext initializes a compilation Context. It extracts and parses property files,
// classpaths, boot images, and shared libraries from the provided Filesystem.
func NewContext(bootImageDir HostPath, toolPaths map[string]ToolPath, fs Filesystem, bootconfig string) (*Context, error) {
	ctx := Context{
		BootImageDir:    bootImageDir,
		ToolPaths:       toolPaths,
		SharedLibraries: make(map[string]*SharedLibrary),
		Fs:              fs,
	}

	props, err := loadProperties(fs, bootconfig)
	if err != nil {
		return nil, fmt.Errorf("failed to load properties: %w", err)
	}
	ctx.Properties = props

	classpaths, err := ctx.InitClasspaths()
	if err != nil {
		return nil, fmt.Errorf("failed to init class paths: %w", err)
	}
	ctx.Classpaths = classpaths

	bootImages, err := ctx.InitPrimaryBootImage()
	if err != nil {
		return nil, fmt.Errorf("failed to init primary boot image: %w", err)
	}
	ctx.BootImages = append(ctx.BootImages, bootImages)

	mainlineBootImages, err := ctx.InitMainlineBootImageExtension()
	if err != nil {
		return nil, fmt.Errorf("failed to init mainline boot image extension: %w", err)
	}
	if mainlineBootImages != "" {
		ctx.BootImages = append(ctx.BootImages, mainlineBootImages)
	}

	sharedLibs, err := ctx.InitSharedLibraries()
	if err != nil {
		return nil, fmt.Errorf("failed to init shared libraries: %w", err)
	}
	ctx.SharedLibraries = sharedLibs
	return &ctx, nil
}

// GetBootImageDir returns the host path to the directory containing the extracted boot images.
// If includeIsa is true, it appends the target instruction set architecture subdirectory.
func (ctx *Context) GetBootImageDir(includeIsa bool) HostPath {
	dir := ctx.BootImageDir
	if includeIsa {
		dir = dir.Join(ctx.GetInstructionSet())
	}
	return dir
}

// GetBootImage returns the full host path to a specific boot image file.
func (ctx *Context) GetBootImage(file string, includeIsa bool) HostPath {
	return ctx.GetBootImageDir(includeIsa).Join(file)
}

// GetBootImages returns a list of host paths for all loaded boot images.
func (ctx *Context) GetBootImages(includeIsa bool) []HostPath {
	var images []HostPath
	for _, file := range ctx.BootImages {
		images = append(images, ctx.GetBootImage(file, includeIsa))
	}
	return images
}

// GetHostTool resolves the path to a required build tool (e.g., aapt2, dex2oat) on the host.
func (ctx *Context) GetHostTool(tool string) (ToolPath, error) {
	if path, ok := ctx.ToolPaths[tool]; ok {
		return path, nil
	}
	return "", fmt.Errorf("tool path not found for: %s", tool)
}

// GetProperty retrieves the value of a system property parsed from the device's build.prop files.
func (ctx *Context) GetProperty(key string) string {
	return ctx.Properties[key]
}

// GetAbi returns the primary application binary interface (ABI) for the device.
func (ctx *Context) GetAbi() string {
	abilist := ctx.GetProperty("ro.product.cpu.abilist")
	parts := strings.Split(abilist, ",")
	if len(parts) > 0 {
		return parts[0]
	}
	return ""
}

var AbiToIsa = map[string]string{
	"armeabi":          "arm",
	"armeabi-v7a":      "arm",
	"arm64-v8a":        "arm64",
	"arm64-v8a-hwasan": "arm64",
	"x86":              "x86",
	"x86_64":           "x86_64",
	"riscv64":          "riscv64",
}

func (ctx *Context) GetInstructionSet() string {
	abi := ctx.GetAbi()
	if isa, ok := AbiToIsa[abi]; ok {
		return isa
	}
	return ""
}

// GetClasspath returns the list of device paths associated with a specific classpath
// variable (e.g., "BOOTCLASSPATH", "DEX2OATBOOTCLASSPATH").
func (ctx *Context) GetClasspath(key string) []DevicePath {
	return ctx.Classpaths[key]
}

// GetSharedLibrary looks up a parsed SharedLibrary by its name.
func (ctx *Context) GetSharedLibrary(name string) *SharedLibrary {
	if lib, ok := ctx.SharedLibraries[name]; ok {
		return lib
	}
	return nil
}

// GetFileOnHost exposes the underlying Filesystem's GetFileOnHost translation.
func (ctx *Context) GetFileOnHost(devicePath DevicePath) HostPath {
	return ctx.Fs.GetFileOnHost(devicePath)
}

// GetApexRoots queries the Filesystem to find all active APEX modules mounted under /apex.
func (ctx *Context) GetApexRoots() ([]DevicePath, error) {
	paths, err := ctx.Fs.ListDir(DevicePath("/apex"), false)
	if err != nil {
		return nil, err
	}

	var roots []DevicePath
	for _, path := range paths {
		name := path.Base()
		if !strings.Contains(name, "@") && name != "sharedlibs" {
			roots = append(roots, path)
		}
	}
	return roots, nil
}

type permissionsXml struct {
	XMLName       xml.Name         `xml:"permissions"`
	Libraries     []libraryXmlNode `xml:"library"`
	ApexLibraries []libraryXmlNode `xml:"apex-library"`
}

type libraryXmlNode struct {
	Name                  string `xml:"name,attr"`
	File                  string `xml:"file,attr"`
	Dependency            string `xml:"dependency,attr"`
	OnBootclasspathSince  string `xml:"on-bootclasspath-since,attr"`
	OnBootclasspathBefore string `xml:"on-bootclasspath-before,attr"`
}

// InitSharedLibraries scans the device partitions for XML permission/config files,
// parses them to identify shared Java libraries, and tracks their dependency trees.
func (ctx *Context) InitSharedLibraries() (map[string]*SharedLibrary, error) {
	res := make(map[string]*SharedLibrary)

	apexRoots, err := ctx.GetApexRoots()
	if err != nil {
		return nil, err
	}

	roots := append([]DevicePath{"/system", "/vendor", "/odm", "/product", "/system_ext"}, apexRoots...)
	var xmlDirsToCheck []DevicePath
	for _, root := range roots {
		xmlDirsToCheck = append(xmlDirsToCheck, root.Join("etc/permissions"))
		xmlDirsToCheck = append(xmlDirsToCheck, root.Join("etc/sysconfig"))
	}

	if sku := ctx.GetProperty("ro.boot.product.hardware.sku"); sku != "" {
		xmlDirsToCheck = append(xmlDirsToCheck, DevicePath("/odm").Join("etc/permissions/sku_"+sku))
		xmlDirsToCheck = append(xmlDirsToCheck, DevicePath("/odm").Join("etc/sysconfig/sku_"+sku))
	}
	if sku := ctx.GetProperty("ro.boot.product.vendor.sku"); sku != "" {
		xmlDirsToCheck = append(xmlDirsToCheck, DevicePath("/vendor").Join("etc/permissions/sku_"+sku))
		xmlDirsToCheck = append(xmlDirsToCheck, DevicePath("/vendor").Join("etc/sysconfig/sku_"+sku))
	}
	if sku := ctx.GetProperty("ro.boot.hardware.sku"); sku != "" {
		xmlDirsToCheck = append(xmlDirsToCheck, DevicePath("/product").Join("etc/permissions/sku_"+sku))
		xmlDirsToCheck = append(xmlDirsToCheck, DevicePath("/product").Join("etc/sysconfig/sku_"+sku))
	}

	var xmlDirs []DevicePath
	for _, dir := range xmlDirsToCheck {
		exists, err := ctx.Fs.Exists(dir)
		if err != nil {
			return nil, err
		}
		if exists {
			xmlDirs = append(xmlDirs, dir)
		}
	}

	var xmlFiles []DevicePath
	for _, dir := range xmlDirs {
		files, err := ctx.Fs.ListDir(dir, false)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			if f.Ext() == ".xml" {
				xmlFiles = append(xmlFiles, f)
			}
		}
	}

	hostPaths, err := ctx.Fs.PullFiles(xmlFiles)
	if err != nil {
		return nil, err
	}

	for _, hostPath := range hostPaths {
		data, err := os.ReadFile(hostPath.String())
		if err != nil {
			return nil, fmt.Errorf("failed to read permissions xml %s: %w", hostPath, err)
		}

		var nodes []libraryXmlNode

		var permXml permissionsXml
		if err := xml.Unmarshal(data, &permXml); err == nil && permXml.XMLName.Local == "permissions" {
			nodes = append(permXml.Libraries, permXml.ApexLibraries...)
		}

		for _, node := range nodes {
			if node.Name != "" && node.File != "" {
				deps := []string{}
				if node.Dependency != "" {
					deps = strings.Split(node.Dependency, ":")
				}

				lib := &SharedLibrary{
					Name:                  node.Name,
					Path:                  DevicePath(node.File),
					Deps:                  deps,
					OnBootclasspathSince:  node.OnBootclasspathSince,
					OnBootclasspathBefore: node.OnBootclasspathBefore,
				}

				// If it is in BCP, it can be safely ignored, so we don't care if the jar exists.
				// We register it so we can prune it from other libraries' dependencies.
				if ctx.CanBeSafelyIgnored(lib) {
					res[node.Name] = lib
					continue
				}

				exists, err := ctx.Fs.Exists(lib.Path)
				if err != nil {
					return nil, fmt.Errorf("failed to check existence of shared library %s jar %s: %w", node.Name, node.File, err)
				}
				if !exists {
					continue
				}
				res[node.Name] = lib
			}
		}
	}

	// Post-process to prune ignored or missing libraries from dependencies.
	for _, lib := range res {
		var activeDeps []string
		for _, depName := range lib.Deps {
			depLib := res[depName]
			if depLib == nil || ctx.CanBeSafelyIgnored(depLib) {
				continue
			}
			activeDeps = append(activeDeps, depName)
		}
		lib.Deps = activeDeps
	}

	return res, nil
}

// InitClasspaths uses the device's derive_classpath tool against the extracted bootclasspath.pb
// files to resolve the actual runtime classpaths.
func (ctx *Context) InitClasspaths() (map[string][]DevicePath, error) {
	var pbFiles []DevicePath

	apexRoots, err := ctx.GetApexRoots()
	if err != nil {
		return nil, err
	}

	roots := append([]DevicePath{"/system"}, apexRoots...)
	for _, root := range roots {
		pbFile := root.Join("etc/classpaths/bootclasspath.pb")
		exists, err := ctx.Fs.Exists(pbFile)
		if err != nil {
			return nil, err
		}
		if exists {
			pbFiles = append(pbFiles, pbFile)
		}
	}

	if _, err := ctx.Fs.PullFiles(pbFiles); err != nil {
		return nil, err
	}

	deriveTool, err := ctx.GetHostTool("derive_classpath")
	if err != nil {
		return nil, err
	}

	cmd := Command(
		deriveTool,
		"--glob-pattern-prefix="+ctx.Fs.GetFileOnHost("/").String(),
		"--override-device-sdk-version="+ctx.GetProperty("ro.build.version.sdk"),
		"--override-device-codename="+ctx.GetProperty("ro.build.version.codename"),
		"--override-device-known-codenames="+ctx.GetProperty("ro.build.version.known_codenames"),
		"/proc/self/fd/1",
	)

	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("derive_classpath failed: %w", err)
	}

	tokenized := make(map[string][]DevicePath)
	for _, line := range strings.Split(string(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 {
			var dps []DevicePath
			for _, s := range strings.Split(fields[2], ":") {
				dps = append(dps, DevicePath(s))
			}
			tokenized[fields[1]] = dps
		}
	}

	res := make(map[string][]DevicePath)
	for _, key := range []string{"DEX2OATBOOTCLASSPATH", "BOOTCLASSPATH"} {
		res[key] = tokenized[key]
		if _, err := ctx.Fs.PullFiles(res[key]); err != nil {
			return nil, err
		}
	}

	return res, nil
}

// InitPrimaryBootImage locates and pulls the primary boot image (boot.art) and its
// associated .oat and .vdex files from the device filesystem to the host.
func (ctx *Context) InitPrimaryBootImage() (string, error) {
	instructionSet := ctx.GetInstructionSet()
	jars := ctx.GetClasspath("DEX2OATBOOTCLASSPATH")
	bootImageFile := "boot.art"
	bootImageDir := ctx.GetBootImageDir(true)

	// Try to pull from device first (mirroring ErofsImageContext.py)
	bootImageFiles := []string{bootImageFile}
	if len(jars) > 0 {
		for _, jar := range jars[1:] {
			name := strings.TrimSuffix(jar.Base(), path.Ext(string(jar)))
			bootImageFiles = append(bootImageFiles, fmt.Sprintf("boot-%s.art", name))
		}
	}

	var allFiles []string
	for _, f := range bootImageFiles {
		name := strings.TrimSuffix(f, ".art")
		for _, suffix := range []string{".art", ".oat", ".vdex"} {
			allFiles = append(allFiles, name+suffix)
		}
	}

	bootImageDirOnDevice := DevicePath("/system/framework/").Join(instructionSet)
	var devicePaths []DevicePath
	for _, f := range allFiles {
		devicePaths = append(devicePaths, bootImageDirOnDevice.Join(f))
	}

	// Check if the primary image exists on device
	if exists, err := ctx.Fs.Exists(devicePaths[0]); err != nil {
		return "", err
	} else if !exists {
		return "", fmt.Errorf("%s doesn't exist", devicePaths[0])
	}

	hostPaths, err := ctx.Fs.PullFiles(devicePaths)
	if err == nil {
		if err := os.MkdirAll(bootImageDir.String(), 0755); err != nil {
			return "", err
		}
		for i, f := range allFiles {
			if err := ctx.copyFile(hostPaths[i], bootImageDir.Join(f)); err != nil {
				return "", err
			}
		}
	} else {
		return "", err
	}
	return bootImageFile, nil
}

// InitMainlineBootImageExtension locates and pulls the mainline extension boot image,
// which is required if the bootclasspath contains jars beyond the primary dex2oat bootclasspath.
func (ctx *Context) InitMainlineBootImageExtension() (string, error) {
	instructionSet := ctx.GetInstructionSet()
	dex2oatBcpSet := make(map[DevicePath]bool)
	for _, jar := range ctx.GetClasspath("DEX2OATBOOTCLASSPATH") {
		dex2oatBcpSet[jar] = true
	}

	var extensionJars []DevicePath
	for _, jar := range ctx.GetClasspath("BOOTCLASSPATH") {
		if !dex2oatBcpSet[jar] {
			extensionJars = append(extensionJars, jar)
		}
	}

	if len(extensionJars) == 0 {
		return "", nil
	}

	primaryBootImages := ctx.GetBootImages(false)
	primaryBootImage := primaryBootImages[0].Base()
	primaryName := strings.TrimSuffix(primaryBootImage, filepath.Ext(primaryBootImage))
	extName := strings.TrimSuffix(extensionJars[0].Base(), extensionJars[0].Ext())
	bootImageFile := fmt.Sprintf("%s-%s.art", primaryName, extName)

	bootImageDir := ctx.GetBootImageDir(true)

	// Try to pull from device first
	allFiles := []string{}
	for _, suffix := range []string{".art", ".oat", ".vdex"} {
		allFiles = append(allFiles, strings.TrimSuffix(bootImageFile, ".art")+suffix)
	}

	bootImageDirOnDevice := DevicePath("/system/framework/").Join(instructionSet)
	var devicePaths []DevicePath
	for _, f := range allFiles {
		devicePaths = append(devicePaths, bootImageDirOnDevice.Join(f))
	}

	if exists, err := ctx.Fs.Exists(devicePaths[0]); err != nil {
		return "", err
	} else if !exists {
		return "", fmt.Errorf("%s doesn't exist", devicePaths[0])
	}

	hostPaths, err := ctx.Fs.PullFiles(devicePaths)
	if err == nil {
		if err := os.MkdirAll(bootImageDir.String(), 0755); err != nil {
			return "", err
		}
		for i, f := range allFiles {
			if err := ctx.copyFile(hostPaths[i], bootImageDir.Join(f)); err != nil {
				return "", err
			}
		}
	}
	return bootImageFile, nil
}

func (ctx *Context) copyFile(src, dst HostPath) error {
	in, err := os.Open(src.String())
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst.String())
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, in)
	return err
}

func (ctx *Context) CanBeSafelyIgnored(lib *SharedLibrary) bool {
	if lib == nil {
		return false
	}
	for _, jar := range ctx.GetClasspath("BOOTCLASSPATH") {
		if lib.Path == jar {
			return true
		}
	}

	if lib.OnBootclasspathSince != "" && ctx.IsAtLeastSdkLevel(lib.OnBootclasspathSince) {
		return true
	}
	if lib.OnBootclasspathBefore != "" && !ctx.IsAtLeastSdkLevel(lib.OnBootclasspathBefore) {
		return true
	}
	return false
}

func (ctx *Context) getDeviceSdk() int {
	sdkStr := ctx.GetProperty("ro.build.version.sdk")
	sdk, err := strconv.Atoi(sdkStr)
	if err != nil {
		return 0
	}
	codename := ctx.GetProperty("ro.build.version.codename")
	if codename != "REL" {
		return 10000
	}
	return sdk
}

func (ctx *Context) IsAtLeastSdkLevel(level string) bool {
	deviceCodename := ctx.GetProperty("ro.build.version.codename")
	if deviceCodename != "REL" {
		return true
	}
	targetSdk, err := strconv.Atoi(level)
	if err != nil {
		return false
	}
	return ctx.getDeviceSdk() >= targetSdk
}
