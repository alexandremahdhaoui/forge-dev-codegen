// Copyright 2024 Alexandre Mahdhaoui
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

package cargotest

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const gate = `#!/bin/bash
[ -n "$CARGO_HOLDS_A_JOB" ] && exec 'CARGO' "$@"
exec 3<> 'JOBS'
until IFS= read -r -t 5 -N 1 token <&3; do kill -0 $PPID 2> /dev/null || exit 1; done
exec 4> >(exec > /dev/null 2>&1; cat; printf %s "$token" >&3)
exec 3>&-
export CARGO_HOLDS_A_JOB=1
exec 'CARGO' "$@"
`

func writeGate(directory, cargo string) (string, error) {
	bin := filepath.Join(directory, "bin")
	file := filepath.Join(bin, "cargo")
	script := strings.NewReplacer("CARGO'", cargo+"'", "JOBS'", filepath.Join(directory, "jobs")+"'").Replace(gate)

	written, err := os.ReadFile(file)
	if err == nil && string(written) == script {
		return bin, nil
	}

	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}

	if err := os.MkdirAll(bin, 0o755); err != nil {
		return "", err
	}

	unfinished, err := os.CreateTemp(bin, "unfinished-")
	if err != nil {
		return "", err
	}

	_, err = unfinished.WriteString(script)

	return bin, errors.Join(err, unfinished.Chmod(0o755), unfinished.Close(), os.Rename(unfinished.Name(), file))
}
