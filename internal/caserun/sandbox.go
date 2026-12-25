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
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

const (
	insideOfTheSandbox = "play-one-case-inside-of-the-sandbox"

	placeOfTheTool   = "/run/tool"
	placeOfTheRunner = "/run/runner"
	temporary        = "/tmp"
	umask            = 0o022
	exitOfARefusal   = 2
)

type job struct {
	Tool           string             `json:"tool"`
	Places         []vectorcase.Place `json:"places"`
	StateDir       string             `json:"stateDir"`
	KeepsRecord    bool               `json:"keepsRecord"`
	Undeclared     []string           `json:"undeclared"`
	StepLimit      time.Duration      `json:"stepLimit"`
	ModeOfANewFile uint32             `json:"modeOfANewFile"`
	Runs           []run              `json:"runs"`
}

type run struct {
	Case    string            `json:"case"`
	Files   []file            `json:"files"`
	Words   []string          `json:"words"`
	Stdin   string            `json:"stdin"`
	Stdout  string            `json:"stdout"`
	Stderr  string            `json:"stderr"`
	Exit    int               `json:"exit"`
	Changed []change          `json:"changed"`
	Modes   map[string]uint32 `json:"modes"`
	Editor  []vectorcase.Step `json:"editor"`
}

type file struct {
	Path string `json:"path"`
	Text []byte `json:"text"`
}

type change struct {
	Path string `json:"path"`
	Text []byte `json:"text"`
	Gone bool   `json:"gone"`
}

func init() {
	if len(os.Args) == 2 && os.Args[1] == insideOfTheSandbox {
		os.Exit(playInside(os.Stdin, os.Stdout, os.Stderr))
	}
}

func sandboxOf(tool, runner string, open ...string) []string {
	closed := []string{
		"--unshare-all", "--die-with-parent", "--new-session", "--clearenv",
		"--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc",
		"--tmpfs", "/home", "--tmpfs", "/root", "--tmpfs", "/mnt", "--tmpfs", "/run", "--tmpfs", temporary,
		"--ro-bind", tool, filepath.Join(placeOfTheTool, filepath.Base(tool)), "--ro-bind", runner, placeOfTheRunner,
	}
	readOnly := []string{
		"--remount-ro", "/home", "--remount-ro", "/root", "--remount-ro", "/mnt", "--remount-ro", "/run", "--remount-ro", "/dev",
		"--chdir", temporary,
	}

	return slices.Concat(closed, open, readOnly)
}

func playInANewSandbox(ctx context.Context, tool string, j job, open ...string) ([]string, error) {
	runner, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("finding the program of the runner: %w", err)
	}

	j.Tool = filepath.Join(placeOfTheTool, filepath.Base(tool))

	asked, err := json.Marshal(j)
	if err != nil {
		return nil, fmt.Errorf("writing the case for the sandbox: %w", err)
	}

	var stdout, stderr bytes.Buffer

	sandbox := exec.CommandContext(ctx, "bwrap", append(sandboxOf(tool, runner, open...), placeOfTheRunner, insideOfTheSandbox)...)
	sandbox.Stdin, sandbox.Stdout, sandbox.Stderr = bytes.NewReader(asked), &stdout, &stderr

	if err := sandbox.Run(); err != nil {
		return nil, fmt.Errorf("starting the sandbox: %w: %s", err, strings.TrimSpace(stderr.String()))
	}

	var reasons []string
	if err := json.Unmarshal(stdout.Bytes(), &reasons); err != nil {
		return nil, fmt.Errorf("reading the answer of the sandbox: %w", err)
	}

	return reasons, nil
}

func playInside(stdin io.Reader, stdout, stderr io.Writer) int {
	syscall.Umask(umask)

	reasons, err := answerInside(stdin)
	if err == nil {
		err = json.NewEncoder(stdout).Encode(reasons)
	}

	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitOfARefusal
	}

	return 0
}

func answerInside(stdin io.Reader) ([]string, error) {
	if err := checkSandbox(); err != nil {
		return nil, err
	}

	var j job
	if err := json.NewDecoder(stdin).Decode(&j); err != nil {
		return nil, fmt.Errorf("reading the case: %w", err)
	}

	return j.play()
}

func checkSandbox() error {
	homes, err := homesOfTheUser()
	if err != nil {
		return err
	}

	for _, home := range homes {
		if holdsAnEntry(home) {
			return fmt.Errorf("the directory %s is in reach of the sandbox", home)
		}
	}

	for _, place := range []string{"/mnt", "/run/WSL"} {
		if holdsAnEntry(place) {
			return fmt.Errorf("%s is in reach of the sandbox and leads to Windows programs", place)
		}
	}

	devices, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return fmt.Errorf("reading the network devices: %w", err)
	}

	for _, line := range strings.Split(strings.TrimSpace(string(devices)), "\n")[2:] {
		device, _, _ := strings.Cut(line, ":")
		if device = strings.TrimSpace(device); device != "lo" {
			return fmt.Errorf("the network device %s is in reach of the sandbox", device)
		}
	}

	return checkMounts()
}

func checkMounts() error {
	const place, options = 4, 5

	text, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return fmt.Errorf("reading the mounts: %w", err)
	}

	mounts := [][]string{}
	for line := range strings.Lines(string(text)) {
		mounts = append(mounts, strings.Fields(line))
	}

	for number, mount := range mounts {
		at := mount[place]
		expected := at == temporary || isBelow(at, "/proc") || (isBelow(at, "/dev") && at != "/dev")
		covered := slices.ContainsFunc(mounts[number+1:], func(later []string) bool { return isBelow(at, later[place]) })
		writable := slices.Contains(strings.Split(mount[options], ","), "rw")

		if writable && !expected && !covered {
			return fmt.Errorf("a run can write to %s, and no case would see the change", at)
		}
	}

	return nil
}

func isBelow(path, directory string) bool {
	return path == directory || strings.HasPrefix(path, strings.TrimSuffix(directory, "/")+"/")
}

func homesOfTheUser() ([]string, error) {
	const user, home = 2, 5

	users, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return nil, fmt.Errorf("reading the users: %w", err)
	}

	homes := []string{"/home", "/root"}

	for line := range strings.Lines(string(users)) {
		fields := strings.Split(line, ":")
		if len(fields) > home && fields[user] == strconv.Itoa(os.Getuid()) {
			homes = append(homes, fields[home])
		}
	}

	return homes, nil
}

func holdsAnEntry(directory string) bool {
	entries, err := os.ReadDir(directory)

	return err == nil && len(entries) > 0
}
