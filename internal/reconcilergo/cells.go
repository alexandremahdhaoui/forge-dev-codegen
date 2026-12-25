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

package reconcilergo

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/gomodule"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/reconcilers"
)

const (
	Place       = "internal/controller/" + PackageName
	PackageName = "reconcilercontroller"

	cellFile = "forge-dev.yaml"
)

func rootOf(srcDir string) (string, error) {
	directory, err := filepath.Abs(srcDir)
	if err != nil {
		return "", fmt.Errorf("finding the root of the cell %q: %w", srcDir, err)
	}

	root, inPlace := strings.CutSuffix(filepath.ToSlash(directory), "/"+Place)
	if !inPlace {
		return "", fmt.Errorf("this generator fills the directory %s of a program and not %s", Place, srcDir)
	}

	return filepath.FromSlash(root), nil
}

func CheckProgram(root string) (files []string, findings []reconcilers.Finding, err error) {
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(Place), cellFile)); errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	} else if err != nil {
		return nil, nil, fmt.Errorf("looking for the cell %s: %w", Place, err)
	}

	document, err := os.ReadFile(filepath.Join(root, specFile))
	if err != nil {
		return nil, nil, fmt.Errorf("reading the declaration of %s: %w", Place, err)
	}

	declared, findings := reconcilers.Check(specFile, document)
	for _, r := range declared {
		files = append(files, Place+"/"+filePrefix+strings.ToLower(r.Object+r.Name)+reconcilerSuffix)
	}

	return files, findings, nil
}

func FilesOf(srcDir string) ([]string, error) {
	root, err := rootOf(srcDir)
	if err != nil {
		return nil, err
	}

	definitions, err := definitionFiles(root)
	if err != nil {
		return nil, err
	}

	return append(definitions, filepath.Join(root, gomodule.File)), nil
}
