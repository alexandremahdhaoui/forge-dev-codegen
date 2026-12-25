package main

import (
	"context"
	"fmt"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cellreads"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/chartgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/spectext"
)

func NewHandlers() Handlers {
	return Handlers{
		Generate: func(_ context.Context, input GenerateInput) (*GenerateOutput, error) {
			if err := spectext.RefuseDirectionChange(input); err != nil {
				return nil, fmt.Errorf("reading the texts of %q: %w", input.Name, err)
			}

			if input.Kind != "chart" {
				return nil, fmt.Errorf("emitting %q: chart-gen fills the chart cell only", input.Kind)
			}

			files, err := chartgen.Generate(chartgen.Options{
				OpenapiSpec: []byte(input.OpenapiSpec),
				SrcDir:      input.SrcDir,
			})
			if err != nil {
				return nil, fmt.Errorf("emitting the chart of %q: %w", input.Name, err)
			}

			out := make([]GeneratedFile, 0, len(files))
			for _, f := range files {
				out = append(out, GeneratedFile{Path: f.Path, Content: f.Content})
			}

			reads, err := cellreads.OfChart(input.SrcDir)
			if err != nil {
				return nil, fmt.Errorf("emitting the chart of %q: %w", input.Name, err)
			}

			return &GenerateOutput{Files: out, Reads: reads}, nil
		},
	}
}
