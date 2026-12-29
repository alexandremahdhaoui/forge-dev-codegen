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
	"os"
	"path/filepath"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/reconcilers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
)

const (
	definitionsPlace = "config/crd"
	namespaced       = "Namespaced"
)

type OwnKind struct {
	Kind    string
	Group   string
	Version string
	Plural  string
}

func (k OwnKind) TypesPackage() string { return k.Version + "types" }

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
			Name         string `json:"name"`
			Subresources struct {
				Status *struct{} `json:"status"`
			} `json:"subresources"`
		} `json:"versions"`
	} `json:"spec"`
}

type definitions []definition

func OwnKinds(root string, declared []reconcilers.Reconciler) ([]OwnKind, error) {
	all, err := definitionsOf(root)
	if err != nil {
		return nil, refusal.InAnotherFile(err)
	}

	kinds, mistakes := make([]OwnKind, 0, len(declared)), []error{}

	for i, r := range declared {
		own, err := all.find(r.Object)
		if err != nil {
			mistakes = append(mistakes, refusal.At(err, "reconcilers", i, "object"))
		}

		kinds = append(kinds, own)
	}

	return kinds, errors.Join(mistakes...)
}

func definitionFiles(root string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(definitionsPlace), "*.yaml"))
	if err != nil {
		return nil, fmt.Errorf("listing %s: %w", definitionsPlace, err)
	}

	return files, nil
}

func definitionsOf(root string) (definitions, error) {
	files, err := definitionFiles(root)
	if err != nil {
		return nil, err
	}

	var all definitions

	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", file, err)
		}

		d := definition{}
		if err := yaml12.Decode(content, &d); err != nil {
			return nil, fmt.Errorf("reading %s/%s: %w", definitionsPlace, filepath.Base(file), err)
		}

		if d.Kind == "CustomResourceDefinition" {
			all = append(all, d)
		}
	}

	return all, nil
}

func (all definitions) find(kind string) (OwnKind, error) {
	for _, d := range all {
		if d.Spec.Names.Kind != kind {
			continue
		}

		if d.Spec.Scope != namespaced {
			return OwnKind{}, fmt.Errorf("the kind %s has the scope %s, and reconciler-go fills a program for the scope %s only", kind, d.Spec.Scope, namespaced)
		}

		if len(d.Spec.Versions) != 1 {
			return OwnKind{}, fmt.Errorf("the kind %s has %d versions, and the types of a cell hold one version", kind, len(d.Spec.Versions))
		}

		if d.Spec.Versions[0].Subresources.Status == nil {
			return OwnKind{}, fmt.Errorf("the kind %s has no subresource status, so no run can write the condition Ready. Repair: write +kubebuilder:subresource:status above the type %s and run controller-gen", kind, kind)
		}

		return OwnKind{Kind: kind, Group: d.Spec.Group, Version: d.Spec.Versions[0].Name, Plural: d.Spec.Names.Plural}, nil
	}

	return OwnKind{}, fmt.Errorf("%s holds no CustomResourceDefinition of the kind %s", definitionsPlace, kind)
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
