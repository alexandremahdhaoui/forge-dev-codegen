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

package hexrust

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

//go:embed language/*.rs
var languageAdapters embed.FS

func (w *writer) addLanguageAdapters() error {
	if len(program.LanguageServers(w.merged)) == 0 {
		return nil
	}

	files, err := fs.Glob(languageAdapters, "language/*.rs")
	if err != nil {
		return fmt.Errorf("listing the adapters of the language server: %w", err)
	}

	for _, file := range files {
		content, err := languageAdapters.ReadFile(file)
		if err != nil {
			return fmt.Errorf("reading the adapter %s: %w", file, err)
		}

		if err := w.add("adapter", strings.TrimSuffix(path.Base(file), ".rs"), header+"\n\n"+string(content)); err != nil {
			return err
		}
	}

	return nil
}

func (w *writer) parametersOfServer(c commandPlan, keys []configgen.Key) (string, error) {
	assignments := []wire.Assignment{}

	for _, server := range program.LanguageServers(w.merged) {
		for _, name := range server.Parameters {
			assignment, err := w.parameterOfServer(c.Crate, server, name, keys)
			if err != nil {
				return "", fmt.Errorf("wiring driver %q: %w", server.Name, err)
			}

			assignments = append(assignments, assignment)
		}
	}

	if len(assignments) == 0 {
		return "", nil
	}

	return wire.Literal(c.Crate+"::"+c.ServerModule()+"::Parameters", assignments), nil
}

func (w *writer) parameterOfServer(crate string, server cellmanifest.Driver, name string, keys []configgen.Key) (wire.Assignment, error) {
	at := slices.IndexFunc(keys, func(k configgen.Key) bool { return k.Name == name })
	parameter := w.parameterOf(keys[at])

	if parameter.File {
		return wire.Assignment{}, fmt.Errorf("the parameter %s is a file, and only a command of the command line reads a file", name)
	}

	for _, call := range server.Calls {
		_, method, err := w.spec.Call(call)
		if err != nil {
			return wire.Assignment{}, err
		}

		t, _ := w.spec.Type(method.Input)

		if field := slices.IndexFunc(t.Fields, parameter.Fills); field >= 0 {
			return parameter.Assignment(w.spec, crate, t.Name, t.Fields[field])
		}
	}

	return wire.Assignment{}, fmt.Errorf("no method of the driver reads the field %s, run forge build for the cell again", name)
}

func (c commandPlan) ServerModule() string { return c.Server[:strings.LastIndex(c.Server, "::")] }

var _ = template.Must(templates.Parse(`
{{- define "language_server" }}
    let language_controller = Arc::new(rust_lsp_common::controller::LanguageControllerImpl::new(
        {{ .Crate }}::{{ .ServerModule }}::file_kinds(),
        Arc::new({{ .Crate }}::adapter::project_directory::ProjectDirectory),
        Arc::new({{ .Crate }}::adapter::embedded_documents::EmbeddedDocuments::new(
            {{ .Crate }}::{{ .ServerModule }}::DOCUMENTS.iter().copied(),
        )),
    ));

    let driver = {{ .Crate }}::{{ .Server }}::new({{ .Crate }}::{{ .Server }}Parts {
        language_controller,
{{- range .Controllers }}
        {{ .Var }},
{{- end }}
{{- if .Input }}
        parameters: {{ .Input }},
{{- end }}
    });
{{ if .Lints }}
    let project = std::path::absolute(&config.project_dir).context("reading the parameter projectDir")?;
    if !project.is_dir() {
        bail!("reading the parameter projectDir: the directory {project:?} does not exist");
    }

    let (lines, code) = driver.lint(&project.to_string_lossy(), &config.only)?;

    {{ template "screen" . }}.print(lines)?;

    Ok(code)
{{- else }}
    if !config.handles.is_empty() {
        let path = std::path::absolute(&config.handles).context("reading the parameter handles")?;
        let kind = driver
            .kind_of(&path.to_string_lossy())
            .map_err(|cause| anyhow::anyhow!(cause))
            .context("reading the kind of a file")?;
        kind.iter().for_each(|kind| println!("{kind}"));

        return Ok(i32::from(kind.is_none()));
    }

    driver.serve()?;

    Ok(0)
{{- end }}
{{- end -}}
`))
