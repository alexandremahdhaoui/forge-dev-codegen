package main

import (
	"context"
	"fmt"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/reconcilergo"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/spectext"
)

func NewHandlers() Handlers {
	return Handlers{
		Generate: func(_ context.Context, input GenerateInput) (*GenerateOutput, error) {
			if err := spectext.RefuseDirectionChange(input); err != nil {
				return nil, fmt.Errorf("reading the texts of %q: %w", input.Name, err)
			}

			if input.Kind != reconcilergo.CellKind {
				return nil, fmt.Errorf("emitting %q: reconciler-go fills the reconciler cell only", input.Kind)
			}

			if input.Language != "" && input.Language != "go" {
				return nil, fmt.Errorf("emitting for %q: reconciler-go generates go only", input.Language)
			}

			if len(input.Layout) > 0 {
				return nil, fmt.Errorf("emitting the reconcilers of %q: the cell has no key layout, controllers.yaml carries every choice", input.Name)
			}

			if input.WiringSpec == "" {
				return nil, fmt.Errorf("emitting the reconcilers of %q: the model carries no controllers.yaml, name it under wiring.specPath", input.Name)
			}

			files, err := reconcilergo.Generate([]byte(input.WiringSpec), reconcilergo.Options{SrcDir: input.SrcDir})
			if err != nil {
				return nil, fmt.Errorf("emitting the reconcilers of %q: %w", input.Name, err)
			}

			out := make([]GeneratedFile, 0, len(files))
			for _, f := range files {
				out = append(out, GeneratedFile{Path: f.Path, Content: f.Content})
			}

			return &GenerateOutput{Files: out}, nil
		},
	}
}
