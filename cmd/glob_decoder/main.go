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
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"

	"github.com/google/blueprint/pathtools"
)

func main() {
	flags := flag.NewFlagSet("flags", flag.ExitOnError)
	flags.Usage = func() {
		fmt.Fprintf(flags.Output(), "Usage: %s [flags] <glob-file>\n", os.Args[0])
		flags.PrintDefaults()
	}

	asJson := flags.Bool("json", false, "Output results as JSON")

	if err := flags.Parse(os.Args[1:]); err != nil {
		log.Fatalf("failed to parse arguments: %s", err)
	}

	if flags.NArg() != 1 {
		flags.Usage()
		os.Exit(1)
	}

	filename := flags.Arg(0)
	file, err := os.Open(filename)
	if err != nil {
		log.Fatalf("failed to open glob file %s: %s", filename, err)
	}
	defer file.Close()

	if err := decodeGlobFile(file, os.Stdout, *asJson); err != nil {
		log.Fatal(err)
	}
}

func decodeGlobFile(r io.Reader, w io.Writer, asJson bool) error {
	decoder, err := pathtools.NewGlobFileDecoder(bufio.NewReader(r))
	if err != nil {
		return fmt.Errorf("failed to create glob file decoder: %w", err)
	}

	iter, errFunc := decoder.Iter()
	first := true
	if asJson {
		fmt.Fprint(w, "[")
	}

	for glob := range iter {
		if asJson {
			data, err := json.MarshalIndent(glob, "", "  ")
			if err != nil {
				return fmt.Errorf("failed to marshal glob result to JSON: %w", err)
			}
			if !first {
				fmt.Fprint(w, ",")
			}
			fmt.Fprintln(w)
			fmt.Fprint(w, string(data))
		} else {
			if !first {
				fmt.Fprintln(w)
			}
			fmt.Fprintf(w, "Pattern: %s\n", glob.Args.Pattern)
			if len(glob.Args.Excludes) > 0 {
				fmt.Fprintf(w, "Excludes: %v\n", glob.Args.Excludes)
			}
			followStr := "DontFollowSymlinks"
			if glob.Args.Follow {
				followStr = "FollowSymlinks"
			}
			fmt.Fprintf(w, "Follow: %s\n", followStr)
			fmt.Fprintf(w, "FilterDanglingSymlinks: %t\n", glob.Args.FilterDanglingSymlinks)
			fmt.Fprintf(w, "ExpandBraces: %t\n", glob.Args.ExpandBraces)
			if len(glob.Matches) > 0 {
				fmt.Fprintln(w, "Matches:")
				for _, m := range glob.Matches {
					fmt.Fprintf(w, "  %s\n", m)
				}
			}
			if len(glob.Deps) > 0 {
				fmt.Fprintln(w, "Deps:")
				for _, d := range glob.Deps {
					fmt.Fprintf(w, "  %s\n", d)
				}
			}
		}
		first = false
	}

	if asJson {
		if !first {
			fmt.Fprintln(w)
		}
		fmt.Fprintln(w, "]")
	}

	if err := errFunc(); err != nil {
		return fmt.Errorf("failed to decode glob file: %w", err)
	}
	return nil
}
