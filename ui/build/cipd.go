// Copyright 2025 Google Inc. All rights reserved.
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

package build

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"android/soong/ui/build/paths"
	"android/soong/ui/metrics"
)

const (
	cipdProxyPolicyPath = "build/soong/ui/build/cipd_proxy_policy.txtpb"
	cipdProxyUrlKey     = "CIPD_PROXY_URL"
)

var (
	cipdStdoutRE = regexp.MustCompile(fmt.Sprintf("^%s=(.*)$", cipdProxyUrlKey))
)

func cipdPath(config Config) string {
	return filepath.Join("prebuilts/cipd", config.HostPrebuiltTag(), "cipd")
}

func shouldRunCIPDProxy(ctx Context, config Config) bool {
	cipdPath := cipdPath(config)
	_, err := os.Stat(cipdPath)
	if err != nil {
		ctx.Verbosef("cipd binary not found at %v, disabling proxy", cipdPath)
		return false
	}
	return true
}

func checkCIPDAuth(ctx Context, config Config) error {
	e := ctx.BeginTrace(metrics.RunSetupTool, "cipdAuthCheck")
	defer e.End()

	const (
		// This package is configured so that any credential (but not anonymous) can
		// read it. It contains no instance data at all
		testPkg = "android/cipd_access/general"

		// ADC=allow will prefer:
		//   * LUCI_AUTH_CREDENTIAL_HELPER, if it is in the environment.
		//   * Application Default Credentials, if available via GCE metadata service
		//     or via `gcloud auth application-default login`.
		//   * CIPD native auth (e.g. `cipd auth-login`). We don't instruct folks
		//     to log in this way in android, but it will work if someone already
		//     has this auth, e.g. from chromium development.
		authArg = "-application-default-credentials=allow"
	)

	// Prints every line in `out` prefixed with `>>`.
	printPrefixed := func(out []byte) {
		for line := range bytes.SplitSeq(bytes.TrimSuffix(out, []byte("\n")), []byte("\n")) {
			ctx.Printf(">> %s", bytes.TrimSpace(line))
		}
	}

	cipdExe := cipdPath(config)
	switch config.cipdAuthConfig {
	case CIPD_AUTH_CHECK, CIPD_AUTH_REQUIRE:
		ctx.Status.Status("Checking CIPD Access...")
		aclCheckCmd := Command(ctx, config, nil, "cipd acl-check", cipdExe,
			"acl-check", "-reader", authArg, testPkg)

		if out, err := aclCheckCmd.CombinedOutput(); err != nil {
			ctx.Printf("$ %s acl-check -reader %s %s", cipdExe, authArg, testPkg)
			printPrefixed(out)

			if aclCheckCmd.Cmd.ProcessState != nil && aclCheckCmd.Cmd.ProcessState.ExitCode() == 2 {
				// Pass; the output already shows the account does not have access.
			} else {
				ctx.Printf("Unknown error: %s", err)
			}

			ctx.Println()
			ctx.Printf("$ %s auth-info %s", cipdExe, authArg)
			out, _ = Command(ctx, config, nil, "cipd auth-info", cipdExe, "auth-info", authArg).CombinedOutput()
			printPrefixed(out)

			ctx.Println()
			ctx.Printf("For Googlers see go/android-cipd-auth.")
			ctx.Println()
			ctx.Printf("Otherwise run:")
			ctx.Printf("   gcloud auth application-default login --disable-quota-project")
			ctx.Println()
			ctx.Printf("And try again.")
			ctx.Println()

			if config.cipdAuthConfig == CIPD_AUTH_REQUIRE {
				ctx.Printf("To make this check non-blocking, set $%s=%s",
					CipdAuthConfigEnvVar, CIPD_AUTH_CHECK)
				ctx.Println()
				return errors.New("CIPD auth check was required.")
			} else {
				ctx.Printf("To skip this check entirely, set $%s=%s",
					CipdAuthConfigEnvVar, CIPD_AUTH_SKIP)
			}
		}
		return nil
	case CIPD_AUTH_SKIP, CIPD_AUTH_DISABLE:
		return nil
	default:
		return fmt.Errorf("unknown cipdAuthConfig: %s", config.cipdAuthConfig)
	}
}

func startCIPDProxyServer(ctx Context, config Config) *daemon {
	const authArg = "-application-default-credentials=allow"

	cipdExe := cipdPath(config)
	var (
		cmd  *Cmd
		addr *paths.SocketAddr

		stderrDone    = make(chan struct{})
		waitForStderr = sync.OnceFunc(func() { <-stderrDone })
	)

	startProxy := func() error {
		if err := checkCIPDAuth(ctx, config); err != nil {
			return err
		}

		ctx.Status.Status("Starting CIPD proxy server...")

		socketPath := absPath(ctx, filepath.Join(config.SoongOutDir(), "cipd_proxy.sock"))
		if _, err := os.Stat(socketPath); err == nil {
			ctx.Verbosef("%s was not cleaned up from the last build, deleting it.", socketPath)
			if err := os.Remove(socketPath); err != nil {
				return fmt.Errorf("failed to remove old cipd proxy socket %s: %w", socketPath, err)
			}
		}

		var err error
		addr, err = paths.SocketAddrFactory(socketPath, paths.UsedInNsjail)
		if err != nil {
			return fmt.Errorf("failed to create socket address for cipd proxy: %w", err)
		}
		addrNeedsCleanup := true
		defer func() {
			if addrNeedsCleanup {
				addr.Cleanup()
			}
		}()

		cipdArgs := []string{
			"proxy", "-proxy-policy", cipdProxyPolicyPath,
			"-log-level", "warning",
			"-read-only-cache-dir", absPath(ctx, "cipd_cache"),
			"-unix-socket", addr.Name,
		}
		if config.cipdAuthConfig != CIPD_AUTH_DISABLE {
			cipdArgs = append(cipdArgs, authArg)
		}

		cipdCmd := fmt.Sprintf("cipd %s", strings.Join(cipdArgs, " "))
		ctx.Verbosef("Starting CIPD proxy server with: %s", cipdCmd)

		cmd = Command(ctx, config, nil, "cipd proxy", cipdExe, cipdArgs...)
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return fmt.Errorf("failed to get stdout pipe for cipd proxy: %w", err)
		}
		stderr, err := cmd.StderrPipe()
		if err != nil {
			return fmt.Errorf("failed to get stderr pipe for cipd proxy: %w", err)
		}

		if err := cmd.Start(); err != nil {
			return fmt.Errorf("failed to start cipd proxy: %w", err)
		}

		addrNeedsCleanup = false

		go func() {
			defer close(stderrDone)

			// Log any error output from cipd until it exits.
			scanner := bufio.NewScanner(stderr)
			for scanner.Scan() {
				ctx.Printf("cipd: %v", scanner.Text())
			}
			if err := scanner.Err(); err != nil {
				ctx.Printf("cipd: stderr I/O: %s", err)
			}
		}()

		stdoutData, err := io.ReadAll(stdout)
		if err != nil {
			return fmt.Errorf("cipd: stdout I/O: %s", err)
		}

		matches := cipdStdoutRE.FindSubmatch(bytes.TrimSpace(stdoutData))
		if matches == nil {
			return fmt.Errorf("cipd: malformed output: %q", stdoutData)
		}
		if proxyUrl := string(matches[1]); proxyUrl != "unix://"+addr.Name {
			return fmt.Errorf("cipd: unexpected proxyURL: %q vs %q", proxyUrl, addr.Name)
		}
		return nil
	}

	startDone := make(chan error, 1)
	go func() {
		e := ctx.BeginTrace(metrics.RunSetupTool, "cipdProxyStart")
		defer e.End()

		defer func() {
			// If we exit startProxy without ever starting the command, then our
			// goroutine assigned to consume stderr will never run, and will never
			// signal that stderr is done. Close it out so that daemon.stop does not
			// block on this.
			if cmd == nil || cmd.Process == nil {
				close(stderrDone)
			}
		}()

		startDone <- startProxy()
	}()
	waitForStart := sync.OnceValue(func() error { return <-startDone })

	return &daemon{
		name: "cipd proxy",
		ensureRunning: func(config Config) error {
			if err := waitForStart(); err != nil {
				return err
			}
			config.environ.Set(cipdProxyUrlKey, "unix://"+addr.Name)
			ctx.Verbosef("Started CIPD proxy listening on %s", addr.Name)
			return nil
		},
		stop: func() <-chan error {
			done := make(chan error, 1)
			go func() {
				defer close(done)

				_ = waitForStart()
				if cmd != nil && cmd.Cmd != nil && cmd.Cmd.Process != nil {
					cmd.Cmd.Process.Kill()
				}
				waitForStderr()
				if addr != nil {
					if err := os.Remove(addr.OriginalName); err != nil && !os.IsNotExist(err) {
						done <- fmt.Errorf("failed to clean up cipd proxy socket %s: %v.\n", addr.OriginalName, err)
					}
					addr.Cleanup()
				}
			}()
			return done
		},
	}
}
