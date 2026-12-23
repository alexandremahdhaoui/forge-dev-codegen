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
	"strings"
	"sync"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
)

type Failure struct {
	Run    string
	Output string
}

func Check(ctx context.Context, rootDir string) ([]Failure, error) {
	layered, err := rustlayers.InUse(rootDir)
	if err != nil {
		return nil, err
	}

	if !layered {
		return nil, fmt.Errorf("the crate %q has no layers to check, its Cargo.toml names no feature %s", rootDir, rustlayers.Name(rustlayers.Port))
	}

	runs, err := layerRuns(ctx, rootDir)
	if err != nil {
		return nil, err
	}

	outputs := make([]string, len(runs))

	err = together(runs, func(index int, run cargoRun) error {
		output, err := run.command(ctx, rootDir).CombinedOutput()

		var failed *exec.ExitError
		if errors.As(err, &failed) && ctx.Err() == nil {
			outputs[index] = string(output)

			return nil
		}

		if err != nil {
			return fmt.Errorf("running cargo check with %s: %w", run.name, errors.Join(err, ctx.Err()))
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	var failures []Failure

	for index, output := range outputs {
		if output != "" {
			failures = append(failures, Failure{Run: runs[index].name, Output: output})
		}
	}

	return failures, nil
}

type cargoRun struct {
	name       string
	arguments  []string
	onlyErrors bool
}

func (r cargoRun) command(ctx context.Context, rootDir string, more ...string) *exec.Cmd {
	command := exec.CommandContext(ctx, "cargo", append(r.arguments, more...)...)
	command.Dir = rootDir

	return command
}

func layerRuns(ctx context.Context, rootDir string) ([]cargoRun, error) {
	targetDir, err := targetDirectory(ctx, rootDir)
	if err != nil {
		return nil, err
	}

	var runs []cargoRun

	for _, feature := range rustlayers.Runs {
		name, directory := "the feature "+feature, feature
		if feature == "" {
			name, directory = "the types alone", rustlayers.Name(rustlayers.Types)
		}

		runs = append(runs, cargoRun{
			name:       name,
			onlyErrors: true,
			arguments: []string{
				"check", "--lib", "--profile", "test", "--no-default-features", "--features", feature,
				"--target-dir", filepath.Join(targetDir, "layer-check", directory),
			},
		})
	}

	return runs, nil
}

func targetDirectory(ctx context.Context, rootDir string) (string, error) {
	var stderr strings.Builder

	command := exec.CommandContext(ctx, "cargo", "metadata", "--no-deps", "--format-version", "1")
	command.Dir = rootDir
	command.Stderr = &stderr

	out, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("asking cargo for the target directory of %q: %w: %s", rootDir, err, strings.TrimSpace(stderr.String()))
	}

	var metadata struct {
		TargetDirectory string `json:"target_directory"`
	}
	if err := json.Unmarshal(out, &metadata); err != nil {
		return "", fmt.Errorf("parsing the answer of cargo metadata for %q: %w", rootDir, err)
	}

	return metadata.TargetDirectory, nil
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

	layered, err := rustlayers.InUse(rootDir)
	if err != nil {
		return err
	}

	runs := []cargoRun{{name: "clippy", arguments: []string{"clippy", "--all-targets"}}}

	if layered {
		ofLayers, err := layerRuns(ctx, rootDir)
		if err != nil {
			return err
		}

		runs = append(runs, ofLayers...)
	}

	printer := &printer{out: out, printed: map[string]bool{}}

	return together(runs, func(_ int, run cargoRun) error {
		return printer.print(run, run.command(ctx, rootDir, "--message-format=json"))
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

func (p *printer) print(run cargoRun, command *exec.Cmd) error {
	var stdout, stderr bytes.Buffer

	command.Stdout = &stdout
	command.Stderr = &stderr

	runErr := command.Run()
	reported := false

	p.lock.Lock()
	defer p.lock.Unlock()

	for line := range strings.Lines(stdout.String()) {
		var message struct {
			Reason  string `json:"reason"`
			Message struct {
				Level string `json:"level"`
			} `json:"message"`
		}
		if err := json.Unmarshal([]byte(line), &message); err != nil {
			return fmt.Errorf("reading a message of cargo with %s: %w", run.name, err)
		}

		if message.Reason != "compiler-message" {
			continue
		}

		reported = true

		if p.printed[line] || run.onlyErrors && message.Message.Level != "error" {
			continue
		}

		p.printed[line] = true

		if _, err := io.WriteString(p.out, line); err != nil {
			return fmt.Errorf("printing a message of cargo with %s: %w", run.name, err)
		}
	}

	if runErr != nil && !reported {
		return fmt.Errorf("running cargo with %s: %w: %s", run.name, runErr, strings.TrimSpace(stderr.String()))
	}

	return nil
}
