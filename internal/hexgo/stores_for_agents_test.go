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

package hexgo_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
)

func TestAnAgentUsesTheStoresOfADomainWithTheSettingsOfTheProgram(t *testing.T) {
	t.Parallel()

	root := copyOfTheStores(t)
	goprogramtest.Change(t, root, "controllers.yaml", "      - StaySubscribe\n", "      - StaySubscribe\n      - kind: readFiles\n        spec:\n          directory: homeDir\n")
	goprogramtest.Change(t, root, "internal/driver/clidriver/cli.yaml", bookCommand, bookCommand+"    mcp:\n      enabled: true\n      readOnly: false\n")
	goprogramtest.Build(t, root)
	goprogramtest.Go(t, root, "vet", "./...")

	bin, home := filepath.Join(t.TempDir(), "stores"), t.TempDir()
	goprogramtest.Go(t, root, "build", "-o", bin, "./cmd/stores")

	inAFile := "STORES_HOTEL_STORAGE_SQLITE_PATH=" + home + "/hotel.db"

	for _, call := range []struct{ setting, stay, want string }{
		{"", "1", "resolving hotel_storage_sqlite_path when hotel_storage is sqlite: set it with"},
		{"STORES_HOTEL_STORAGE=typed-secret", "1", "unknown value of --hotel-storage, expected memory, sqlite"},
		{inAFile, "1", `"room":"101"`},
		{inAFile, "2", "roomIsTaken: "},
	} {
		input := map[string]any{"guestId": "ada", "guestName": "Ada", "room": "101", "stayId": call.stay}

		result, err := connect(t, bin, home, []string{call.setting}).CallTool(context.Background(), &mcp.CallToolParams{Name: "book", Arguments: input})
		if err != nil {
			t.Fatal(err)
		}

		if text := textOf(result); !strings.Contains(text, call.want) || strings.Contains(text, "typed-secret") {
			t.Errorf("the stay %s with %q gets %s, want %s", call.stay, call.setting, text, call.want)
		}
	}
}
