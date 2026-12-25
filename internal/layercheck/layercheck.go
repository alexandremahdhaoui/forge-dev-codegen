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

package layercheck

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cargocrate"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
)

type Failure struct {
	Run    string
	Output string
}

func Check(ctx context.Context, rootDir string) ([]Failure, error) {
	crate, err := cargocrate.Read(ctx, rootDir)
	if err != nil {
		return nil, err
	}

	if !crate.HasLayers() {
		return nil, fmt.Errorf("the crate %q has no layers to check, its Cargo.toml names no feature %s", rootDir, rustlayers.Name(rustlayers.Port))
	}

	runs, err := layerRuns(crate)
	if err != nil {
		return nil, err
	}

	found := make([]*Failure, len(runs))

	err = together(runs, func(index int, run cargoRun) error {
		for _, form := range run.forms {
			answer, err := form.start(ctx, rootDir)
			if err != nil {
				return err
			}

			hidden, err := answer.hiddenInLoadedFiles(crate)
			if err != nil {
				return fmt.Errorf("checking %s: %w", form.name, err)
			}

			if output := answer.failure(run.refused) + hidden; output != "" {
				found[index] = &Failure{Run: form.name, Output: output}

				return nil
			}
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	var failures []Failure

	for _, failure := range found {
		if failure != nil {
			failures = append(failures, *failure)
		}
	}

	return failures, nil
}

var CountOfRuns = len(rustlayers.Runs) + 1

type cargoRun struct {
	forms   []cargoForm
	refused func(read message) string
}

type cargoForm struct {
	name      string
	arguments []string
	lints     []string
}

func layerRuns(crate cargocrate.Crate) ([]cargoRun, error) {
	var runs []cargoRun

	for _, feature := range rustlayers.Runs {
		name, directory := "the feature "+feature, feature
		if feature == "" {
			name, directory = "src/util alone", rustlayers.Name(rustlayers.Util)
		}

		arguments := append([]string{"check", "--lib", "--no-default-features", "--features", feature}, ownPlace(crate, directory)...)

		runs = append(runs, cargoRun{
			forms: []cargoForm{
				{name: name, arguments: append(slices.Clone(arguments), "--profile", "test")},
				{name: name + " without test code", arguments: arguments},
			},
			refused: func(read message) string { return compilerError(crate, read) },
		})
	}

	outside, err := outsideRun(crate)

	return append(runs, outside), err
}

func ownPlace(crate cargocrate.Crate, name string) []string {
	directory := filepath.Join(crate.BuildDirectory, "layer-check", name)

	place := fnv.New32a()
	_, _ = place.Write([]byte(crate.ManifestPath))

	units := strconv.FormatUint(uint64(place.Sum32()|1), 10)

	return []string{
		"--target-dir", directory, "--config", "build.build-dir=" + strconv.Quote(directory),
		"--config", "profile.dev.codegen-units=" + units,
		"--config", "profile.dev.build-override.codegen-units=" + units,
		"--config", `profile.dev.package."*".codegen-units=256`,
	}
}

type answer struct {
	messages  []message
	artifacts []message
	stderr    string
	end       *exec.ExitError
}

type message struct {
	line string

	Reason       string   `json:"reason"`
	ManifestPath string   `json:"manifest_path"`
	Files        []string `json:"filenames"`
	Target       struct {
		Kind   []string `json:"kind"`
		Source string   `json:"src_path"`
	} `json:"target"`
	Message struct {
		Level    string `json:"level"`
		Message  string `json:"message"`
		Rendered string `json:"rendered"`
		Code     *struct {
			Code string `json:"code"`
		} `json:"code"`
		Spans    []readSpan `json:"spans"`
		Children []struct {
			Message string `json:"message"`
		} `json:"children"`
	} `json:"message"`
}

type readSpan struct {
	File  string `json:"file_name"`
	Line  int    `json:"line_start"`
	Macro *struct {
		Call readSpan `json:"span"`
	} `json:"expansion"`
}

func (f cargoForm) start(ctx context.Context, rootDir string) (answer, error) {
	var stdout, stderr bytes.Buffer

	arguments := append(slices.Clone(f.arguments), "--message-format=json")
	if len(f.lints) > 0 {
		arguments = slices.Concat(arguments, []string{"--"}, f.lints)
	}

	command := exec.CommandContext(ctx, "cargo", arguments...)
	command.Dir = rootDir
	command.Stdout = &stdout
	command.Stderr = &stderr

	err := command.Run()
	answer := answer{stderr: strings.TrimSpace(stderr.String())}

	if ctx.Err() != nil || err != nil && !errors.As(err, &answer.end) {
		return answer, fmt.Errorf("running cargo with %s: %w", f.name, errors.Join(err, ctx.Err()))
	}

	for line := range strings.Lines(stdout.String()) {
		read := message{line: line}
		if parseErr := json.Unmarshal([]byte(line), &read); parseErr != nil {
			return answer, fmt.Errorf("reading a message of cargo with %s: %w", f.name, errors.Join(parseErr, err))
		}

		switch read.Reason {
		case "compiler-message":
			answer.messages = append(answer.messages, read)
		case "compiler-artifact":
			answer.artifacts = append(answer.artifacts, read)
		}
	}

	return answer, nil
}

func (m message) isError() bool {
	return strings.HasPrefix(m.Message.Level, "error")
}

func (m message) isLintOf(crate cargocrate.Crate) bool {
	return m.Message.Code != nil && !compilerErrorRe.MatchString(m.Message.Code.Code) &&
		m.ManifestPath == crate.ManifestPath && !slices.Contains(m.Target.Kind, "custom-build")
}

var compilerErrorRe = regexp.MustCompile(`^E\d+$`)

func (a answer) isUnexplained() bool {
	return a.end != nil && (a.end.ExitCode() < 0 || !slices.ContainsFunc(a.messages, message.isError))
}

func compilerError(crate cargocrate.Crate, read message) string {
	if !read.isError() || read.isLintOf(crate) {
		return ""
	}

	return cmp.Or(read.Message.Rendered, read.Message.Message)
}

func (a answer) failure(refused func(read message) string) string {
	output := ""

	for _, read := range a.messages {
		if text := refused(read); text != "" {
			output += text + "\n"
		}
	}

	if a.isUnexplained() {
		output += a.stderr + "\n"
	}

	if output != "" && a.end != nil {
		output += "cargo ended with " + a.end.Error()
	}

	return output
}

func together(runs []cargoRun, start func(index int, run cargoRun) error) error {
	var group sync.WaitGroup

	failures := make([]error, len(runs))

	for index, run := range runs {
		group.Go(func() { failures[index] = start(index, run) })
	}

	group.Wait()

	return errors.Join(failures...)
}

func PrintMessages(ctx context.Context, file string, out io.Writer) error {
	rootDir, err := crateOf(file)
	if err != nil {
		return err
	}

	crate, err := cargocrate.Read(ctx, rootDir)
	if err != nil {
		return err
	}

	runs := []cargoRun{{forms: []cargoForm{{name: "clippy", arguments: []string{"clippy", "--all-targets"}}}}}

	if crate.HasLayers() {
		ofLayers, err := layerRuns(crate)
		if err != nil {
			return err
		}

		runs = append(runs, ofLayers...)
	}

	if err := os.MkdirAll(crate.BuildDirectory, 0o755); err != nil {
		return fmt.Errorf("creating the build directory of %q: %w", rootDir, err)
	}

	printer := &printer{out: out, printed: map[string]bool{}}
	layout := make(chan error, 1)

	go func() { layout <- printer.printLayout(crate) }()

	err = together(runs, func(_ int, run cargoRun) error {
		for _, form := range run.forms {
			answer, err := form.start(ctx, rootDir)
			if err != nil {
				return err
			}

			for _, read := range answer.messages {
				if run.refused != nil && run.refused(read) == "" {
					continue
				}

				if err := printer.print(read.line); err != nil {
					return fmt.Errorf("printing a message of cargo with %s: %w", form.name, err)
				}
			}

			if answer.isUnexplained() {
				return fmt.Errorf("running cargo with %s: %w: %s", form.name, answer.end, answer.stderr)
			}
		}

		return nil
	})

	return errors.Join(err, <-layout)
}

func crateOf(file string) (string, error) {
	absolute, err := filepath.Abs(file)
	if err != nil {
		return "", fmt.Errorf("resolving %q: %w", file, err)
	}

	for dir := filepath.Dir(absolute); ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "Cargo.toml")); err == nil {
			return dir, nil
		}

		if dir == filepath.Dir(dir) {
			return "", fmt.Errorf("no directory above %q holds a Cargo.toml", file)
		}
	}
}

type printer struct {
	lock    sync.Mutex
	out     io.Writer
	printed map[string]bool
}

func (p *printer) printLayout(crate cargocrate.Crate) error {
	lines, err := layoutMessages(crate)
	if err != nil {
		return err
	}

	for _, line := range lines {
		if err := p.print(line); err != nil {
			return fmt.Errorf("printing a finding about the layout: %w", err)
		}
	}

	return nil
}

func (p *printer) print(line string) error {
	p.lock.Lock()
	defer p.lock.Unlock()

	if p.printed[line] {
		return nil
	}

	p.printed[line] = true

	_, err := io.WriteString(p.out, line)

	return err
}
