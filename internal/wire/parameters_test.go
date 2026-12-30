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

package wire_test

import (
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
)

func TestAListOfObjectsFillsAFieldWhoseTypeHasExactlyTheSameFields(t *testing.T) {
	text := controllers.Shape{Kind: controllers.String}
	number := controllers.Shape{Kind: controllers.Integer}
	field := func(name string, shape controllers.Shape) controllers.Field {
		return controllers.Field{Name: name, Ident: name, Shape: shape}
	}

	list := controllers.Shape{Kind: controllers.List, Item: &controllers.Shape{Kind: controllers.Named, Type: "Repository"}}

	for name, test := range map[string]struct {
		shape      controllers.Shape
		optional   []string
		fields     []controllers.Field
		code, want string
	}{
		"an optional property and an optional field": {
			shape: list, optional: []string{"address"},
			fields: []controllers.Field{field("profile", text), field("address", controllers.Shape{Kind: controllers.Optional, Item: &text})},
			code:   "config.repositories.iter().map(|entry| vib::types::repository::Repository { profile: entry.profile.clone(), address: entry.address.clone() }).collect()",
		},
		"an optional property and a field that is always there": {
			shape: list, optional: []string{"address"}, fields: []controllers.Field{field("address", text), field("profile", text)},
			want: "the property address of the parameter repositories is optional of string, and Repository.address is string",
		},
		"a required property and an optional field": {
			shape: list, fields: []controllers.Field{field("address", controllers.Shape{Kind: controllers.Optional, Item: &text}), field("profile", text)},
			want: "the property address of the parameter repositories is string, and Repository.address is optional of string",
		},
		"the same fields": {
			shape: list, fields: []controllers.Field{field("profile", text), field("address", text)},
			code: "config.repositories.iter().map(|entry| vib::types::repository::Repository { profile: entry.profile.clone(), address: entry.address.clone() }).collect()",
		},
		"a field that is no list": {
			shape: text,
			want:  "the parameter repositories is a list of objects with the properties address, profile, and Setup.repositories is string, declare a type with these fields in controllers.yaml and use a list of this type",
		},
		"a field with another name": {
			shape: list, fields: []controllers.Field{field("address", text), field("profil", text)},
			want: "the parameter repositories has the string properties address, profile, and Repository.profil is not one of them",
		},
		"a field with another type": {
			shape: list, fields: []controllers.Field{field("address", text), field("profile", number)},
			want: "the property profile of the parameter repositories is string, and Repository.profile is integer",
		},
		"a missing field": {
			shape: list, fields: []controllers.Field{field("address", text)},
			want: "the parameter repositories has the string properties address, profile, and Repository has only the fields address",
		},
	} {
		t.Run(name, func(t *testing.T) {
			program := controllers.Spec{Types: []controllers.Type{
				{Name: "Setup", Snake: "setup", Fields: []controllers.Field{field("repositories", test.shape)}},
				{Name: "Repository", Snake: "repository", Fields: test.fields},
			}}

			key := configgen.Key{Name: "repositories", Type: configgen.TypeRecords, Fields: []string{"address", "profile"}, OptionalFields: test.optional}
			got, err := wire.Parameters(program, "vib", "Setup", []wire.Parameter{{Key: key}})

			switch {
			case test.want != "" && (err == nil || err.Error() != test.want):
				t.Errorf("got  %v\nwant %s", err, test.want)
			case test.want == "" && (err != nil || len(got) != 1 || got[0].Code != test.code):
				t.Errorf("got  %v with the error %v\nwant %s", got, err, test.code)
			}
		})
	}
}
