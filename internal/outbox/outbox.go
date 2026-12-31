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

package outbox

import (
	"embed"
	"fmt"
	"strconv"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/observability"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/storeddl"
)

const (
	GoController = "internal/controller/outboxcontroller"
	GoDriver     = "internal/driver/outboxdriver"
)

//go:embed templates
var embedded embed.FS

var templates = template.Must(template.New("outbox").Funcs(template.FuncMap{"quote": strconv.Quote}).ParseFS(embedded, "templates/*/*.tmpl"))

type view struct {
	Header        string
	Module        string
	Metric        string
	Table         string
	Next          string
	Confirm       string
	Waiting       string
	DeleteExpired string
}

func Go(header, module string) (map[string]string, error) {
	return render(header, module, map[string]string{
		"internal/types/outboxtypes/zz_generated.outbox.go":    "types.go.tmpl",
		"internal/adapter/storeadapter/zz_generated.outbox.go": "adapter.go.tmpl",
		GoController + "/zz_generated.controller.go":           "controller.go.tmpl",
		GoDriver + "/zz_generated.driver.go":                   "driver.go.tmpl",
	})
}

func Rust(header string) (map[string]string, error) {
	return render(header, "", map[string]string{
		"src/types/zz_generated_outbox.rs":                      "types.rs.tmpl",
		"src/port/zz_generated_outbox.rs":                       "port.rs.tmpl",
		"src/adapter/zz_generated_outbox_sqlite.rs":             "adapter.rs.tmpl",
		"src/controller/zz_generated_outbox_controller.rs":      "controller.rs.tmpl",
		"src/controller/zz_generated_outbox_controller_impl.rs": "controller_impl.rs.tmpl",
		"src/driver/outbox/mod.rs":                              "driver.rs.tmpl",
	})
}

func render(header, module string, files map[string]string) (map[string]string, error) {
	v := view{
		Header: header, Module: module, Metric: observability.WaitingEvents, Table: storeddl.OutboxTable,
		Next: storeddl.NextEvents, Confirm: storeddl.ConfirmEvents, Waiting: storeddl.WaitingEvents, DeleteExpired: storeddl.DeleteExpiredEvents,
	}
	rendered := map[string]string{}

	for file, name := range files {
		var text strings.Builder
		if err := templates.ExecuteTemplate(&text, name, v); err != nil {
			return nil, fmt.Errorf("rendering %s: %w", file, err)
		}

		rendered[file] = text.String()
	}

	return rendered, nil
}
