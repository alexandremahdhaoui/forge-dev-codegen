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

package vectorcase

import (
	"regexp"
	"slices"
	"strings"
)

const StageCommand = "sh"

var targetOfAStage = regexp.MustCompile(` --target-dir ([A-Za-z0-9._/-]+) `)

func StageArguments(manifest, target string) []string {
	build := []string{"umask 022 && cargo build"}
	if manifest != "" {
		build = append(build, "--manifest-path", manifest)
	}

	build = append(build, "--target-dir", target, "--bins --example cases")

	sandbox := []string{
		"exec bwrap --unshare-all --die-with-parent --new-session --clearenv",
		"--ro-bind / / --dev /dev --proc /proc",
		"--tmpfs /home --tmpfs /root --tmpfs /mnt --tmpfs /run --tmpfs /tmp",
		"--ro-bind", target + "/debug", "/tmp/target",
		"--remount-ro /home --remount-ro /root --remount-ro /mnt --remount-ro /run --remount-ro /dev",
		"--chdir /tmp /tmp/target/examples/cases",
	}

	return []string{"-c", strings.Join(build, " ") + " && " + strings.Join(sandbox, " ")}
}

func IsStage(command string, arguments []string) bool {
	if command != StageCommand || len(arguments) != 2 {
		return false
	}

	target := targetOfAStage.FindStringSubmatch(arguments[1])

	return target != nil && slices.Equal(arguments, StageArguments("", target[1]))
}
