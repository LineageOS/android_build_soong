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

import "android/soong/ui/metrics"

type daemon struct {
	// an identifying name for this daemon.
	name string

	// ensureRunning blocks until the daemon is started, and adjusts the Config with any
	// necessary connection info for contacting the daemon, or returns an error
	// if it failed to start.
	ensureRunning func(Config) error

	// stop can be called to shut down any associated processes/resources.
	//
	// This returns a channel for the final error from shutting down the proxy
	// (if any).
	stop func() <-chan error
}

// daemonSlice is a collection of daemons.
type daemonSlice []*daemon

// add adds the non-nil daemon to the slice.
func (s *daemonSlice) add(d *daemon) {
	if d != nil {
		*s = append(*s, d)
	}
}

// ensureRunning makes sure that all daemons are started and ready for use.
//
// If any are not, this will report the error and call `ctx.Fatal`.
//
// If all of them are ready, then after this function exits successfully,
// `config` will be updated with any connection information/configuration
// necessary for all the daemons in the slice.
func (s daemonSlice) ensureRunning(ctx Context, config Config) {
	e := ctx.BeginTrace(metrics.RunSetupTool, "daemonSliceEnsureRunning")
	defer e.End()

	var failures []string
	for _, daemon := range s {
		if err := daemon.ensureRunning(config); err != nil {
			failures = append(failures, daemon.name)
			ctx.Printf("%s: FAILED:\n%s", daemon.name, err)
		}
	}
	if len(failures) > 0 {
		ctx.Fatalf("daemons failed to start: %q", failures)
	}
}

// stopAll makes sure that all of the daemons are killed and no longer
// alive.
//
// This will report any errors encountered while killing them.
func (s daemonSlice) stopAll(ctx Context) {
	e := ctx.BeginTrace(metrics.RunShutdownTool, "daemonSliceStopAll")
	defer e.End()

	stoppedChannels := make([]<-chan error, len(s))
	for i, daemon := range s {
		ctx.Verbosef("%s: stopping", daemon.name)
		stoppedChannels[i] = daemon.stop()
	}
	for i, daemon := range s {
		if err := <-stoppedChannels[i]; err != nil {
			ctx.Printf("%s: FAILED:\n%s", daemon.name, err)
		}
	}
}
