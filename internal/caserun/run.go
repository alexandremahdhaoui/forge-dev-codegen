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

package caserun

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

const (
	directoryOfTheCases = temporary + "/cases"
	searchPath          = "/usr/bin:/bin"
	home                = "HOME"

	valueOfAnUndeclaredVariable = "the tool never declares this variable"

	timeToStop = time.Second
	pause      = 5 * time.Millisecond

	modeOfAGivenFile = 0o644
	modeOfAProgram   = 0o755
	modeOfADirectory = 0o755
	privateDirectory = 0o700
	privateFile      = 0o600
)

type player struct {
	job

	root string
}

type finished struct {
	state  *os.ProcessState
	stdout []byte
	stderr []byte
}

func (j job) play() ([]string, error) {
	name := j.Runs[len(j.Runs)-1].Case
	p := player{job: j, root: filepath.Join(directoryOfTheCases, name)}

	if err := p.prepare(); err != nil {
		return nil, err
	}

	reasons := []string{}

	for i, r := range j.Runs {
		err := p.playRun(r)
		if err == nil {
			continue
		}

		if i < len(j.Runs)-1 {
			err = fmt.Errorf("  the case %s runs first and fails\n%w", r.Case, err)
		}

		reasons = append(reasons, err.Error())

		break
	}

	outside, err := entriesOutsideOf(name)

	return append(reasons, outside...), err
}

func entriesOutsideOf(name string) ([]string, error) {
	reasons := []string{}

	for _, place := range []struct{ parent, kept string }{
		{temporary, filepath.Base(directoryOfTheCases)},
		{directoryOfTheCases, name},
	} {
		entries, err := os.ReadDir(place.parent)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", place.parent, err)
		}

		for _, entry := range entries {
			if entry.Name() != place.kept {
				reasons = append(reasons, fmt.Sprintf("  %s appeared outside of the directory of the case", filepath.Join(place.parent, entry.Name())))
			}
		}
	}

	return reasons, nil
}

func (p player) prepare() error {
	if err := os.MkdirAll(p.root, modeOfADirectory); err != nil {
		return fmt.Errorf("creating the directory of the case: %w", err)
	}

	for _, place := range p.Places {
		if place.Variable != home {
			continue
		}

		if err := os.Mkdir(filepath.Join(p.root, place.Name), modeOfADirectory); err != nil {
			return fmt.Errorf("creating the home directory of the case: %w", err)
		}
	}

	return nil
}

func (p player) playRun(r run) error {
	for _, given := range r.Files {
		if err := p.put(given); err != nil {
			return fmt.Errorf("  writing %s: %w", given.Path, err)
		}
	}

	before, err := snapshotOf(p.root)
	if err != nil {
		return fmt.Errorf("  reading the directory of the case: %w", err)
	}

	differed, err := p.filesThatDiffer()
	if err != nil {
		return err
	}

	ended, err := p.start(r, before)
	if err != nil {
		return err
	}

	after, err := snapshotOf(p.root)
	if err != nil {
		return fmt.Errorf("  reading the directory of the case: %w", err)
	}

	differ, err := p.filesThatDiffer()
	if err != nil {
		return err
	}

	differences := slices.Concat(
		compareExit(r.Exit, ended.state),
		compare("stdout", []byte(r.Stdout), p.named(ended.stdout)),
		compare("stderr", []byte(r.Stderr), p.named(ended.stderr)),
		p.compareFiles(r, before, after),
	)

	for _, path := range differ {
		if !slices.Contains(differed, path) {
			differences = append(differences, fmt.Sprintf("  %s/%s does not agree with %s on the disk", p.StateDir, recordOfTheWrittenFiles, p.named([]byte(path))))
		}
	}

	differences = append(differences, p.compareState(after)...)

	if len(differences) > 0 {
		return errors.New(strings.Join(differences, "\n"))
	}

	return nil
}

func compareExit(expected int, state *os.ProcessState) []string {
	code := state.ExitCode()
	if code == expected {
		return nil
	}

	shown := strconv.Itoa(code)
	if !state.Exited() {
		shown = state.String()
	}

	return []string{fmt.Sprintf("  the exit code is %s, the case expects %d", shown, expected)}
}

func (p player) put(given file) error {
	path := filepath.Join(p.root, given.Path)

	if err := os.MkdirAll(filepath.Dir(path), modeOfADirectory); err != nil {
		return err
	}

	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	return os.WriteFile(path, p.placed(given.Text), p.modeOfTheGiven(given.Path))
}

func (j job) modeOfTheGiven(path string) os.FileMode {
	if slices.ContainsFunc(j.Places, func(place vectorcase.Place) bool { return place.Name == path }) {
		return modeOfAProgram
	}

	return modeOfAGivenFile
}

func (p player) start(r run, before snapshot) (finished, error) {
	earlier, err := processes()
	if err != nil {
		return finished{}, err
	}

	if len(r.Editor) > 0 {
		return p.edit(r, before, earlier)
	}

	var stdout, stderr bytes.Buffer

	command := p.command(r)
	command.Stdin, command.Stdout, command.Stderr = strings.NewReader(r.Stdin), &stdout, &stderr

	if err := command.Start(); err != nil {
		return finished{}, fmt.Errorf("  starting the tool: %w", err)
	}

	if err := p.wait(command, earlier); err != nil {
		return finished{}, err
	}

	return finished{state: command.ProcessState, stdout: stdout.Bytes(), stderr: stderr.Bytes()}, nil
}

func (p player) command(r run) *exec.Cmd {
	words := make([]string, 0, len(r.Words))
	for _, word := range r.Words {
		words = append(words, string(p.placed([]byte(word))))
	}

	command := exec.Command(p.Tool, words...)
	command.Dir = p.root
	command.WaitDelay = timeToStop
	command.Env = []string{"PATH=" + searchPath}

	for _, name := range p.Undeclared {
		command.Env = append(command.Env, name+"="+valueOfAnUndeclaredVariable)
	}

	for _, place := range p.Places {
		command.Env = append(command.Env, place.Variable+"="+filepath.Join(p.root, place.Name))
	}

	return command
}

func (p player) wait(command *exec.Cmd, earlier []int) error {
	var overdue atomic.Bool

	timer := time.AfterFunc(p.StepLimit, func() {
		overdue.Store(true)
		_ = command.Process.Kill()
	})
	defer timer.Stop()

	err := command.Wait()

	if overdue.Load() {
		return fmt.Errorf("  the run did not end within %s", p.StepLimit)
	}

	if err := refuseAProcessThatStays(earlier); err != nil {
		return err
	}

	var ended *exec.ExitError
	if err != nil && !errors.As(err, &ended) {
		return fmt.Errorf("  waiting for the tool: %w", err)
	}

	return nil
}

func refuseAProcessThatStays(earlier []int) error {
	for started := time.Now(); ; time.Sleep(pause) {
		now, err := processes()
		if err != nil {
			return err
		}

		at := slices.IndexFunc(now, func(process int) bool { return !slices.Contains(earlier, process) })
		if at == -1 {
			return nil
		}

		if time.Since(started) >= timeToStop {
			words, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", now[at]))

			return fmt.Errorf("  the run left a process behind: %s", strings.TrimSpace(strings.ReplaceAll(string(words), "\x00", " ")))
		}
	}
}

func processes() ([]int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, fmt.Errorf("  reading the processes: %w", err)
	}

	alive := []int{}

	for _, entry := range entries {
		if process, err := strconv.Atoi(entry.Name()); err == nil && isAlive(process) {
			alive = append(alive, process)
		}
	}

	slices.Sort(alive)

	return alive, nil
}

func isAlive(process int) bool {
	text, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", process))
	if err != nil {
		return false
	}

	_, state, _ := strings.Cut(string(text[bytes.LastIndexByte(text, ')'):]), " ")

	return !strings.HasPrefix(state, "Z") && !strings.HasPrefix(state, "X")
}

func (p player) placed(text []byte) []byte {
	for _, place := range p.Places {
		text = bytes.ReplaceAll(text, []byte("{"+place.Name+"}"), []byte(filepath.Join(p.root, place.Name)))
	}

	return text
}

func (p player) named(text []byte) []byte {
	places := slices.SortedFunc(slices.Values(p.Places), func(a, b vectorcase.Place) int { return len(b.Name) - len(a.Name) })

	for _, place := range places {
		text = bytes.ReplaceAll(text, []byte(filepath.Join(p.root, place.Name)), []byte("{"+place.Name+"}"))
	}

	return text
}

func compare(name string, expected, got []byte) []string {
	if bytes.Equal(expected, got) {
		return nil
	}

	return []string{fmt.Sprintf("  %s is %q\n  the case expects %q", name, got, expected)}
}
