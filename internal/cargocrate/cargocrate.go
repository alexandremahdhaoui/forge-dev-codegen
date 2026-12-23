package cargocrate

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
)

type Dependency struct {
	Name     string `json:"name"`
	Rename   string `json:"rename"`
	Kind     string `json:"kind"`
	Optional bool   `json:"optional"`
}

type Crate struct {
	ManifestPath    string              `json:"manifest_path"`
	Dependencies    []Dependency        `json:"dependencies"`
	Features        map[string][]string `json:"features"`
	TargetDirectory string              `json:"-"`
}

func (c Crate) IsPackage() bool {
	return c.ManifestPath != ""
}

func (c Crate) HasLayers() bool {
	_, layered := c.Features[rustlayers.Name(rustlayers.Port)]

	return layered
}

func Read(ctx context.Context, rootDir string) (Crate, error) {
	root, err := filepath.Abs(rootDir)
	if err != nil {
		return Crate{}, fmt.Errorf("resolving %q: %w", rootDir, err)
	}

	if root, err = filepath.EvalSymlinks(root); err != nil {
		return Crate{}, fmt.Errorf("resolving %q: %w", rootDir, err)
	}

	var stderr strings.Builder

	command := exec.CommandContext(ctx, "cargo", "metadata", "--no-deps", "--format-version", "1", "--offline")
	command.Dir = root
	command.Stderr = &stderr

	out, err := command.Output()
	if err != nil {
		return Crate{}, fmt.Errorf("reading Cargo.toml of %q with cargo metadata: %w: %s", rootDir, err, strings.TrimSpace(stderr.String()))
	}

	var metadata struct {
		Packages        []Crate `json:"packages"`
		TargetDirectory string  `json:"target_directory"`
	}
	if err := json.Unmarshal(out, &metadata); err != nil {
		return Crate{}, fmt.Errorf("parsing the answer of cargo metadata for %q: %w", rootDir, err)
	}

	for _, found := range metadata.Packages {
		if found.ManifestPath == filepath.Join(root, "Cargo.toml") {
			found.TargetDirectory = metadata.TargetDirectory

			return found, nil
		}
	}

	return Crate{TargetDirectory: metadata.TargetDirectory}, nil
}
