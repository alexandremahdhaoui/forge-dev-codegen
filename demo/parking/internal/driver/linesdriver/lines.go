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

package linesdriver

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"example.org/parking/internal/types/parkingtypes"
)

func Read(in io.Reader, sensor chan<- parkingtypes.Reading, closure chan<- parkingtypes.Closure) error {
	scanner := bufio.NewScanner(in)

	for scanner.Scan() {
		words := strings.Fields(scanner.Text())

		switch {
		case len(words) == 3 && (words[2] == "taken" || words[2] == "free"):
			sensor <- parkingtypes.Reading{Level: words[0], Place: words[1], Taken: words[2] == "taken"}
		case len(words) == 2 && (words[1] == "closed" || words[1] == "open"):
			closure <- parkingtypes.Closure{Level: words[0], Closed: words[1] == "closed"}
		default:
			return fmt.Errorf("reading %q: write for example: north 12 taken, or: north closed", scanner.Text())
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("reading the lines: %w", err)
	}

	return nil
}
