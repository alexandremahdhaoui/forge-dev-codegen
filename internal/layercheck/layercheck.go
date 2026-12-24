package layercheck

import (
	"bytes"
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
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clippylist"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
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

			if output := answer.failure(form, crate); output != "" {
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
	name          string
	arguments     []string
	environment   []string
	onlyForbidden bool
}

func (f cargoForm) refuses(read message, crate cargocrate.Crate) bool {
	if f.onlyForbidden {
		return read.isLintOf(crate) && strings.HasPrefix(read.Message.Code.Code, forbiddenLints)
	}

	return read.isError() && !read.isLintOf(crate)
}

const forbiddenLints = "clippy::disallowed_"

func callsOfDrivers(directory, name string, arguments []string) (cargoForm, error) {
	kinds, err := portkinds.Embedded()
	if err != nil {
		return cargoForm{}, fmt.Errorf("reading the port kinds: %w", err)
	}

	list, err := clippylist.ContentForDrivers(kinds)
	if err != nil {
		return cargoForm{}, err
	}

	if err := os.MkdirAll(directory, 0o755); err != nil {
		return cargoForm{}, fmt.Errorf("creating the directory of the forbidden functions of drivers: %w", err)
	}

	if err := os.WriteFile(filepath.Join(directory, clippylist.Link), []byte(list), 0o644); err != nil {
		return cargoForm{}, fmt.Errorf("writing the forbidden functions of drivers: %w", err)
	}

	clippy := append([]string{"clippy", "--no-deps"}, arguments[1:]...)

	return cargoForm{
		name:          "the forbidden functions of " + name,
		arguments:     clippy,
		environment:   []string{"CLIPPY_CONF_DIR=" + directory},
		onlyForbidden: true,
	}, nil
}

func layerRuns(crate cargocrate.Crate) ([]cargoRun, error) {
	var runs []cargoRun

	for _, feature := range rustlayers.Runs {
		name, directory := "the feature "+feature, feature
		if feature == "" {
			name, directory = "the types alone", rustlayers.Name(rustlayers.Types)
		}

		directory = filepath.Join(crate.BuildDirectory, "layer-check", directory)

		arguments := append([]string{
			"check", "--lib", "--no-default-features", "--features", feature,
			"--target-dir", directory, "--config", "build.build-dir=" + strconv.Quote(directory),
		}, ownArtifacts(crate)...)

		run := cargoRun{
			ofOneLayer: true,
			forms: []cargoForm{
				{name: name, arguments: append(slices.Clone(arguments), "--profile", "test")},
				{name: name + " without test code", arguments: arguments},
			},
		}

		if feature == rustlayers.Name(rustlayers.Driver) {
			calls, err := callsOfDrivers(directory, name, arguments)
			if err != nil {
				return nil, err
			}

			run.forms = append(run.forms, calls)
		}

		runs = append(runs, run)
	}

	return runs, nil
}

func ownArtifacts(crate cargocrate.Crate) []string {
	place := fnv.New32a()
	_, _ = place.Write([]byte(crate.ManifestPath))

	units := strconv.FormatUint(uint64(place.Sum32()|1), 10)

	return []string{
		"--config", "profile.dev.codegen-units=" + units,
		"--config", "profile.dev.build-override.codegen-units=" + units,
		"--config", `profile.dev.package."*".codegen-units=256`,
	}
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

	arguments := append(slices.Clone(f.arguments), "--message-format=json")

	if f.onlyForbidden {
		arguments = append(arguments, "--")

		for _, lint := range []string{"methods", "types", "macros"} {
			arguments = append(arguments, "--force-warn", forbiddenLints+lint)
		}
	}

	command := exec.CommandContext(ctx, "cargo", arguments...)
	command.Dir = rootDir
	command.Env = append(os.Environ(), f.environment...)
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

func (a answer) failure(form cargoForm, crate cargocrate.Crate) string {
	output := ""

	for _, read := range a.messages {
		if form.refuses(read, crate) {
			output += read.Message.Rendered + "\n"
		}
	}

	if a.end == nil {
		return output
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

	return together(runs, func(_ int, run cargoRun) error {
		for _, form := range run.forms {
			answer, err := form.start(ctx, rootDir)
			if err != nil {
				return err
			}

			for _, read := range answer.messages {
				if run.ofOneLayer && !form.refuses(read, crate) {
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
