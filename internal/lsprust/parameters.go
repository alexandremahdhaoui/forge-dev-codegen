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

package lsprust

import (
	"fmt"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
)

type parameterView struct {
	Name  string
	Ident string
	Type  string
}

type onlyType controllers.Type

func (t onlyType) Type(string) (controllers.Type, bool) { return controllers.Type(t), true }

func isOfTheDocument(f controllers.Field) bool {
	return slices.ContainsFunc(document, func(s wire.Source) bool { return s.Ident == f.Ident })
}

func argumentOf(input controllers.Type, program controllers.Spec, converter *wire.Converter, fault func(string) string) (string, error) {
	sent := input
	sent.Fields = slices.DeleteFunc(slices.Clone(input.Fields), func(f controllers.Field) bool { return !isOfTheDocument(f) })

	fields, err := (&wire.Converter{Program: onlyType(sent)}).Input(document, input.Name, nil, fault)
	if err != nil {
		return "", err
	}

	for _, f := range input.Fields {
		if isOfTheDocument(f) {
			continue
		}

		if f.Secret {
			return "", fmt.Errorf("%s.%s is a secret, and a message or a log of the language server could show the secret, remove the field", input.Name, f.Name)
		}

		code := "self.parameters." + f.Ident
		if !program.IsCopy(f.Shape) {
			code += ".clone()"
		}

		fields = append(fields, wire.Assignment{Ident: f.Ident, Code: code})
	}

	return wire.Literal(converter.Path(input.Name), fields), nil
}

func parametersOf(called []string, program controllers.Spec, converter *wire.Converter) ([]parameterView, error) {
	parameters := []parameterView{}

	for _, name := range called {
		_, method, err := program.Call(name)
		if err != nil {
			return nil, err
		}

		input, _ := program.Type(method.Input)

		for _, f := range input.Fields {
			if isOfTheDocument(f) {
				continue
			}

			added := parameterView{Name: f.Name, Ident: f.Ident, Type: f.Shape.Rust(converter.Path)}
			at := slices.IndexFunc(parameters, func(p parameterView) bool { return p.Ident == f.Ident })

			switch {
			case at == -1:
				parameters = append(parameters, added)
			case parameters[at] != added:
				return nil, fmt.Errorf("reading lsp.yaml: the methods of the language server read %s with two types, and one of them is %s in %s, give the field one name and one type", f.Name, f.Shape, input.Name)
			}
		}
	}

	return parameters, nil
}
