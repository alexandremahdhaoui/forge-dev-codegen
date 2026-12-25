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

package goldenpath

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/generatedfile"
)

type Finding struct {
	Rule    string
	Path    string
	Message string
}

type Options struct {
	Layout             string
	RootDir            string
	CratesOfEveryLayer []string
}

const (
	LayoutGo   = "go"
	LayoutRust = "rust"
)

const LayoutRustCoreApp = "rust-core-app"

func Check(opts Options) ([]Finding, error) {
	rootDir := opts.RootDir
	if rootDir == "" {
		rootDir = "."
	}

	switch opts.Layout {
	case LayoutGo:
		return checkGo(rootDir)
	case LayoutRust, LayoutRustCoreApp:
		return checkRust(rootDir, opts.CratesOfEveryLayer)
	default:
		return nil, fmt.Errorf(
			"unknown layout %q: must be %q, %q or %q",
			opts.Layout,
			LayoutGo,
			LayoutRust,
			LayoutRustCoreApp,
		)
	}
}

func checkGo(rootDir string) ([]Finding, error) {
	var findings []Finding

	for _, dir := range []string{"internal/adapter", "internal/controller", "internal/driver"} {
		if !dirExists(filepath.Join(rootDir, dir)) {
			findings = append(findings, Finding{
				Rule:    "go-layout",
				Path:    dir,
				Message: fmt.Sprintf("missing required directory %q", dir),
			})
		}
	}

	driverImportsAdapter, err := filesImporting(filepath.Join(rootDir, "internal/driver"), []string{"internal/adapter"})
	if err != nil {
		return nil, err
	}
	for _, f := range driverImportsAdapter {
		findings = append(findings, Finding{
			Rule:    "go-driver-imports-adapter",
			Path:    f,
			Message: "a driver file imports an adapter package",
		})
	}

	adapterImportsAdapter, err := adapterImportsAnotherAdapter(filepath.Join(rootDir, "internal/adapter"))
	if err != nil {
		return nil, err
	}
	findings = append(findings, adapterImportsAdapter...)

	return findings, nil
}

func adapterImportsAnotherAdapter(adapterDir string) ([]Finding, error) {
	var findings []Finding

	if !dirExists(adapterDir) {
		return findings, nil
	}

	entries, err := os.ReadDir(adapterDir)
	if err != nil {
		return nil, fmt.Errorf("reading %q: %w", adapterDir, err)
	}

	var subPackages []string
	for _, e := range entries {
		if e.IsDir() {
			subPackages = append(subPackages, e.Name())
		}
	}

	err = filepath.Walk(adapterDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}

		content, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("reading %q: %w", path, err)
		}

		ownPackage := filepath.Base(filepath.Dir(path))
		for _, pkg := range subPackages {
			if pkg == ownPackage {
				continue
			}
			marker := "internal/adapter/" + pkg
			if strings.Contains(string(content), marker) {
				findings = append(findings, Finding{
					Rule:    "go-adapter-imports-adapter",
					Path:    path,
					Message: fmt.Sprintf("imports another adapter package %q", pkg),
				})
			}
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walking %q: %w", adapterDir, err)
	}

	return findings, nil
}

func isGenerated(path string) (bool, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return false, fmt.Errorf("reading %q: %w", path, err)
	}

	return generatedfile.Is(path, string(content)), nil
}

func treeHasRust(dir string) (bool, error) {
	found := false

	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() && strings.HasSuffix(path, ".rs") {
			found = true
		}
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("walking %q: %w", dir, err)
	}

	return found, nil
}

func treeHasZzGenerated(dir string) (bool, error) {
	found := false
	if !dirExists(dir) {
		return false, nil
	}

	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || found {
			return nil
		}

		found, err = isGenerated(path)

		return err
	})
	if err != nil {
		return false, fmt.Errorf("walking %q: %w", dir, err)
	}

	return found, nil
}

func filesImporting(dir string, forbiddenSubstrings []string) ([]string, error) {
	var matches []string
	if !dirExists(dir) {
		return matches, nil
	}

	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("reading %q: %w", path, err)
		}
		for _, s := range forbiddenSubstrings {
			if strings.Contains(string(content), s) {
				matches = append(matches, path)
				break
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walking %q: %w", dir, err)
	}

	return matches, nil
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
