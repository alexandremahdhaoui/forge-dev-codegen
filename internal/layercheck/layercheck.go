package layercheck

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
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

	runs := layerRuns(crate)
	found := make([]*Failure, len(runs))

	err = together(runs, func(index int, run cargoRun) error {
		for _, form := range run.forms {
			answer, err := form.start(ctx, rootDir)
			if err != nil {
				return err
			}

			if output := answer.failure(crate); output != "" {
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

type cargoRun struct {
	ofOneLayer bool
	forms      []cargoForm
}

type cargoForm struct {
	name      string
	arguments []string
}

func layerRuns(crate cargocrate.Crate) []cargoRun {
	var runs []cargoRun

	for _, feature := range rustlayers.Runs {
		name, directory := "the feature "+feature, feature
		if feature == "" {
			name, directory = "the types alone", rustlayers.Name(rustlayers.Types)
		}

		arguments := []string{
			"check", "--lib", "--no-default-features", "--features", feature,
			"--target-dir", filepath.Join(crate.TargetDirectory, "layer-check", filepath.Dir(crate.ManifestPath), directory),
		}

		runs = append(runs, cargoRun{
			ofOneLayer: true,
			forms: []cargoForm{
				{name: name, arguments: append(slices.Clone(arguments), "--profile", "test")},
				{name: name + " without test code", arguments: arguments},
			},
		})
	}

	return runs
}

type answer struct {
	messages []message
	stderr   string
	end      *exec.ExitError
}

type message struct {
	line string

	Reason       string `json:"reason"`
	ManifestPath string `json:"manifest_path"`
	Target       struct {
		Kind []string `json:"kind"`
	} `json:"target"`
	Message struct {
		Level    string `json:"level"`
		Rendered string `json:"rendered"`
		Code     *struct {
			Code string `json:"code"`
		} `json:"code"`
	} `json:"message"`
}

func (f cargoForm) start(ctx context.Context, rootDir string) (answer, error) {
	var stdout, stderr bytes.Buffer

	command := exec.CommandContext(ctx, "cargo", append(slices.Clone(f.arguments), "--message-format=json")...)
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

		if read.Reason == "compiler-message" {
			answer.messages = append(answer.messages, read)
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

func (a answer) failure(crate cargocrate.Crate) string {
	if a.end == nil {
		return ""
	}

	output := ""

	for _, read := range a.messages {
		if read.isError() && !read.isLintOf(crate) {
			output += read.Message.Rendered + "\n"
		}
	}

	if a.isUnexplained() {
		output += a.stderr + "\n"
	}

	if output == "" {
		return ""
	}

	return output + "cargo ended with " + a.end.Error()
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
		runs = append(runs, layerRuns(crate)...)
	}

	if err := os.MkdirAll(crate.TargetDirectory, 0o755); err != nil {
		return fmt.Errorf("creating the target directory of %q: %w", rootDir, err)
	}

	printer := &printer{out: out, printed: map[string]bool{}}

	return together(runs, func(_ int, run cargoRun) error {
		for _, form := range run.forms {
			answer, err := form.start(ctx, rootDir)
			if err != nil {
				return err
			}

			for _, read := range answer.messages {
				if run.ofOneLayer && (!read.isError() || read.isLintOf(crate)) {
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
