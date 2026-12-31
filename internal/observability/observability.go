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

package observability

import (
	"embed"
	"fmt"
	"path"
	"strings"
	"text/template"
)

//go:embed templates
var embedded embed.FS

var templates = template.Must(template.ParseFS(embedded, "templates/*/*.tmpl"))

type view struct {
	Header        string
	Module        string
	HasRequestIDs bool
	HasServer     bool
}

func RustLogs(header string, hasRequestIDs, hasServer bool) (string, error) {
	files, err := render(view{Header: header, HasRequestIDs: hasRequestIDs, HasServer: hasServer}, map[string]string{"logs": "logs.rs.tmpl"})

	return files["logs"], err
}

func RustTime() (string, error) {
	files, err := render(view{}, map[string]string{"time": "time.rs.tmpl"})

	return files["time"], err
}

func Rust(header string) (map[string]string, error) {
	return render(view{Header: header}, map[string]string{
		"src/adapter/zz_generated_log_lines.rs":                        "log_lines.rs.tmpl",
		"src/types/zz_generated_observability.rs":                      "types.rs.tmpl",
		"src/port/zz_generated_observability.rs":                       "port.rs.tmpl",
		"src/adapter/zz_generated_observability_collector.rs":          "collector.rs.tmpl",
		"src/adapter/zz_generated_observability_directory.rs":          "directory.rs.tmpl",
		"src/controller/zz_generated_observability_controller.rs":      "controller.rs.tmpl",
		"src/controller/zz_generated_observability_controller_impl.rs": "controller_impl.rs.tmpl",
	})
}

func Go(header, module string) (map[string]string, error) {
	const types, adapter = "internal/types/observabilitytypes", "internal/adapter/observabilityadapter"

	return render(view{Header: header, Module: module}, map[string]string{
		path.Join(types, "zz_generated.observability.go"): "types.go.tmpl",
		path.Join(adapter, "zz_generated.port.go"):        "port.go.tmpl",
		path.Join(adapter, "zz_generated.collector.go"):   "collector.go.tmpl",
		path.Join(adapter, "zz_generated.directory.go"):   "directory.go.tmpl",

		path.Join(adapter, "zz_generated.collector_events.go"): "collector_events.go.tmpl",

		"internal/controller/observabilitycontroller/zz_generated.controller.go": "controller.go.tmpl",
	})
}

func render(v view, files map[string]string) (map[string]string, error) {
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
