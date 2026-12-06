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
	"fmt"
	"sort"
	"strings"
)

const (
	// Length-adaptive thresholds for typo suggestion edit distance
	maxTypoDistanceDefault = 3
	maxTypoDistanceMedium  = 2
	maxTypoDistanceShort   = 1

	// Target string length limits for adaptive thresholds
	mediumTypoLengthLimit = 6
	shortTypoLengthLimit  = 4
)

// levenshteinDistance calculates the edit distance between two strings.
// It is space-optimized to use O(N) extra memory.
// Uses pre-allocated prevBuf and currBuf slices to avoid allocation overhead.
func levenshteinDistance(s, t string, prevBuf, currBuf *[]int) int {
	if len(s) < len(t) {
		s, t = t, s
	}
	if len(t) == 0 {
		return len(s)
	}

	requiredLen := len(t) + 1
	if cap(*prevBuf) < requiredLen {
		*prevBuf = make([]int, requiredLen)
	} else {
		*prevBuf = (*prevBuf)[:requiredLen]
	}
	if cap(*currBuf) < requiredLen {
		*currBuf = make([]int, requiredLen)
	} else {
		*currBuf = (*currBuf)[:requiredLen]
	}

	for j := range *prevBuf {
		(*prevBuf)[j] = j
	}

	for i := 1; i <= len(s); i++ {
		(*currBuf)[0] = i
		for j := 1; j <= len(t); j++ {
			cost := 0
			if s[i-1] != t[j-1] {
				cost = 1
			}
			(*currBuf)[j] = min(
				(*prevBuf)[j]+1,      // deletion
				(*currBuf)[j-1]+1,    // insertion
				(*prevBuf)[j-1]+cost, // substitution
			)
		}
		copy(*prevBuf, *currBuf)
	}

	return (*prevBuf)[len(t)]
}

// findClosestTestModules iterates through valid test modules and returns
// up to 3 test module suggestions matching a length-adaptive similarity threshold.
func findClosestTestModules(target string, modules map[string][]string) []string {
	type candidate struct {
		name string
		dist int
	}
	var candidates []candidate

	threshold := maxTypoDistanceDefault
	if len(target) < mediumTypoLengthLimit {
		threshold = maxTypoDistanceMedium
	}
	if len(target) < shortTypoLengthLimit {
		threshold = maxTypoDistanceShort
	}

	var prevBuf, currBuf []int
	for moduleName := range modules {
		dist := levenshteinDistance(target, moduleName, &prevBuf, &currBuf)
		if dist <= threshold {
			candidates = append(candidates, candidate{name: moduleName, dist: dist})
		}
	}

	// Sort candidates by distance (closest first), then alphabetically
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].dist != candidates[j].dist {
			return candidates[i].dist < candidates[j].dist
		}
		return candidates[i].name < candidates[j].name
	})

	var sortedSuggestions []string
	for _, c := range candidates {
		sortedSuggestions = append(sortedSuggestions, c.name)
	}

	if len(sortedSuggestions) > 3 {
		sortedSuggestions = sortedSuggestions[:3]
	}

	return sortedSuggestions
}

// formatSuggestions converts a candidate list into a natural English recommendation.
func formatSuggestions(suggestions []string) string {
	var quoted []string
	for _, s := range suggestions {
		quoted = append(quoted, fmt.Sprintf("%q", s))
	}
	if len(quoted) == 1 {
		return quoted[0]
	}
	if len(quoted) == 2 {
		return quoted[0] + " or " + quoted[1]
	}
	return strings.Join(quoted[:len(quoted)-1], ", ") + ", or " + quoted[len(quoted)-1]
}
