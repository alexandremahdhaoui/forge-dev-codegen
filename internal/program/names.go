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

package program

import (
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	CellConfigFile = "forge-dev.yaml"
	ServeCommand   = "serve"
)

func ConfigKey(parts ...string) string {
	out := make([]string, 0, len(parts))

	for _, part := range parts {
		if part == "" {
			continue
		}

		out = append(out, rustname.Snake(part))
	}

	return strings.Join(out, "_")
}

func DriverEnabledKey(driver string) string {
	return ConfigKey("driver", driver)
}

func StorageKey(domain string, parts ...string) string {
	return ConfigKey(append([]string{domain, cellmanifest.StorageKey}, parts...)...)
}

func FlagName(key string) string {
	return strings.ReplaceAll(rustname.Snake(key), "_", "-")
}
