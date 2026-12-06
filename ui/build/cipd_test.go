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

package build

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"android/soong/ui/logger"
	"android/soong/ui/status"
)

type mockStatusOutput struct {
	flushed bool
}

func (m *mockStatusOutput) StartAction(action *status.Action, counts status.Counts)       {}
func (m *mockStatusOutput) FinishAction(result status.ActionResult, counts status.Counts) {}
func (m *mockStatusOutput) Message(level status.MsgLevel, msg string)                     {}
func (m *mockStatusOutput) Flush() {
	m.flushed = true
}
func (m *mockStatusOutput) Write(p []byte) (n int, err error) {
	return len(p), nil
}

func TestStartCIPDProxyServer_FailureResetsTerminal(t *testing.T) {
	// Create temp directory for sandbox
	tmpDir, err := os.MkdirTemp("", "cipd_test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	// Change working directory to tmpDir
	curDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(curDir)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}

	// Create dummy build/soong/root.bp to pass checkTopDir
	err = os.MkdirAll("build/soong", 0755)
	if err != nil {
		t.Fatal(err)
	}
	err = os.WriteFile("build/soong/root.bp", []byte{}, 0644)
	if err != nil {
		t.Fatal(err)
	}

	// Create a dummy config to get HostPrebuiltTag
	dummyConfig := Config{&configImpl{
		environ: &Environment{},
	}}
	hostTag := dummyConfig.HostPrebuiltTag()

	// Create fake cipd binary directory
	cipdBinDir := filepath.Join("prebuilts/cipd", hostTag)
	err = os.MkdirAll(cipdBinDir, 0755)
	if err != nil {
		t.Fatal(err)
	}

	// Create a fake cipd binary that exits immediately (which causes EOF on stdout)
	fakeCipdPath := filepath.Join(cipdBinDir, "cipd")
	err = os.WriteFile(fakeCipdPath, []byte("#!/bin/bash\nexit 1\n"), 0755)
	if err != nil {
		t.Fatal(err)
	}

	// Setup config
	env := &Environment{}
	env.Set("OUT_DIR", "out")
	config := Config{&configImpl{
		environ:        env,
		cipdAuthConfig: CIPD_AUTH_SKIP,
	}}

	// Ensure out directory exists
	err = os.MkdirAll(config.SoongOutDir(), 0755)
	if err != nil {
		t.Fatal(err)
	}

	socketPath := filepath.Join(config.SoongOutDir(), "cipd_proxy.sock")

	// Setup context with mock status
	stat := &status.Status{}
	mockOutput := &mockStatusOutput{}
	stat.AddOutput(mockOutput)

	ctx := Context{&ContextImpl{
		Context: context.Background(),
		Logger:  logger.New(io.Discard),
		Writer:  io.Discard,
		Status:  stat,
	}}

	expectedErr := "malformed output"

	d := startCIPDProxyServer(ctx, config)
	runningErr := d.ensureRunning(config)
	if runningErr == nil {
		t.Errorf("Expected start error but it succeeded")
	} else if !strings.Contains(runningErr.Error(), expectedErr) {
		t.Errorf("got %q, want %q to be contained in error", runningErr.Error(), expectedErr)
	}

	<-d.stop()

	// Check if the socket was cleaned up
	if _, err := os.Stat(socketPath); err == nil {
		t.Errorf("Socket file %s was NOT cleaned up after failure", socketPath)
	} else if !os.IsNotExist(err) {
		t.Errorf("Error checking socket file: %v", err)
	}
}

func TestCIPDAuthConfigParsing(t *testing.T) {
	tests := []struct {
		name                string
		cipdAuthEnvVal      string
		helperSet           bool
		expectedConfig      CipdAuthConfigType
		expectedHelperUnset bool
	}{
		{
			name:           "unset_defaults_to_skip",
			expectedConfig: CIPD_AUTH_SKIP,
		},
		{
			name:           "empty_defaults_to_skip",
			cipdAuthEnvVal: "$empty",
			expectedConfig: CIPD_AUTH_SKIP,
		},
		{
			name:           "skip",
			cipdAuthEnvVal: "skip",
			expectedConfig: CIPD_AUTH_SKIP,
		},
		{
			name:           "check",
			cipdAuthEnvVal: "check",
			expectedConfig: CIPD_AUTH_CHECK,
		},
		{
			name:           "require",
			cipdAuthEnvVal: "require",
			expectedConfig: CIPD_AUTH_REQUIRE,
		},
		{
			name:                "disable_unsets_credential_helper",
			cipdAuthEnvVal:      "disable",
			helperSet:           true,
			expectedConfig:      CIPD_AUTH_DISABLE,
			expectedHelperUnset: true,
		},
		{
			name:           "invalid_defaults_to_skip",
			cipdAuthEnvVal: "invalid_value",
			expectedConfig: CIPD_AUTH_SKIP,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := &Environment{}
			if tt.helperSet {
				env.Set("LUCI_AUTH_CREDENTIAL_HELPER", "some_helper")
			}
			if tt.cipdAuthEnvVal != "" {
				toSet := tt.cipdAuthEnvVal
				if toSet == "$empty" {
					toSet = ""
				}
				env.Set(CipdAuthConfigEnvVar, toSet)
			}

			ret := &configImpl{environ: env}
			ctx := Context{&ContextImpl{
				Context: context.Background(),
				Logger:  logger.New(io.Discard),
				Writer:  io.Discard,
				Status:  &status.Status{},
			}}

			ret.cipdAuthConfig = CIPD_AUTH_SKIP
			if value, ok := ret.environ.Get(CipdAuthConfigEnvVar); ok && value != "" {
				switch value {
				case "skip", "check", "require", "disable":
					ret.cipdAuthConfig = CipdAuthConfigType(value)
				default:
					ctx.Verbosef("%s: ignoring unknown value %q", CipdAuthConfigEnvVar, value)
				}
			}
			if ret.cipdAuthConfig == CIPD_AUTH_DISABLE {
				ret.environ.Unset("LUCI_AUTH_CREDENTIAL_HELPER")
			}

			if ret.cipdAuthConfig != tt.expectedConfig {
				t.Errorf("got cipdAuthConfig %q, want %q", ret.cipdAuthConfig, tt.expectedConfig)
			}

			if tt.expectedHelperUnset {
				if val, ok := ret.environ.Get("LUCI_AUTH_CREDENTIAL_HELPER"); ok {
					t.Errorf("expected LUCI_AUTH_CREDENTIAL_HELPER to be unset, but got %q", val)
				}
			}
		})
	}
}

const mockCIPDProxyScript = `#!/bin/bash
if [ -n "$LOG_FILE" ]; then
  echo "$*" >> "$LOG_FILE"
fi

cmd="$1"
shift

case "$cmd" in
  acl-check)
    if [ -n "$MOCK_ACL_CHECK_EXIT_CODE" ]; then
      exit "$MOCK_ACL_CHECK_EXIT_CODE"
    fi
    exit 0
    ;;
  auth-info)
    echo "mock auth-info"
    exit 0
    ;;
  proxy)
    sock=""
    while [ "$#" -gt 0 ]; do
      if [ "$1" = "-unix-socket" ]; then
        sock="$2"
        shift 2
      else
        shift
      fi
    done
    echo "CIPD_PROXY_URL=unix://$sock"
    exec >&- # Close STDOUT
    exec sleep 100
    ;;
  *)
    exit 1
    ;;
esac
`

func setupCIPDTestEnv(t *testing.T, cipdScript string) (Context, Config, string, func()) {
	t.Helper()

	tmpDir, err := os.MkdirTemp("", "cipd_test")
	if err != nil {
		t.Fatal(err)
	}

	curDir, err := os.Getwd()
	if err != nil {
		os.RemoveAll(tmpDir)
		t.Fatal(err)
	}

	if err := os.Chdir(tmpDir); err != nil {
		os.RemoveAll(tmpDir)
		t.Fatal(err)
	}

	err = os.MkdirAll("build/soong", 0755)
	if err != nil {
		os.Chdir(curDir)
		os.RemoveAll(tmpDir)
		t.Fatal(err)
	}
	err = os.WriteFile("build/soong/root.bp", []byte{}, 0644)
	if err != nil {
		os.Chdir(curDir)
		os.RemoveAll(tmpDir)
		t.Fatal(err)
	}

	dummyConfig := Config{&configImpl{
		environ: &Environment{},
	}}
	hostTag := dummyConfig.HostPrebuiltTag()

	cipdBinDir := filepath.Join("prebuilts/cipd", hostTag)
	err = os.MkdirAll(cipdBinDir, 0755)
	if err != nil {
		os.Chdir(curDir)
		os.RemoveAll(tmpDir)
		t.Fatal(err)
	}

	fakeCipdPath := filepath.Join(cipdBinDir, "cipd")
	err = os.WriteFile(fakeCipdPath, []byte(cipdScript), 0755)
	if err != nil {
		os.Chdir(curDir)
		os.RemoveAll(tmpDir)
		t.Fatal(err)
	}

	env := &Environment{}
	env.Set("OUT_DIR", "out")
	config := Config{&configImpl{
		environ: env,
	}}

	err = os.MkdirAll(config.SoongOutDir(), 0755)
	if err != nil {
		os.Chdir(curDir)
		os.RemoveAll(tmpDir)
		t.Fatal(err)
	}

	stat := &status.Status{}
	mockOutput := &mockStatusOutput{}
	stat.AddOutput(mockOutput)

	ctx := Context{&ContextImpl{
		Context: context.Background(),
		Logger:  logger.New(io.Discard),
		Writer:  io.Discard,
		Status:  stat,
	}}

	cleanup := func() {
		os.Chdir(curDir)
		os.RemoveAll(tmpDir)
	}

	return ctx, config, tmpDir, cleanup
}

func TestStartCIPDProxyServer_AuthConfigExecution(t *testing.T) {
	tests := []struct {
		name               string
		authConfig         CipdAuthConfigType
		aclCheckExitCode   int
		wantFatal          bool
		fatalErrContains   string
		wantAclCheck       bool
		wantAuthInfo       bool
		wantADCFlagInProxy bool
	}{
		{
			name:               "skip_mode",
			authConfig:         CIPD_AUTH_SKIP,
			wantAclCheck:       false,
			wantADCFlagInProxy: true,
		},
		{
			name:               "disable_mode",
			authConfig:         CIPD_AUTH_DISABLE,
			wantAclCheck:       false,
			wantADCFlagInProxy: false,
		},
		{
			name:               "check_mode_success",
			authConfig:         CIPD_AUTH_CHECK,
			wantAclCheck:       true,
			wantAuthInfo:       false,
			wantADCFlagInProxy: true,
		},
		{
			name:               "check_mode_failure_non_blocking",
			authConfig:         CIPD_AUTH_CHECK,
			aclCheckExitCode:   2,
			wantAclCheck:       true,
			wantAuthInfo:       true,
			wantADCFlagInProxy: true,
		},
		{
			name:               "require_mode_success",
			authConfig:         CIPD_AUTH_REQUIRE,
			wantAclCheck:       true,
			wantAuthInfo:       false,
			wantADCFlagInProxy: true,
		},
		{
			name:             "require_mode_failure_fatal",
			authConfig:       CIPD_AUTH_REQUIRE,
			aclCheckExitCode: 2,
			wantFatal:        true,
			fatalErrContains: "auth check was required",
			wantAclCheck:     true,
			wantAuthInfo:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, config, tmpDir, cleanup := setupCIPDTestEnv(t, mockCIPDProxyScript)
			defer cleanup()

			logFile := filepath.Join(tmpDir, "calls.log")
			config.environ.Set("LOG_FILE", logFile)
			config.environ.Set("MOCK_ACL_CHECK_EXIT_CODE", fmt.Sprint(tt.aclCheckExitCode))
			config.cipdAuthConfig = tt.authConfig

			d := startCIPDProxyServer(ctx, config)
			defer func() { <-d.stop() }()

			runningErr := d.ensureRunning(config)
			if tt.wantFatal {
				if runningErr == nil {
					t.Errorf("expected start error but startCIPDProxyServer succeeded")
				} else if !strings.Contains(runningErr.Error(), tt.fatalErrContains) {
					t.Errorf("got error %q, want error containing %q", runningErr.Error(), tt.fatalErrContains)
				}
				return
			}
			if runningErr != nil {
				t.Fatalf("unexpected start error: %v", runningErr)
			}

			logBytes, err := os.ReadFile(logFile)
			if err != nil {
				t.Fatalf("failed to read log file: %v", err)
			}
			logContent := string(logBytes)

			hasAclCheck := strings.Contains(logContent, "acl-check")
			if hasAclCheck != tt.wantAclCheck {
				t.Errorf("acl-check present: %v, want: %v (log: %q)", hasAclCheck, tt.wantAclCheck, logContent)
			}

			hasAuthInfo := strings.Contains(logContent, "auth-info")
			if hasAuthInfo != tt.wantAuthInfo {
				t.Errorf("auth-info present: %v, want: %v (log: %q)", hasAuthInfo, tt.wantAuthInfo, logContent)
			}

			lines := strings.Split(strings.TrimSpace(logContent), "\n")
			lastLine := lines[len(lines)-1]
			hasADCFlag := strings.Contains(lastLine, "-application-default-credentials=allow")
			if hasADCFlag != tt.wantADCFlagInProxy {
				t.Errorf("proxy call %q has ADC flag: %v, want: %v", lastLine, hasADCFlag, tt.wantADCFlagInProxy)
			}
		})
	}
}

const mockCIPDAuthScript = `#!/bin/bash
if [ -n "$LOG_FILE" ]; then
  echo "$*" >> "$LOG_FILE"
fi

cmd="$1"
shift

case "$cmd" in
  acl-check)
    if [ -n "$MOCK_ACL_CHECK_OUTPUT" ]; then
      printf "%s\n" "$MOCK_ACL_CHECK_OUTPUT"
    fi
    if [ -n "$MOCK_ACL_CHECK_EXIT_CODE" ]; then
      exit "$MOCK_ACL_CHECK_EXIT_CODE"
    fi
    exit 0
    ;;
  auth-info)
    if [ -n "$MOCK_AUTH_INFO_OUTPUT" ]; then
      printf "%s\n" "$MOCK_AUTH_INFO_OUTPUT"
    else
      echo "mock auth-info"
    fi
    exit 0
    ;;
  proxy)
    sock=""
    while [ "$#" -gt 0 ]; do
      if [ "$1" = "-unix-socket" ]; then
        sock="$2"
        shift 2
      else
        shift
      fi
    done
    echo "CIPD_PROXY_URL=unix://$sock"
    exec >&- # Close STDOUT
    exec sleep 100
    ;;
  *)
    exit 1
    ;;
esac
`

const mockAuthInfoLoggedOut = `Using UserCredentialsMethod (selected automatically)

Not logged in.`

const mockAuthInfoCredHelper = `Using CredentialHelperMethod (selected automatically)
  with credential helper (via $LUCI_AUTH_CREDENTIAL_HELPER): "/usr/bin/sso-cred-helper"

Logged in as testuser@google.com.

OAuth token details:
  Client ID: 1234567890-democlient.apps.googleusercontent.com
  Scopes:
    email
    https://www.googleapis.com/auth/userinfo.email`

const mockAuthInfoADC = `Using GoogleADCMethod (selected automatically)

Logged in as testuser@google.com.

OAuth token details:
  Client ID: 1234567890-democlient.apps.googleusercontent.com
  Scopes:
    email
    https://www.googleapis.com/auth/cloud-platform
    https://www.googleapis.com/auth/sqlservice.login
    https://www.googleapis.com/auth/userinfo.email
    openid`

func TestStartCIPDProxyServer_AuthCheckingBehaviors(t *testing.T) {
	tests := []struct {
		name             string
		authConfig       CipdAuthConfigType
		aclCheckExitCode int
		aclCheckOutput   string
		authInfoOutput   string
		wantLogs         []string
		disallowLogs     []string
		wantFatal        bool
		fatalErrContains string
	}{
		{
			name:             "logged_out_check_mode_exit_2",
			authConfig:       CIPD_AUTH_CHECK,
			aclCheckExitCode: 2,
			aclCheckOutput:   "The caller doesn't have following role(s): READER",
			authInfoOutput:   mockAuthInfoLoggedOut,
			wantLogs: []string{
				">> The caller doesn't have following role(s): READER",
				">> Using UserCredentialsMethod (selected automatically)",
				">> Not logged in.",
				"Otherwise run:",
				"gcloud auth application-default login --disable-quota-project",
				fmt.Sprintf("To skip this check entirely, set $%s=%s", CipdAuthConfigEnvVar, CIPD_AUTH_SKIP),
			},
			disallowLogs: []string{
				"Unknown error:",
			},
		},
		{
			name:             "cred_helper_check_mode_exit_2",
			authConfig:       CIPD_AUTH_CHECK,
			aclCheckExitCode: 2,
			aclCheckOutput:   "The caller doesn't have following role(s): READER",
			authInfoOutput:   mockAuthInfoCredHelper,
			wantLogs: []string{
				">> The caller doesn't have following role(s): READER",
				">> Using CredentialHelperMethod (selected automatically)",
				">> Logged in as testuser@google.com.",
				"For Googlers see go/android-cipd-auth.",
				fmt.Sprintf("To skip this check entirely, set $%s=%s", CipdAuthConfigEnvVar, CIPD_AUTH_SKIP),
			},
			disallowLogs: []string{
				"Unknown error:",
			},
		},
		{
			name:             "adc_require_mode_exit_2",
			authConfig:       CIPD_AUTH_REQUIRE,
			aclCheckExitCode: 2,
			aclCheckOutput:   "The caller doesn't have following role(s): READER",
			authInfoOutput:   mockAuthInfoADC,
			wantLogs: []string{
				">> The caller doesn't have following role(s): READER",
				">> Using GoogleADCMethod (selected automatically)",
				">> Logged in as testuser@google.com.",
				fmt.Sprintf("To make this check non-blocking, set $%s=%s", CipdAuthConfigEnvVar, CIPD_AUTH_CHECK),
			},
			wantFatal:        true,
			fatalErrContains: "CIPD auth check was required.",
		},
		{
			name:             "unexpected_exit_code_reports_unknown_error",
			authConfig:       CIPD_AUTH_CHECK,
			aclCheckExitCode: 1,
			authInfoOutput:   mockAuthInfoLoggedOut,
			wantLogs: []string{
				"Unknown error:",
				">> Not logged in.",
			},
		},
		{
			name:             "acl_check_success_no_auth_info",
			authConfig:       CIPD_AUTH_CHECK,
			aclCheckExitCode: 0,
			aclCheckOutput:   "The caller has all requested role(s): READER",
			authInfoOutput:   mockAuthInfoCredHelper,
			wantLogs:         []string{
				// In the happy path we want no logs, just a status line.
			},
			disallowLogs: []string{
				"cipd acl-check",
				">> The caller has all requested role(s): READER",
				"Using CredentialHelperMethod",
				"If you are using `gcloud` for auth",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, config, _, cleanup := setupCIPDTestEnv(t, mockCIPDAuthScript)
			defer cleanup()

			var logBuf bytes.Buffer
			ctx.Logger = logger.New(&logBuf)

			config.environ.Set("MOCK_ACL_CHECK_EXIT_CODE", fmt.Sprint(tt.aclCheckExitCode))
			if tt.aclCheckOutput != "" {
				config.environ.Set("MOCK_ACL_CHECK_OUTPUT", tt.aclCheckOutput)
			}
			if tt.authInfoOutput != "" {
				config.environ.Set("MOCK_AUTH_INFO_OUTPUT", tt.authInfoOutput)
			}
			config.cipdAuthConfig = tt.authConfig

			d := startCIPDProxyServer(ctx, config)
			defer func() { <-d.stop() }()

			runningErr := d.ensureRunning(config)
			if tt.wantFatal {
				if runningErr == nil {
					t.Errorf("expected start error but startCIPDProxyServer succeeded")
				} else if !strings.Contains(runningErr.Error(), tt.fatalErrContains) {
					t.Errorf("got fatal error %q, want containing %q", runningErr.Error(), tt.fatalErrContains)
				}
				checkLogs(t, logBuf.String(), tt.wantLogs, tt.disallowLogs)
				return
			}
			if runningErr != nil {
				t.Fatalf("unexpected start error: %v", runningErr)
			}

			checkLogs(t, logBuf.String(), tt.wantLogs, tt.disallowLogs)
		})
	}
}

func checkLogs(t *testing.T, logContent string, wantLogs, disallowLogs []string) {
	t.Helper()
	for _, want := range wantLogs {
		if !strings.Contains(logContent, want) {
			t.Errorf("expected log to contain %q, but did not. Full log:\n%s", want, logContent)
		}
	}
	for _, disallow := range disallowLogs {
		if strings.Contains(logContent, disallow) {
			t.Errorf("expected log NOT to contain %q, but found it. Full log:\n%s", disallow, logContent)
		}
	}
}
