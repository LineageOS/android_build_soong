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

package bonsai

import (
	"path/filepath"
	"strings"
)

type fileInfo struct {
	Path string `json:"path"`
}

type revision struct {
	PatchSet int `json:"patchSet"`
	Commit   struct {
		CommitMessage string `json:"commitMessage"`
	} `json:"commit"`
	FileInfos []fileInfo `json:"fileInfos"`
}

type change struct {
	ProjectPath string     `json:"projectPath"`
	Project     string     `json:"project"`
	Revisions   []revision `json:"revisions"`
}

type changeInfo struct {
	Changes []change `json:"changes"`
}

func (c *change) latestRevision() *revision {
	var latest *revision
	maxPS := -1
	for i := range c.Revisions {
		if c.Revisions[i].PatchSet >= maxPS {
			maxPS = c.Revisions[i].PatchSet
			latest = &c.Revisions[i]
		}
	}
	return latest
}

type pruningDirective int

const (
	pruningUnset pruningDirective = iota
	pruningDisabled
	pruningEnabled
)

func getPruningDirectiveFromChangeInfo(ci *changeInfo) pruningDirective {
	directive := pruningUnset
	for _, ch := range ci.Changes {
		rev := ch.latestRevision()
		if rev == nil {
			continue
		}
		for _, line := range strings.Split(rev.Commit.CommitMessage, "\n") {
			if k, v, found := strings.Cut(strings.TrimSpace(line), "="); found {
				if strings.TrimSpace(k) == "TEST_SUITE_PRUNING" {
					switch strings.TrimSpace(v) {
					case "false":
						return pruningDisabled
					case "true":
						directive = pruningEnabled
					}
				}
			}
		}
	}
	return directive
}

func extractChangedFiles(ci *changeInfo) []string {
	var changedFiles []string
	for _, ch := range ci.Changes {
		proj := ch.ProjectPath
		if proj == "" {
			proj = strings.TrimPrefix(ch.Project, "platform/")
		}
		rev := ch.latestRevision()
		if rev == nil {
			continue
		}
		for _, fi := range rev.FileInfos {
			if fi.Path != "" {
				changedFiles = append(changedFiles, filepath.Join(proj, fi.Path))
			}
		}
	}
	return changedFiles
}
