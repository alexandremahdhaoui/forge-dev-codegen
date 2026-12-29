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

package hexrust

import (
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/storeddl"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type schemaView struct {
	Constant string
	Text     string
}

func schemaConstant(domain string) string { return "SCHEMA_OF_" + rustname.Upper(domain) }

func schemasOf(spec controllers.Spec) []schemaView {
	schemas := []schemaView{}

	for _, domain := range spec.Domains() {
		if slices.Contains(domain.Kinds, controllers.AdapterSqlite) {
			schemas = append(schemas, schemaView{Constant: schemaConstant(domain.Name), Text: storeddl.SchemaOf(spec, domain)})
		}
	}

	return schemas
}
