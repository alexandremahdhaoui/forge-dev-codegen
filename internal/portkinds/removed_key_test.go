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

package portkinds

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/kindkeys"
)

func outcomeOf(t *testing.T, files fs.FS, name string) string {
	t.Helper()

	table, err := Load(files)
	if err != nil {
		return kindkeys.Refused + err.Error()
	}

	s, err := sampleOf(table, name)
	if err != nil {
		return kindkeys.Refused + err.Error()
	}

	rendered, err := s.rustFiles()
	if err != nil {
		return kindkeys.Refused + err.Error()
	}

	port, adapters := s.port.Provides("sample::")
	directory := t.TempDir()
	writeFile(t, directory+"/Cargo.toml", "[dependencies]\n")

	missing := ""

	for _, adapter := range s.port.adapters {
		alone := s.port
		alone.adapters = []portAdapter{adapter}
		missing += strings.ReplaceAll(fmt.Sprintln(CheckCrates(directory, []Port{alone})), directory, "")
	}

	inGo, err := outcomeInGo(table, name)
	if err != nil {
		return kindkeys.Refused + err.Error()
	}

	outcome, err := json.Marshal([]interface{}{rendered, port, adapters, missing, s.rustCases(), table.Owners(Rust), inGo})
	if err != nil {
		t.Fatalf("writing the outcome of %s: %v", name, err)
	}

	return string(outcome)
}

func TestRemovingAnyKeyOfAnyKindFileOfAServerChangesTheGeneratedCodeOrIsRefused(t *testing.T) {
	t.Parallel()

	kindkeys.CheckThatEachKeyMatters(t, embedded, embeddedTable(t).ofServers().Names(), outcomeOf)
}
