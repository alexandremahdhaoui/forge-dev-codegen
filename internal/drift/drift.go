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

package drift

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/alexandremahdhaoui/forge/pkg/toolresolver"
)

const (
	Rewritten = "rewritten"
	Written   = "written"
	Removed   = "removed"

	forgeName   = "forge"
	forgeModule = "github.com/alexandremahdhaoui/forge/cmd/forge"

	gitDirectoryVariable = "GIT_DIR"
	gitWorkTreeVariable  = "GIT_WORK_TREE"
)

type Options struct {
	RootDir string
	Forge   Forge
}

type Finding struct {
	Path   string
	Change string
}

type Forge struct {
	Argv    []string
	Source  string
	Version string
}

func (f Forge) String() string {
	return strings.TrimSpace(fmt.Sprintf("%s forge %q %s", f.Source, strings.Join(f.Argv, " "), f.Version))
}

type Comparison struct {
	Findings []Finding
	Forge    Forge
}

func Check(opts Options) (Comparison, error) {
	root, err := absoluteRoot(opts.RootDir)
	if err != nil {
		return Comparison{}, err
	}

	leave, err := enterAlone(root)
	if err != nil {
		return Comparison{}, err
	}

	defer leave()

	before, err := snapshot(root)
	if err != nil {
		return Comparison{}, err
	}

	if err := runForgeBuild(root, opts.Forge); err != nil {
		return Comparison{}, err
	}

	after, err := snapshot(root)
	if err != nil {
		return Comparison{}, err
	}

	return Comparison{Findings: Compare(before, after), Forge: opts.Forge}, nil
}

func ForgeThatRebuilds() (Forge, error) {
	return ResolveForge(toolresolver.DepVersion(forgeModule))
}

func ResolveForge(builtAgainst string) (Forge, error) {
	if builtAgainst == "" {
		return Forge{
			Argv:   []string{"go", "run", forgeModule},
			Source: toolresolver.SourceWorkspace,
		}, nil
	}

	neverTheForgeOfThisGate := func(string) string { return "" }

	invocation, err := toolresolver.Resolver{PinVersion: neverTheForgeOfThisGate}.Resolve(
		toolresolver.Ref{Name: forgeName, Module: forgeModule})
	if err != nil {
		return Forge{}, fmt.Errorf("resolving the forge that rebuilds: %w", err)
	}

	resolved := Forge{
		Argv:   append([]string{invocation.Path}, invocation.Args...),
		Source: invocation.Source,
	}

	resolved.Version, err = askForgeItsVersion(resolved)
	if err != nil {
		return Forge{}, err
	}

	return resolved, nil
}

func askForgeItsVersion(candidate Forge) (string, error) {
	spelled := strings.Join(candidate.Argv, " ")

	outsideAnyRepository, err := os.MkdirTemp("", "generated-drift-version-")
	if err != nil {
		return "", fmt.Errorf("making an empty directory to ask the %s forge %q for its version: %w",
			candidate.Source, spelled, err)
	}

	defer func() { _ = os.RemoveAll(outsideAnyRepository) }()

	cmd := exec.Command(candidate.Argv[0], append(append([]string{}, candidate.Argv[1:]...), "version")...)
	cmd.Dir = outsideAnyRepository
	cmd.Env = append(
		withoutTheGitRepositoryTheCallerExported(os.Environ()),
		"GIT_CEILING_DIRECTORIES="+filepath.Dir(outsideAnyRepository))

	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("asking the %s forge %q for its version: %w: %s",
			candidate.Source, spelled, err, strings.TrimSpace(string(out)))
	}

	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[0] == forgeName && fields[1] == "version" {
			return fields[2], nil
		}
	}

	return "", fmt.Errorf("the %s forge %q names no version, it answered: %s",
		candidate.Source, spelled, strings.TrimSpace(string(out)))
}

func withoutTheGitRepositoryTheCallerExported(environment []string) []string {
	kept := make([]string, 0, len(environment))

	for _, entry := range environment {
		name, _, _ := strings.Cut(entry, "=")

		if name == gitDirectoryVariable || name == gitWorkTreeVariable {
			continue
		}

		kept = append(kept, entry)
	}

	return kept
}

func Compare(before, after map[string]string) []Finding {
	findings := make([]Finding, 0)

	for path, afterDigest := range after {
		beforeDigest, known := before[path]

		switch {
		case !known:
			findings = append(findings, Finding{Path: path, Change: Written})
		case beforeDigest != afterDigest:
			findings = append(findings, Finding{Path: path, Change: Rewritten})
		}
	}

	for path := range before {
		if _, still := after[path]; !still {
			findings = append(findings, Finding{Path: path, Change: Removed})
		}
	}

	sort.Slice(findings, func(i, j int) bool { return findings[i].Path < findings[j].Path })

	return findings
}

func absoluteRoot(rootDir string) (string, error) {
	if rootDir == "" {
		rootDir = "."
	}

	root, err := filepath.Abs(rootDir)
	if err != nil {
		return "", fmt.Errorf("resolving the root directory %q: %w", rootDir, err)
	}

	return root, nil
}

func enterAlone(root string) (leave func(), err error) {
	directory, err := os.Open(root)
	if err != nil {
		return nil, fmt.Errorf("opening the root directory %q: %w", root, err)
	}

	err = syscall.Flock(int(directory.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == nil {
		return func() { _ = directory.Close() }, nil
	}

	_ = directory.Close()

	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil, fmt.Errorf("another run of generated-drift works in %q. wait for its result, then run the stage again", root)
	}

	return nil, fmt.Errorf("locking the root directory %q: %w", root, err)
}

func runForgeBuild(root string, rebuilder Forge) error {
	cmd := exec.Command(rebuilder.Argv[0], append(append([]string{}, rebuilder.Argv[1:]...), "build")...)
	cmd.Dir = root

	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("running forge build in %q with the %s: %w: %s",
			root, rebuilder, err, strings.TrimSpace(string(out)))
	}

	return nil
}

func snapshot(root string) (map[string]string, error) {
	cmd := exec.Command("git", "ls-files", "--cached", "--others", "--exclude-standard", "-z")
	cmd.Dir = root

	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("listing the files git shows in %q: %w", root, err)
	}

	files := map[string]string{}

	for _, name := range strings.Split(string(out), "\x00") {
		if name == "" {
			continue
		}

		digest, err := digestFile(filepath.Join(root, name))
		if err != nil {
			return nil, err
		}

		if digest == "" {
			continue
		}

		files[name] = digest
	}

	return files, nil
}

func digestFile(path string) (string, error) {
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return "", nil
	}

	if err != nil {
		return "", fmt.Errorf("opening %q to digest it: %w", path, err)
	}

	defer func() { _ = file.Close() }()

	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return "", fmt.Errorf("digesting %q: %w", path, err)
	}

	return hex.EncodeToString(sum.Sum(nil)), nil
}
