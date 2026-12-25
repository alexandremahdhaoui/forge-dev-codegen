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

package layercheck

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cargocrate"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clippylist"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/generatedfile"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
)

const (
	callsThatReachOutside = "the calls that reach outside"
	workOfAPort           = "a port of the kind "
	windowsTarget         = "x86_64-pc-windows-gnu"
	disallowed            = "clippy::disallowed_"
)

var (
	windowsModuleRe = regexp.MustCompile(`target_os\s*=\s*"windows"`)
	quotedNameRe    = regexp.MustCompile("`([^`]*)`")
)

func outsideRun(crate cargocrate.Crate) (cargoRun, error) {
	adapters, err := os.ReadFile(filepath.Join(crate.Directory(), goldenpath.AdapterDirectory, "mod.rs"))
	if err != nil && !os.IsNotExist(err) {
		return cargoRun{}, fmt.Errorf("looking for the adapters of Windows: %w", err)
	}

	form := cargoForm{
		name: callsThatReachOutside,
		arguments: append([]string{
			"clippy", "--lib", "--no-default-features",
			"--features", rustlayers.Name(rustlayers.Adapter) + "," + rustlayers.Name(rustlayers.Driver),
		}, ownPlace(crate, "outside")...),
	}

	for _, list := range []string{"methods", "types", "macros"} {
		form.lints = append(form.lints, "--force-warn", disallowed+list)
	}

	ofFiles, err := clippylist.FunctionsForFiles()
	if err != nil {
		return cargoRun{}, err
	}

	run := cargoRun{forms: []cargoForm{form}, refused: func(read message) string {
		return cmp.Or(compilerError(crate, read), wrongCall(crate, read, ofFiles))
	}}

	if windowsModuleRe.Match(adapters) {
		form.arguments = append(slices.Clone(form.arguments), "--target", windowsTarget)
		run.forms = append(run.forms, form)
	}

	return run, nil
}

func wrongCall(crate cargocrate.Crate, read message, ofFiles []string) string {
	if read.Message.Code == nil || !strings.HasPrefix(read.Message.Code.Code, disallowed) || len(read.Message.Spans) == 0 {
		return ""
	}

	span := read.Message.Spans[0]

	file, err := filepath.Rel(crate.Directory(), filepath.Join(crate.WorkspaceRoot, span.File))
	if err != nil {
		return ""
	}

	file = filepath.ToSlash(file)
	reason := ""

	for _, note := range read.Message.Children {
		if strings.HasSuffix(note.Message, "does this") {
			reason = note.Message
		}
	}

	isIn := func(directory string) bool { return strings.HasPrefix(file, directory+"/") }
	isWorkOfAPort := strings.HasPrefix(reason, workOfAPort)
	name := ""

	if quoted := quotedNameRe.FindStringSubmatch(read.Message.Message); quoted != nil {
		name = quoted[1]
	}

	isRefused := isIn(goldenpath.UtilDirectory) ||
		isIn(goldenpath.DriverDirectory) && (isWorkOfAPort || slices.Contains(ofFiles, name)) ||
		isIn(goldenpath.AdapterDirectory) && isWorkOfAPort && !isGenerated(crate, file)
	if !isRefused {
		return ""
	}

	if name == "" {
		return read.Message.Rendered
	}

	return fmt.Sprintf("%s:%d: %s, %s, declare the port in controllers.yaml and call it in a controller", file, span.Line, name, reason)
}

func isGenerated(crate cargocrate.Crate, file string) bool {
	content, err := os.ReadFile(filepath.Join(crate.Directory(), file))

	return err == nil && generatedfile.Is(file, string(content))
}
