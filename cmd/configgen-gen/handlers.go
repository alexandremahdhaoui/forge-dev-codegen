package main

import (
	"context"
	"fmt"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/spectext"
)

func NewHandlers() Handlers {
	return Handlers{
		Generate: func(_ context.Context, input GenerateInput) (*GenerateOutput, error) {
			if err := spectext.RefuseDirectionChange(input); err != nil {
				return nil, fmt.Errorf("reading the texts of %q: %w", input.Name, err)
			}

			binary, err := configgen.FromOpenAPI([]byte(input.OpenapiSpec), input.Name)
			if err != nil {
				return nil, fmt.Errorf("deriving config keys for %q from the spec in %q: %w", input.Name, input.SrcDir, err)
			}

			pkg := input.PackageName
			if pkg == "" {
				pkg = "main"
			}

			file, err := configgen.Emit(input.Language, pkg, binary)
			if err != nil {
				return nil, fmt.Errorf("emitting config for %q: %w", input.Name, err)
			}

			return &GenerateOutput{
				Files: []GeneratedFile{{Path: file.Path, Content: file.Content}},
			}, nil
		},
	}
}
