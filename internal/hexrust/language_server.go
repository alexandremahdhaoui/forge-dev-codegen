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
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

//go:embed language/*.rs
var languageAdapters embed.FS

func languageServersOf(merged cellmanifest.Merged) []cellmanifest.Driver {
	servers := []cellmanifest.Driver{}

	for _, name := range sortedKeys(merged.Drivers) {
		if driver := merged.Drivers[name].Driver; driver.Command == cellmanifest.CommandLsp {
			servers = append(servers, driver)
		}
	}

	return servers
}

func (w *writer) addLanguageAdapters() error {
	if len(languageServersOf(w.merged)) == 0 {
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

func planLanguageServers(p *plan, w *writer, wiring Wiring, imports map[string]bool) error {
	for _, server := range languageServersOf(w.merged) {
		if slices.ContainsFunc(p.Tool.Commands, func(c commandPlan) bool { return c.Name == server.Command }) {
			return fmt.Errorf("wiring driver %q: the command %s exists already, rename the command in cli.yaml or keep only one driver with this command", server.Name, server.Command)
		}

		traits, err := w.spec.Traits(server.Calls)
		if err != nil {
			return fmt.Errorf("wiring driver %q: %w", server.Name, err)
		}

		needed := map[string]bool{}
		for _, trait := range traits {
			needed[rustname.Snake(trait)] = false
		}

		c := commandPlan{
			Crate:  p.Crate,
			Binary: p.Binary,
			Name:   server.Command,
			About:  "Start the language server, an editor runs this command",
			Fn:     "run_" + rustname.Snake(server.Command),
			Server: server.Module + "::" + server.Type,
		}

		if err := planControllersOf(&c, p, w, needed, wiring, imports); err != nil {
			return fmt.Errorf("wiring driver %q: %w", server.Name, err)
		}

		p.Tool.Commands = append(p.Tool.Commands, c)
		p.Keys = append(p.Keys, specKey{
			Key:         "handles",
			Owner:       fmt.Sprintf("driver %q", server.Name),
			Type:        string(configgen.TypeString),
			Description: "File that an editor opened. The command prints the kind of the file and starts no server, and exit code 1 means that the server does not handle the file",
			Commands:    []string{server.Command},
		})
	}

	return nil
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

    let driver = {{ .Crate }}::{{ .Server }}::new(language_controller{{ range .Controllers }}, {{ .Var }}{{ end }});

    if !config.handles.is_empty() {
        let kind = driver
            .kind_of(&config.handles)
            .map_err(|cause| anyhow::anyhow!(cause))
            .context("reading the kind of a file")?;
        kind.iter().for_each(|kind| println!("{kind}"));

        return Ok(i32::from(kind.is_none()));
    }

    driver.serve().context("running {{ .Name }}")?;

    Ok(0)
{{- end -}}
`))
