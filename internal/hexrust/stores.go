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

package hexrust

import (
	"fmt"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/storeddl"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	defaultStorePath     = ":memory:"
	defaultStoreCapacity = 100
)

var cratesOfADigest = []string{"aws-lc-rs"}

type lookupView struct {
	ByJoined    string
	Method      string
	Page        bool
	All         bool
	Args        string
	Pairs       string
	ValueExpr   string
	ReadID      string
	MemoryMatch string
	Values      string
	Index       string
}

type columnView struct {
	Variant   string
	Property  string
	Ident     string
	HasValues bool
}

type publishView struct {
	Name      string
	Snake     string
	Port      string
	PortSnake string
	KeyIdent  string
	Assigns   []string
}

type storeView struct {
	Name               string
	Snake              string
	Port               string
	PortSnake          string
	Held               string
	HeldSnake          string
	Row                string
	Fields             []fieldView
	HasSecret          bool
	HasPersonalData    bool
	AuditPutSQL        string
	AuditDeleteSQL     string
	HoldsDigestsSQL    string
	Key                string
	KeyIdent           string
	KeySQL             string
	TableSQL           string
	RowSQL             string
	Lookups            []lookupView
	Columns            []columnView
	HasOneLookup       bool
	HasPageAll         bool
	ShowsRow           bool
	Schema             string
	SchemaError        string
	Order              string
	OrderIdent         string
	ShownOrder         string
	HidesOrder         bool
	OrderBySQL         string
	Cursor             string
	Stamped            bool
	PageAfter          string
	RowsAfter          string
	PassAfter          string
	Struct             string
	ConfigStruct       string
	MemoryStruct       string
	MemoryConfigStruct string
	Publishes          *publishView
}

type feedView struct {
	Name               string
	Snake              string
	Port               string
	PortSnake          string
	MemoryStruct       string
	MemoryConfigStruct string
}

type keyedLookup struct {
	controllers.Lookup
	idents  []string
	secrets []bool
	hidden  []bool
	types   []string
}

func viewOfStore(spec controllers.Spec, store controllers.Store) storeView {
	row, _ := spec.Type(store.Row)
	held := viewOfType(row, true)
	name := store.Prefix()

	key, _ := row.Field(store.Key)
	statements := storeddl.StatementsOf(spec, store)

	v := storeView{
		Name:               name,
		Snake:              rustname.Snake(name),
		Port:               store.Name,
		PortSnake:          rustname.Snake(store.Name),
		Held:               row.Name,
		HeldSnake:          row.Snake,
		Row:                row.Name,
		Fields:             held.Fields,
		HasSecret:          held.HasSecret,
		HasPersonalData:    len(spec.PathsOfPersonalData(row)) > 0,
		AuditPutSQL:        rustLiteral(statements.AuditPutSQL),
		AuditDeleteSQL:     rustLiteral(statements.AuditDeleteSQL),
		Key:                store.Key,
		KeyIdent:           key.Ident,
		KeySQL:             rustLiteral(storeddl.Identifier(store.Key)),
		TableSQL:           rustLiteral(storeddl.Identifier(rustname.Snake(name))),
		Struct:             name + "SqliteStore",
		ConfigStruct:       name + "SqliteStoreConfig",
		MemoryStruct:       name + "MemoryStore",
		MemoryConfigStruct: name + "MemoryStoreConfig",
	}

	v.RowSQL = v.KeySQL + " = ?1"

	if v.HasSecret {
		v.Row = controllers.StoredPrefix + row.Name
		v.HoldsDigestsSQL = rustLiteral(holdsDigestsSQL(row))
		v.RowSQL += " AND " + v.HoldsDigestsSQL
	}

	v.addOrder(row, store)

	uniques, pages := v.addLookups(spec, row, store)

	v.Schema = storeddl.Table(storeddl.Shape{Snake: v.Snake, Key: store.Key, Order: store.Order, Uniques: uniques, Pages: pages})
	v.SchemaError = schemaError(v.Snake, uniques)

	if store.Publishes != nil {
		v.Publishes = publicationOf(spec, *store.Publishes, row)
	}

	return v
}

func (v *storeView) addOrder(row controllers.Type, store controllers.Store) {
	v.PageAfter = "Option<String>"
	v.RowsAfter = "Option<&str>"
	v.PassAfter = "after.as_deref()"
	v.OrderBySQL = rustLiteral(storeddl.OrderBy(store.Order, store.Key))

	if store.Order == "" {
		return
	}

	order, _ := row.Field(store.Order)

	v.Order = order.Name
	v.OrderIdent = order.Ident
	v.ShownOrder = "v." + order.Ident + ".clone()"

	if order.PersonalData {
		v.HidesOrder = true
		v.ShownOrder = `"hidden".to_string()`
	}

	v.Cursor = v.Name + "Cursor"
	v.Stamped = order.Format == controllers.FormatDateTime
	v.PageAfter = "Option<" + v.Cursor + ">"
	v.RowsAfter = "Option<&" + v.Cursor + ">"
	v.PassAfter = "after.as_ref()"
}

func (v *storeView) addLookups(spec controllers.Spec, row controllers.Type, store controllers.Store) (uniques, pages [][]string) {
	for _, declared := range store.Lookups {
		lookup := keyedLookup{Lookup: declared}

		for _, name := range declared.By {
			f, _ := row.Field(name)
			lookup.idents = append(lookup.idents, f.Ident)
			lookup.secrets = append(lookup.secrets, f.Secret)
			lookup.hidden = append(lookup.hidden, f.IsHidden())

			takes, hasValues := "&str", spec.HasValues(f)
			if hasValues {
				held, _ := spec.Type(f.Shape.Type)
				takes = "crate::types::" + held.Snake + "::" + held.Name
			}

			lookup.types = append(lookup.types, takes)

			column := columnView{Variant: rustname.Pascal(name), Property: name, Ident: f.Ident, HasValues: hasValues}
			if !slices.Contains(v.Columns, column) {
				v.Columns = append(v.Columns, column)
			}
		}

		v.HasPageAll = v.HasPageAll || len(declared.By) == 0

		if declared.Answers == controllers.AnswersOne {
			uniques = append(uniques, declared.By)
			v.HasOneLookup = true
			v.ShowsRow = v.ShowsRow || slices.Contains(lookup.hidden, false)
		} else {
			pages = append(pages, declared.By)
		}

		v.Lookups = append(v.Lookups, lookup.view(v.Name, v.Snake))
	}

	return uniques, pages
}

func (l keyedLookup) view(store, snake string) lookupView {
	arguments, matches, pairs := []string{}, []string{}, []string{}

	for i, ident := range l.idents {
		value := l.text(i)
		if l.secrets[i] {
			value = "digest_of(" + ident + ").as_str()"
		}

		arguments = append(arguments, ident+": "+l.types[i])
		matches = append(matches, "row."+ident+" == v."+ident)
		pairs = append(pairs, "("+store+"Column::"+rustname.Pascal(l.By[i])+", "+value+")")
	}

	view := lookupView{
		ByJoined:    strings.Join(l.By, ", "),
		Method:      l.method(),
		Page:        l.Answers == controllers.AnswersPage,
		All:         len(l.By) == 0,
		Args:        strings.Join(arguments, ", "),
		Pairs:       "&[" + strings.Join(pairs, ", ") + "]",
		ValueExpr:   l.shown(l.text),
		MemoryMatch: strings.Join(matches, " && "),
		Values:      l.shown(func(i int) string { return "v." + l.idents[i] + ".as_str()" }),
		Index:       storeddl.Index(snake, l.By),
	}

	view.ReadID = "&" + view.ValueExpr
	if view.All {
		view.ReadID = `"` + snake + `"`
	}

	return view
}

func (l keyedLookup) method() string {
	switch {
	case len(l.By) == 0:
		return "page_all"
	case l.Answers == controllers.AnswersPage:
		return "page_by_" + storeddl.Joint(l.By)
	default:
		return "get_by_" + storeddl.Joint(l.By)
	}
}

func (l keyedLookup) text(i int) string {
	if l.types[i] == "&str" {
		return l.idents[i]
	}

	return l.idents[i] + ".as_str()"
}

func (l keyedLookup) shown(read func(i int) string) string {
	parts := make([]string, 0, len(l.idents))

	for i := range l.idents {
		if l.hidden[i] {
			parts = append(parts, `"hidden"`)

			continue
		}

		parts = append(parts, read(i))
	}

	return "[" + strings.Join(parts, ", ") + `].join(", ")`
}

func holdsDigestsSQL(row controllers.Type) string {
	clauses := []string{}

	for _, f := range row.Fields {
		if f.Secret {
			held := storeddl.Extract(f.Name)
			clauses = append(clauses, "length("+held+") = 71 AND substr("+held+", 1, 7) = 'sha256:' AND substr("+held+", 8) NOT GLOB '*[^0-9a-f]*'")
		}
	}

	return strings.Join(clauses, " AND ")
}

func schemaError(snake string, uniques [][]string) string {
	opening := "creating the schema of the " + snake + " store in sqlite {path:?}"

	if len(uniques) == 0 {
		return opening
	}

	names := make([]string, 0, len(uniques))
	for _, properties := range uniques {
		names = append(names, storeddl.Index(snake, properties))
	}

	noun := "index"
	if len(names) > 1 {
		noun = "indexes"
	}

	return opening + ", holding the unique " + noun + " " + joinLastWithAnd(names)
}

func joinLastWithAnd(names []string) string {
	last := len(names) - 1
	if last == 0 {
		return names[0]
	}

	return strings.Join(names[:last], ", ") + " and " + names[last]
}

func rustLiteral(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, `\`, `\\`), `"`, `\"`)
}

func publicationOf(spec controllers.Spec, feed controllers.Feed, row controllers.Type) *publishView {
	event, _ := spec.Type(feed.Event)
	key, _ := row.Field(feed.Key)

	view := &publishView{
		Name:      event.Name,
		Snake:     event.Snake,
		Port:      feed.Port(),
		PortSnake: rustname.Snake(feed.Port()),
		KeyIdent:  key.Ident,
	}

	for _, f := range event.Fields {
		read := "v." + f.Ident
		if !spec.IsCopy(f.Shape) {
			read += ".clone()"
		}

		view.Assigns = append(view.Assigns, f.Ident+": "+read+",")
	}

	return view
}

func viewOfFeed(spec controllers.Spec, feed controllers.Feed) feedView {
	event, _ := spec.Type(feed.Event)

	return feedView{
		Name:               event.Name,
		Snake:              event.Snake,
		Port:               feed.Port(),
		PortSnake:          rustname.Snake(feed.Port()),
		MemoryStruct:       event.Name + "MemoryFeed",
		MemoryConfigStruct: event.Name + "MemoryFeedConfig",
	}
}

func (w *writer) addStores() error {
	for _, store := range w.spec.Stores {
		v := viewOfStore(w.spec, store)
		data := map[string]any{"Header": header, "Store": v}

		if v.HasSecret {
			if err := portkinds.CheckCratesOf(w.srcDir, "the digest of a stored secret", cratesOfADigest); err != nil {
				return fmt.Errorf("store %q: %w", store.Name, err)
			}
		}

		if err := w.render(storeTemplates, "port", v.PortSnake, "port", data); err != nil {
			return err
		}

		if err := w.provide(cellmanifest.Port{Trait: v.Port, Module: "port::" + v.PortSnake}); err != nil {
			return err
		}

		w.injectInto(v.injected())

		consumed := []string{}
		if store.Publishes != nil {
			consumed = append(consumed, store.Publishes.Port())
		}

		for _, kind := range store.Adapters {
			adapter := cellmanifest.Adapter{
				Name:       rustname.AdapterName(v.Name, kind),
				Module:     "adapter::" + rustname.AdapterName(v.Name, kind),
				Implements: v.Port,
				Fallible:   true,
				Ports:      consumed,
			}

			source := "sqlite"
			adapter.Type = v.Struct
			adapter.Config = map[string]cellmanifest.ConfigField{"path": {
				Type:        cellmanifest.FieldTypeString,
				Default:     defaultStorePath,
				Description: "The sqlite file the " + v.Snake + " store opens",
			}}

			if kind == controllers.AdapterMemory {
				source = "memory_store"
				adapter.Type = v.MemoryStruct
				adapter.Config = map[string]cellmanifest.ConfigField{"capacity": {
					Type:        cellmanifest.FieldTypeInteger,
					Default:     defaultStoreCapacity,
					Description: "How many " + v.Snake + " rows the memory store holds before it refuses a new one",
				}}
			} else if err := portkinds.CheckCratesOf(w.srcDir, "the sqlite adapter of the store "+store.Name, []string{"serde_json"}); err != nil {
				return err
			}

			if err := w.render(storeTemplates, "adapter", adapter.Name, source, data); err != nil {
				return err
			}

			w.adapt(adapter)
			w.databases[adapter.Name] = kind
		}

		if store.Publishes != nil {
			if err := w.addFeed(*store.Publishes); err != nil {
				return err
			}
		}
	}

	return nil
}

func (w *writer) addFeed(feed controllers.Feed) error {
	v := viewOfFeed(w.spec, feed)
	data := map[string]any{"Header": header, "Event": v}

	if err := w.addEvents(); err != nil {
		return err
	}

	if err := w.render(storeTemplates, "port", v.PortSnake, "subscribe_port", data); err != nil {
		return err
	}

	if err := w.provide(cellmanifest.Port{Trait: v.Port, Module: "port::" + v.PortSnake}); err != nil {
		return err
	}

	w.injectInto(v.injected())

	for _, kind := range feed.Adapters {
		name := v.Snake + "_" + kind + "_feed"

		if err := w.render(storeTemplates, "adapter", name, "memory_feed", data); err != nil {
			return err
		}

		w.adapt(cellmanifest.Adapter{Name: name, Type: v.MemoryStruct, Module: "adapter::" + name, Implements: v.Port})
	}

	return nil
}
