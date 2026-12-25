package forgelint

import (
	"fmt"
	"os"
	"path/filepath"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/reconcilergo"
)

func checkReconcilers(rootDir string) ([]Finding, error) {
	cells, err := filepath.Glob(filepath.Join(rootDir, filepath.FromSlash(reconcilergo.CellDirectories), "forge-dev.yaml"))
	if err != nil {
		return nil, fmt.Errorf("listing the controllers of %q: %w", rootDir, err)
	}

	var findings []Finding

	for _, cell := range cells {
		found, err := checkReconcilerCell(rootDir, cell)
		if err != nil {
			return nil, fmt.Errorf("checking the reconcilers of %s: %w", cell, err)
		}

		findings = append(findings, found...)
	}

	return findings, nil
}

func checkReconcilerCell(rootDir, declaration string) ([]Finding, error) {
	declared, err := os.ReadFile(declaration)
	if err != nil {
		return nil, fmt.Errorf("reading the cell: %w", err)
	}

	cell := struct {
		Kind   string `json:"kind"`
		Wiring struct {
			SpecPath string `json:"specPath"`
		} `json:"wiring"`
	}{}
	if err := yaml.Unmarshal(declared, &cell); err != nil {
		return nil, fmt.Errorf("parsing the cell: %w", err)
	}

	if cell.Kind != reconcilergo.CellKind {
		return nil, nil
	}

	file := filepath.Join(filepath.Dir(declaration), filepath.FromSlash(cell.Wiring.SpecPath))

	document, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("reading the declaration: %w", err)
	}

	place, err := filepath.Rel(rootDir, file)
	if err != nil {
		return nil, fmt.Errorf("finding the place of %q: %w", file, err)
	}

	_, wrong := reconcilergo.Check(filepath.ToSlash(place), document)
	findings := make([]Finding, 0, len(wrong))

	for _, one := range wrong {
		findings = append(findings, Finding{Rule: "forge-lint-reconcilers", Path: one.Place(), Message: one.Message()})
	}

	return findings, nil
}
