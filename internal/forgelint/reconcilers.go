package forgelint

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/reconcilergo"
)

func checkReconcilers(rootDir string) ([]Finding, error) {
	cellDir := filepath.Join(rootDir, filepath.FromSlash(reconcilergo.CellDirectory))

	declared, err := os.ReadFile(filepath.Join(cellDir, "forge-dev.yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("reading the cell of the reconcilers: %w", err)
	}

	cell := struct {
		Kind   string `json:"kind"`
		Wiring struct {
			SpecPath string `json:"specPath"`
		} `json:"wiring"`
	}{}
	if err := yaml.Unmarshal(declared, &cell); err != nil {
		return nil, fmt.Errorf("parsing the cell of the reconcilers: %w", err)
	}

	if cell.Kind != reconcilergo.CellKind {
		return nil, nil
	}

	file := filepath.Join(cellDir, filepath.FromSlash(cell.Wiring.SpecPath))

	document, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("reading the declaration of the reconcilers: %w", err)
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
