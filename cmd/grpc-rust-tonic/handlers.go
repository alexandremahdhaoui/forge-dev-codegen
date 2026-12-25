// Copyright 2024 Alexandre Mahdhaoui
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

package main

import (
	"context"
	"fmt"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cellreads"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/grpcrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/spectext"
)

func NewHandlers() Handlers {
	return Handlers{
		Generate: func(_ context.Context, input GenerateInput) (*GenerateOutput, error) {
			if err := spectext.RefuseDirectionChange(input); err != nil {
				return nil, fmt.Errorf("reading the texts of %q: %w", input.Name, err)
			}

			if input.Kind != "grpc" {
				return nil, fmt.Errorf("emitting %q: grpc-rust-tonic fills the grpc cell only", input.Kind)
			}

			if input.Language != "" && input.Language != "rust" {
				return nil, fmt.Errorf("emitting for %q: grpc-rust-tonic generates rust only", input.Language)
			}

			files, err := grpcrust.Generate([]byte(input.ProtoSpec), grpcrust.Options{SrcDir: input.SrcDir, Layout: input.Layout})
			if err != nil {
				return nil, fmt.Errorf("emitting the grpc cell of %q: %w", input.Name, err)
			}

			out := make([]GeneratedFile, 0, len(files))
			for _, f := range files {
				out = append(out, GeneratedFile{Path: f.Path, Content: f.Content})
			}

			reads, err := cellreads.OfCell(input.SrcDir)
			if err != nil {
				return nil, fmt.Errorf("emitting the grpc cell of %q: %w", input.Name, err)
			}

			return &GenerateOutput{Files: out, Manifest: true, Reads: reads}, nil
		},
	}
}
