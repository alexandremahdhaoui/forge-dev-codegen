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

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
