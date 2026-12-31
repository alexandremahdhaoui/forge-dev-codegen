// Copyright 2026 Alexandre Mahdhaoui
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

package repeats

import (
	_ "embed"
	"fmt"
	"strings"
)

var millisecondsBetweenReads = []int{100, 200}

func written(pause string) []string {
	pauses := make([]string, 0, len(millisecondsBetweenReads))
	for _, milliseconds := range millisecondsBetweenReads {
		pauses = append(pauses, fmt.Sprintf(pause, milliseconds))
	}

	return pauses
}

func DelaysOfARead() []string { return written("%dms") }

func PausesInGo() string {
	return "[]time.Duration{" + strings.Join(written("%d * time.Millisecond"), ", ") + "}"
}

func pausesOfARead() string {
	return fmt.Sprintf("const PAUSES_OF_A_READ: [std::time::Duration; %d] =\n    [%s];\n\n",
		len(millisecondsBetweenReads), strings.Join(written("std::time::Duration::from_millis(%d)"), ", "))
}

//go:embed repeated.rs
var repeated string

//go:embed within.rs
var within string

func Rust(aCallOnlyReads bool) string {
	if aCallOnlyReads {
		return pausesOfARead() + repeated + "\n" + within
	}

	return repeated + "\n" + within
}

func PausesOf(callOnlyReads bool) string {
	if callOnlyReads {
		return "&PAUSES_OF_A_READ"
	}

	return "&[]"
}
