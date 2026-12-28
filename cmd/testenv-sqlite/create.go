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
	"os"
	"path/filepath"
	"strconv"

	"github.com/alexandremahdhaoui/forge/pkg/engineframework"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/testenvsqlite"
)

func Create(ctx context.Context, input engineframework.CreateInput, spec *Spec) (*engineframework.TestEnvArtifact, error) {
	writer, err := testenvsqlite.DetectWriter()
	if err != nil {
		return nil, err
	}

	return createWith(ctx, input, spec, writer)
}

func createWith(ctx context.Context, input engineframework.CreateInput, spec *Spec, writer testenvsqlite.Writer) (*engineframework.TestEnvArtifact, error) {
	databases, err := databasesOf(input.RootDir, spec)
	if err != nil {
		return nil, err
	}

	artifact := &engineframework.TestEnvArtifact{
		TestID:           input.TestID,
		Files:            map[string]string{},
		Env:              map[string]string{},
		Metadata:         map[string]string{"testenv-sqlite.writer": writer.Name},
		ManagedResources: []string{},
	}

	for _, database := range databases {
		fileName := database.Snake + ".db"
		path := filepath.Join(input.TmpDir, fileName)

		if err := writer.Write(ctx, path, database.Script); err != nil {
			return nil, fmt.Errorf("creating the file of the domain %s: %w", database.Domain, err)
		}

		artifact.Files["sqlite."+database.Snake] = fileName
		artifact.Env[pathEnv(spec, database)] = path

		for _, table := range database.Tables {
			artifact.Metadata["testenv-sqlite."+table.Store.Snake+".rows"] = strconv.Itoa(len(table.Rows))
		}

		if !spec.Keep {
			artifact.ManagedResources = append(artifact.ManagedResources, path)
		}
	}

	return artifact, nil
}

func databasesOf(rootDir string, spec *Spec) ([]testenvsqlite.Database, error) {
	doc, err := os.ReadFile(resolve(rootDir, spec.SpecPath))
	if err != nil {
		return nil, fmt.Errorf("reading the controller file at %s: %w", spec.SpecPath, err)
	}

	var vectors []byte

	if spec.Seed != "" {
		vectors, err = os.ReadFile(resolve(rootDir, spec.Seed))
		if err != nil {
			return nil, fmt.Errorf("reading the vectors file at %s: %w", spec.Seed, err)
		}
	}

	databases, err := testenvsqlite.Plan(doc, spec.Storage, vectors)
	if err != nil {
		return nil, fmt.Errorf("planning the stores of %s: %w", spec.SpecPath, err)
	}

	return databases, nil
}

func pathEnv(spec *Spec, database testenvsqlite.Database) string {
	if name, named := spec.PathEnv[database.Domain]; named && name != "" {
		return name
	}

	return "STORAGE_" + database.Upper + "_PATH"
}

func Delete(_ context.Context, _ engineframework.DeleteInput, _ *Spec) error {
	return nil
}

func resolve(rootDir string, path string) string {
	if filepath.IsAbs(path) || rootDir == "" {
		return path
	}

	return filepath.Join(rootDir, path)
}
