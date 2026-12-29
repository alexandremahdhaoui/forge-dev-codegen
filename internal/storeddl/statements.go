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

package storeddl

import (
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	defaultCapacity     = 100
	createMissingTables = "create_missing_tables"
)

type Statements struct {
	Snake           string
	Schema          string
	KeySQL          string
	TableSQL        string
	HoldsDigestsSQL string
	OrderBySQL      string
	SelectSQL       string
	PutSQL          string
	DeleteSQL       string
	AuditPutSQL     string
	AuditDeleteSQL  string

	uniques [][]string
}

func StatementsOf(spec controllers.Spec, store controllers.Store) Statements {
	row, _ := spec.Type(store.Row)

	s := Statements{
		Snake: rustname.Snake(store.Prefix()), KeySQL: Identifier(store.Key), HoldsDigestsSQL: holdsDigests(row), OrderBySQL: OrderBy(store.Order, store.Key),
	}
	s.TableSQL = Identifier(s.Snake)

	pages := [][]string{}

	for _, lookup := range store.Lookups {
		if lookup.Answers == controllers.AnswersOne {
			s.uniques = append(s.uniques, lookup.By)
		} else {
			pages = append(pages, lookup.By)
		}
	}

	s.Schema = Table(Shape{Snake: s.Snake, Key: store.Key, Order: store.Order, Uniques: s.uniques, Pages: pages})

	s.SelectSQL = "SELECT body FROM " + s.TableSQL + " WHERE " + s.KeySQL + " = ?1"
	if s.HoldsDigestsSQL != "" {
		s.SelectSQL += " AND " + s.HoldsDigestsSQL
	}

	s.PutSQL = "INSERT INTO " + s.TableSQL + " (" + s.KeySQL + ", body) VALUES (?1, ?2) ON CONFLICT(" + s.KeySQL + ") DO UPDATE SET body = excluded.body"
	s.DeleteSQL = "DELETE FROM " + s.TableSQL + " WHERE " + s.KeySQL + " = ?1"

	personal := spec.PathsOfPersonalData(row)
	audit := "INSERT INTO audit (at, table_name, key, op, before, after) VALUES (datetime('now'), " + Literal(s.Snake) + ", ?1, "
	s.AuditPutSQL = audit + "'put', " + WithoutPaths("?2", personal) + ", " + WithoutPaths("?3", personal) + ")"
	s.AuditDeleteSQL = audit + "'delete', " + WithoutPaths("?2", personal) + ", NULL)"

	return s
}

func WithoutPaths(body string, paths []string) string {
	if len(paths) == 0 {
		return body
	}

	removed := []string{body}
	for _, path := range paths {
		removed = append(removed, Literal("$."+path))
	}

	return "json_remove(" + strings.Join(removed, ", ") + ")"
}

func holdsDigests(row controllers.Type) string {
	clauses := []string{}

	for _, f := range row.Fields {
		if f.Secret {
			held := Extract(f.Name)
			clauses = append(clauses, "length("+held+") = 71 AND substr("+held+", 1, 7) = 'sha256:' AND substr("+held+", 8) NOT GLOB '*[^0-9a-f]*'")
		}
	}

	return strings.Join(clauses, " AND ")
}

func (s Statements) CreatingTheSchema(path string) string {
	opening := "creating the schema of the " + s.Snake + " store in sqlite " + path
	if len(s.uniques) == 0 {
		return opening
	}

	names := []string{}
	for _, properties := range s.uniques {
		names = append(names, Index(s.Snake, properties))
	}

	last := len(names) - 1
	if last == 0 {
		return opening + ", holding the unique index " + names[0]
	}

	return opening + ", holding the unique indexes " + strings.Join(names[:last], ", ") + " and " + names[last]
}

func Method(lookup controllers.Lookup) string {
	switch {
	case len(lookup.By) == 0:
		return "page_all"
	case lookup.Answers == controllers.AnswersPage:
		return "page_by_" + Joint(lookup.By)
	default:
		return "get_by_" + Joint(lookup.By)
	}
}

type Database struct {
	Domain                   string
	Tables                   []string
	Schema                   string
	FlagThatCreatesTheTables string
}

func DatabasesOf(spec controllers.Spec) []Database {
	databases := []Database{}

	for _, domain := range spec.Domains() {
		if !slices.Contains(domain.Kinds, controllers.AdapterSqlite) {
			continue
		}

		database := Database{
			Domain:                   domain.Name,
			FlagThatCreatesTheTables: "--" + program.FlagName(program.StorageKey(domain.Name, controllers.AdapterSqlite, createMissingTables)),
		}
		schemas := []string{}

		for _, name := range domain.Stores {
			store, _ := spec.Store(name)
			statements := StatementsOf(spec, store)
			database.Tables = append(database.Tables, statements.Snake)
			schemas = append(schemas, statements.Schema)
		}

		database.Tables = append(database.Tables, auditTableName)
		database.Schema = strings.Join(schemas, "\n")
		databases = append(databases, database)
	}

	return databases
}

func Adapters(store controllers.Store) []cellmanifest.Adapter {
	configs := map[string]map[string]cellmanifest.ConfigField{
		controllers.AdapterSqlite: {
			"path": {
				Type:        cellmanifest.FieldTypeString,
				Required:    true,
				Description: "The sqlite file of the domain " + store.Domain,
			},
			createMissingTables: {
				Type:        cellmanifest.FieldTypeBoolean,
				Default:     false,
				Description: "Whether this start creates the tables of the domain " + store.Domain + " that a sqlite file with other tables lacks. A start without this setting refuses such a file",
			},
		},
		controllers.AdapterMemory: {"capacity": {
			Type:        cellmanifest.FieldTypeInteger,
			Default:     defaultCapacity,
			Description: "How many rows each table of the domain " + store.Domain + " holds in memory before it refuses a new one",
		}},
	}

	needed := []string{}
	if store.Publishes != nil {
		needed = append(needed, store.Publishes.Port())
	}

	adapters := []cellmanifest.Adapter{}
	for _, kind := range store.Adapters {
		adapters = append(adapters, cellmanifest.Adapter{
			Name: rustname.AdapterName(store.Prefix(), kind), Implements: store.Name, Config: configs[kind], Fallible: true, Ports: slices.Clone(needed),
		})
	}

	return adapters
}

func FeedAdapter(feed controllers.Feed, kind string) cellmanifest.Adapter {
	return cellmanifest.Adapter{Name: rustname.Snake(feed.Event) + "_" + kind + "_feed", Implements: feed.Port()}
}
