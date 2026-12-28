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

package testenvsqlite

import (
	"fmt"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type Store struct {
	Name     string
	Domain   string
	Snake    string
	Key      string
	Order    string
	Uniques  [][]string
	Pages    [][]string
	Required []string
	Secrets  []string

	PathsOfPersonalData []string
}

func Stores(doc []byte, domains []string) ([]Store, error) {
	spec, err := controllers.Parse(doc)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", controllers.File, err)
	}

	stores := []Store{}

	for i, name := range domains {
		if slices.Contains(domains[:i], name) {
			return nil, fmt.Errorf("finding the domain %q: it is listed twice", name)
		}

		declared := spec.Domains()

		at := slices.IndexFunc(declared, func(d controllers.Domain) bool { return d.Name == name })
		if at == -1 {
			return nil, fmt.Errorf("finding the domain %q: no store of %s has this %s", name, controllers.File, cellmanifest.StorageKey)
		}

		if !slices.Contains(declared[at].Kinds, controllers.AdapterSqlite) {
			return nil, fmt.Errorf("finding the domain %q: its stores have no adapter %s, so no program opens its file", name, controllers.AdapterSqlite)
		}

		for _, table := range declared[at].Stores {
			found, _ := spec.Store(table)
			row, _ := spec.Type(found.Row)
			store := storeFrom(found, row)
			store.PathsOfPersonalData = spec.PathsOfPersonalData(row)
			stores = append(stores, store)
		}
	}

	return stores, nil
}

func storeFrom(declared controllers.Store, row controllers.Type) Store {
	store := Store{
		Name:   declared.Name,
		Domain: declared.Domain,
		Snake:  rustname.Snake(declared.Prefix()),
		Key:    declared.Key,
		Order:  declared.Order,
	}

	for _, l := range declared.Lookups {
		if l.Answers == controllers.AnswersPage {
			store.Pages = append(store.Pages, l.By)
		} else {
			store.Uniques = append(store.Uniques, l.By)
		}
	}

	for _, f := range row.Fields {
		if f.Shape.Kind != controllers.Optional {
			store.Required = append(store.Required, f.Name)
		}

		if f.Secret {
			store.Secrets = append(store.Secrets, f.Name)
		}
	}

	return store
}
