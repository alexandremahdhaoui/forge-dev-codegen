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

package collectortest

import (
	"path/filepath"
	"runtime"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/downloads"
)

const addressOfReleases = "https://github.com/open-telemetry/opentelemetry-collector-releases/releases/download/v0.167.0/otelcol-contrib_0.167.0_"

var releases = map[string]struct{ name, checksum string }{
	"linux/amd64": {"linux_amd64.tar.gz", "d18d46290e760f6bdd3bed1a5d867e3431609532f429976d70082f37418872b8"},
	"linux/arm64": {"linux_arm64.tar.gz", "2d5c09d39b8bfb3d5d86c6d5646388ffbd59c08262129e1efa0e24a969ee14ad"},
}

func Program(t *testing.T) string {
	t.Helper()

	platform := runtime.GOOS + "/" + runtime.GOARCH

	release, isKnown := releases[platform]
	if !isKnown {
		t.Skipf("collectortest names no collector for %s", platform)
	}

	return filepath.Join(downloads.Unpacked(t, addressOfReleases+release.name, release.checksum), "otelcol-contrib")
}
