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
	ignoredRest           = "incomplete_include"
)

var (
	windowsModuleRe = regexp.MustCompile(`target_os\s*=\s*"windows"`)
	quotedNameRe    = regexp.MustCompile("`([^`]*)`")
	hidesEveryLint  = regexp.MustCompile(`--cap-lints[\s="',\x1f]+allow\b`)
)

func refuseFlagsThatHideEveryLint(crate cargocrate.Crate) error {
	refusal := func(place string) error {
		return fmt.Errorf("%s sets --cap-lints to allow, and this flag hides every forbidden call, remove the flag", place)
	}

	for _, variable := range os.Environ() {
		if name, value, _ := strings.Cut(variable, "="); strings.HasSuffix(name, "RUSTFLAGS") && hidesEveryLint.MatchString(value) {
			return refusal("the variable " + name)
		}
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("looking for the settings of cargo: %w", err)
	}

	directories := []string{cmp.Or(os.Getenv("CARGO_HOME"), filepath.Join(home, ".cargo"))}
	for directory := crate.Directory(); ; directory = filepath.Dir(directory) {
		directories = append(directories, filepath.Join(directory, ".cargo"))

		if directory == filepath.Dir(directory) {
			break
		}
	}

	for _, directory := range directories {
		for _, name := range []string{"config.toml", "config"} {
			file := filepath.Join(directory, name)

			content, err := os.ReadFile(file)
			if err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("reading the settings of cargo: %w", err)
			}

			if hidesEveryLint.Match(content) {
				return refusal(file)
			}
		}
	}

	return nil
}

func outsideRun(crate cargocrate.Crate) (cargoRun, error) {
	if err := refuseFlagsThatHideEveryLint(crate); err != nil {
		return cargoRun{}, err
	}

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
		lints: []string{"--force-warn", ignoredRest},
	}

	for _, list := range []string{"methods", "types", "macros"} {
		form.lints = append(form.lints, "--force-warn", disallowed+list)
	}

	ofFiles, err := clippylist.FunctionsForFiles()
	if err != nil {
		return cargoRun{}, err
	}

	run := cargoRun{forms: []cargoForm{form}, refused: func(read message) string {
		return cmp.Or(compilerError(crate, read), restOfALoadedFile(crate, read), wrongCall(crate, read, ofFiles))
	}}

	if windowsModuleRe.Match(adapters) {
		form.arguments = append(slices.Clone(form.arguments), "--target", windowsTarget)
		run.forms = append(run.forms, form)
	}

	return run, nil
}

func (m message) isOf(crate cargocrate.Crate, lint string) bool {
	return m.isLintOf(crate) && strings.HasPrefix(m.Message.Code.Code, lint) && len(m.Message.Spans) > 0
}

func (s readSpan) fileIn(crate cargocrate.Crate) string {
	file := s.File
	if !filepath.IsAbs(file) {
		file = filepath.Join(crate.WorkspaceRoot, file)
	}

	if relative, err := filepath.Rel(crate.Directory(), file); err == nil {
		file = relative
	}

	return filepath.ToSlash(file)
}

func (s readSpan) inTheSourceOf(crate cargocrate.Crate) readSpan {
	for s.Macro != nil && !strings.HasPrefix(s.fileIn(crate), "src/") {
		s = s.Macro.Call
	}

	return s
}

func restOfALoadedFile(crate cargocrate.Crate, read message) string {
	if !read.isOf(crate, ignoredRest) {
		return ""
	}

	place := read.Message.Spans[0]

	return fmt.Sprintf("%s:%d: the compiler loads this file and ignores the rest after the first value, remove the rest", place.fileIn(crate), place.Line)
}

func wrongCall(crate cargocrate.Crate, read message, ofFiles []string) string {
	if !read.isOf(crate, disallowed) {
		return ""
	}

	place := read.Message.Spans[0].inTheSourceOf(crate)
	file := place.fileIn(crate)
	reason := ""

	for _, note := range read.Message.Children {
		if strings.HasSuffix(note.Message, "does this") {
			reason = note.Message
		}
	}

	isIn := func(directory string) bool { return strings.HasPrefix(file, directory+"/") }
	isWorkOfAPort := strings.HasPrefix(reason, workOfAPort) || reason == clippylist.ChangesAFile
	name := ""

	if quoted := quotedNameRe.FindStringSubmatch(read.Message.Message); quoted != nil {
		name = quoted[1]
	}

	built, err := filepath.Rel(crate.Directory(), crate.BuildDirectory)
	isLoadedFromOutside := !isIn("src") && (err != nil || !isIn(filepath.ToSlash(built)))

	isRefused := isLoadedFromOutside || isIn(goldenpath.UtilDirectory) ||
		isIn(goldenpath.DriverDirectory) && (isWorkOfAPort || slices.Contains(ofFiles, name)) ||
		isIn(goldenpath.AdapterDirectory) && isWorkOfAPort && !isGenerated(crate, file)
	if !isRefused {
		return ""
	}

	if name == "" {
		return read.Message.Rendered
	}

	return fmt.Sprintf("%s:%d: %s, %s, declare the port in controllers.yaml and call it in a controller", file, place.Line, name, reason)
}

func isGenerated(crate cargocrate.Crate, file string) bool {
	content, err := os.ReadFile(filepath.Join(crate.Directory(), file))

	return err == nil && generatedfile.Is(file, string(content))
}
