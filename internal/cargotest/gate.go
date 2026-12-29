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
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	placeOfTheGates     = "build/cargo-jobs/bin"
	wrapperOfTheUser    = "RUSTC_WRAPPER_OF_THE_USER"
	librariesOfTheCrate = "libraries-of-the-crate"
)

const rustcWithoutThePlace = `#!/bin/bash
[ -n "$RUSTC_WRAPPER_OF_THE_USER" ] && set -- "$RUSTC_WRAPPER_OF_THE_USER" "$@"
if [ -z "$CARGO_PRIMARY_PACKAGE" ] && [ -n "$OUT_DIR" ]; then
    exec "$@" --remap-path-prefix "${OUT_DIR%/build/*}=/build"
fi
if [ -n "$CARGO_PRIMARY_PACKAGE" ]; then
    before= area=
    for word in "$@"; do
        [ "$before" = --out-dir ] && area=$word
        before=$word
    done
    [ -n "$area" ] && printf '%s\n' "$@" | grep -oE '[^/=]+-[0-9a-f]{16}\.(rlib|rmeta|so)$' >> "$(sed -E 's#/(deps|examples|build/[^/]+(/[0-9a-f]{16}/out)?)$##' <<< "$area")/` + librariesOfTheCrate + `"
fi
exec "$@"
`

func wrapRustc(wrapper string) error {
	if found := os.Getenv("RUSTC_WRAPPER"); found != "" && filepath.Base(found) != filepath.Base(wrapper) {
		if err := os.Setenv(wrapperOfTheUser, found); err != nil {
			return err
		}
	}

	return errors.Join(writeProgram(wrapper, rustcWithoutThePlace), os.Setenv("RUSTC_WRAPPER", wrapper))
}

const gate = `#!/bin/bash
[ -n "$TEST_HOLDS_A_JOB" ] && exec 'PROGRAM' "$@"
exec 3<> 'JOBS/jobs' 5>> 'JOBS/jobs.running'
while :; do
    read -r before < 'JOBS/jobs.token'
    IFS= read -r -t 5 -N 1 token <&3 || { kill -0 $PPID 2> /dev/null || exit 1; continue; }
    flock -s 5
    read -r now < 'JOBS/jobs.token'
    [ "$token" = "$now" ] && break
    [ "$token$before" = "+$now" ] && break
    flock -u 5
done
end() {
    local children=$(pgrep -P "$1")
    kill -KILL "$1"
    for child in $children; do [ "$child" = "$BASHPID" ] || end "$child"; done
}
exec 4> >(
    exec > /dev/null 2>&1 4>&-
    while read -r -t 2 || [ $? -gt 128 ]; do kill -0 $PPID || end $$; done
    printf %s "$token" >&3
)
exec 3>&-
export TEST_HOLDS_A_JOB=1
exec 'PROGRAM' "$@"
`

func realProgram(name string) (string, error) {
	isGated := false

	for _, directory := range filepath.SplitList(os.Getenv("PATH")) {
		program := filepath.Join(directory, name)
		if _, err := exec.LookPath(program); err != nil || !filepath.IsAbs(program) {
			continue
		}

		if !strings.HasSuffix(filepath.ToSlash(program), "/"+placeOfTheGates+"/"+name) {
			return program, nil
		}

		isGated = true
	}

	if isGated {
		return "", fmt.Errorf("finding %s: PATH holds only a program of a test stage, which starts another %s, add the directory of the real %s to PATH", name, name, name)
	}

	return "", fmt.Errorf("finding %s: %w", name, exec.ErrNotFound)
}

func gateBefore(program, directory string) string {
	return strings.NewReplacer("'PROGRAM'", "'"+program+"'", "'JOBS/", "'"+directory+"/").Replace(gate)
}

func writeProgram(file, script string) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()

	written, err := os.ReadFile(file)
	if err == nil && string(written) == script {
		return nil
	}

	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}

	unfinished, err := os.CreateTemp(filepath.Dir(file), "unfinished-")
	if err != nil {
		return err
	}

	_, err = unfinished.WriteString(script)

	return errors.Join(err, unfinished.Chmod(0o755), unfinished.Close(), os.Rename(unfinished.Name(), file))
}
