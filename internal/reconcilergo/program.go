package reconcilergo

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"sigs.k8s.io/yaml"
)

const (
	moduleFile       = "go.mod"
	definitionsPlace = "config/crd"
	namespaced       = "Namespaced"
)

type ownKind struct {
	Kind    string
	Group   string
	Version string
	Plural  string
}

type childKind struct {
	Kind        string
	Group       string
	Plural      string
	Alias       string
	Path        string
	ApplyAlias  string
	ApplyConfig string
}

type definition struct {
	Kind string `json:"kind"`
	Spec struct {
		Group string `json:"group"`
		Scope string `json:"scope"`
		Names struct {
			Kind   string `json:"kind"`
			Plural string `json:"plural"`
		} `json:"names"`
		Versions []struct {
			Name string `json:"name"`
		} `json:"versions"`
	} `json:"spec"`
}

type definitions []definition

func rootOf(srcDir string) (string, error) {
	cell, err := filepath.Abs(srcDir)
	if err != nil {
		return "", fmt.Errorf("finding the root of the cell %q: %w", srcDir, err)
	}

	root := filepath.Dir(filepath.Dir(cell))
	if filepath.Join(root, filepath.FromSlash(CellDirectory)) != cell {
		return "", fmt.Errorf("this generator fills the directory %s of a program and not %s", CellDirectory, srcDir)
	}

	return root, nil
}

func moduleOf(root string) (string, error) {
	content, err := os.ReadFile(filepath.Join(root, moduleFile))
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%s has no %s, the file stands beside %s", root, moduleFile, specFile)
	}

	if err != nil {
		return "", fmt.Errorf("reading %s: %w", moduleFile, err)
	}

	for line := range strings.Lines(string(content)) {
		if words := strings.Fields(line); len(words) > 1 && words[0] == "module" {
			return strings.Trim(words[1], `"`), nil
		}
	}

	return "", fmt.Errorf("%s names no module", moduleFile)
}

func ownKinds(root string) (definitions, error) {
	files, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(definitionsPlace), "*.yaml"))
	if err != nil {
		return nil, fmt.Errorf("listing %s: %w", definitionsPlace, err)
	}

	var all definitions

	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", file, err)
		}

		d := definition{}
		if err := yaml.Unmarshal(content, &d); err != nil {
			return nil, fmt.Errorf("reading %s/%s: %w", definitionsPlace, filepath.Base(file), err)
		}

		if d.Kind == "CustomResourceDefinition" {
			all = append(all, d)
		}
	}

	return all, nil
}

func (all definitions) find(kind string) (ownKind, error) {
	for _, d := range all {
		if d.Spec.Names.Kind != kind {
			continue
		}

		if d.Spec.Scope != namespaced {
			return ownKind{}, fmt.Errorf("the kind %s has the scope %s, and reconciler-go fills a program for the scope %s only", kind, d.Spec.Scope, namespaced)
		}

		if len(d.Spec.Versions) != 1 {
			return ownKind{}, fmt.Errorf("the kind %s has %d versions, and %s holds the types of one version", kind, len(d.Spec.Versions), typesPlace)
		}

		return ownKind{Kind: kind, Group: d.Spec.Group, Version: d.Spec.Versions[0].Name, Plural: d.Spec.Names.Plural}, nil
	}

	return ownKind{}, fmt.Errorf("%s holds no CustomResourceDefinition of the kind %s", definitionsPlace, kind)
}

func childOf(apiVersion, kind string) childKind {
	group, version, inGroup := strings.Cut(apiVersion, "/")
	if !inGroup {
		group, version = "", apiVersion
	}

	directory := "core"
	if inGroup {
		directory, _, _ = strings.Cut(group, ".")
	}

	return childKind{
		Kind:        kind,
		Group:       group,
		Plural:      pluralOf(kind),
		Alias:       directory + version,
		Path:        "k8s.io/api/" + directory + "/" + version,
		ApplyAlias:  "apply" + directory + version,
		ApplyConfig: "k8s.io/client-go/applyconfigurations/" + directory + "/" + version,
	}
}

func pluralOf(kind string) string {
	singular := strings.ToLower(kind)

	switch {
	case strings.HasSuffix(singular, "endpoints"):
		return singular
	case strings.HasSuffix(singular, "s"):
		return singular + "es"
	case strings.HasSuffix(singular, "y"):
		return strings.TrimSuffix(singular, "y") + "ies"
	}

	return singular + "s"
}
