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

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/storeddl"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type Database struct {
	Domain string
	Snake  string
	Upper  string
	Tables []Table
	Script string
}

type Table struct {
	Store Store
	Rows  []Row
}

func Plan(doc []byte, domains []string, vectors []byte) ([]Database, error) {
	stores, err := Stores(doc, domains)
	if err != nil {
		return nil, fmt.Errorf("planning the stores: %w", err)
	}

	rows := map[string][]Row{}

	if len(vectors) > 0 {
		rows, err = Seeds(vectors, stores)
		if err != nil {
			return nil, fmt.Errorf("planning the seed rows: %w", err)
		}
	}

	databases := make([]Database, 0, len(domains))

	for _, domain := range domains {
		database := Database{Domain: domain, Snake: rustname.Snake(domain), Upper: rustname.Upper(domain)}

		for _, store := range stores {
			if store.Domain == domain {
				database.Tables = append(database.Tables, Table{Store: store, Rows: rows[store.Snake]})
				database.Script += Script(store, rows[store.Snake])
			}
		}

		database.Script += storeddl.OutboxTable + "\n"
		databases = append(databases, database)
	}

	return databases, nil
}
