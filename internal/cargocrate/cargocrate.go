package cargocrate

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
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
	ManifestPath   string              `json:"manifest_path"`
	Dependencies   []Dependency        `json:"dependencies"`
	Features       map[string][]string `json:"features"`
	Targets        []Target            `json:"targets"`
	BuildDirectory string              `json:"-"`
	WorkspaceRoot  string              `json:"-"`
}

func (c Crate) Directory() string {
	return filepath.Dir(c.ManifestPath)
}

type Target struct {
	Kinds  []string `json:"kind"`
	Source string   `json:"src_path"`
}

func (t Target) isLibrary() bool {
	return !slices.ContainsFunc(t.Kinds, func(kind string) bool {
		return slices.Contains([]string{"bench", "bin", "custom-build", "example", "test"}, kind)
	})
}

func (c Crate) LibraryRoot() string {
	for _, target := range c.Targets {
		if !target.isLibrary() {
			continue
		}

		if relative, err := filepath.Rel(c.Directory(), target.Source); err == nil {
			return filepath.ToSlash(relative)
		}

		return target.Source
	}

	return ""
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
		BuildDirectory  string  `json:"build_directory"`
		WorkspaceRoot   string  `json:"workspace_root"`
	}
	if err := json.Unmarshal(out, &metadata); err != nil {
		return Crate{}, fmt.Errorf("parsing the answer of cargo metadata for %q: %w", rootDir, err)
	}

	buildDirectory := cmp.Or(metadata.BuildDirectory, metadata.TargetDirectory)

	for _, found := range metadata.Packages {
		if found.ManifestPath == filepath.Join(root, "Cargo.toml") {
			found.BuildDirectory = buildDirectory
			found.WorkspaceRoot = metadata.WorkspaceRoot

			return found, nil
		}
	}

	return Crate{BuildDirectory: buildDirectory}, nil
}
