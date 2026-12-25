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

package hexgo

import (
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/gomodule"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/storeddl"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const sqliteLibrary = "modernc.org/sqlite"

type storeView struct {
	storeddl.Statements

	SchemaError string

	Header        string
	Package       string
	Port          string
	Types         string
	Texts         string
	JSONValues    string
	SqliteLibrary string
	MissingText   string

	Held        string
	Row         string
	HasSecret   bool
	Secrets     []string
	PlainFields []string
	Key         string
	KeyField    string
	KeyArgument string
	Order       string
	OrderField  string
	Stamped     bool
	Cursor      string
	Lookups     []lookupView
	Publishes   *publishView

	WriteHeld string
	ReadHeld  string
	ReadRow   string
	JSON      *jsonTypes
}

type publishView struct {
	Function string
	Event    string
	KeyField string
	Fields   []assignment
}

type feedView struct {
	Header     string
	Package    string
	Port       string
	Types      string
	Texts      string
	JSONValues string
	Event      string
	Snake      string
	Write      string
	Read       string
	JSON       *jsonTypes
}

type lookupView struct {
	Page   bool
	By     string
	method string
	row    string
	after  string
	snake  string
	unique string
	keys   []lookupKey
}

type lookupKey struct {
	property string
	field    string
	argument string
	isSecret bool
}

func (v storeView) HasOneLookup() bool {
	return slices.ContainsFunc(v.Lookups, func(l lookupView) bool { return !l.Page })
}

func (v storeView) HasPageAll() bool { return slices.ContainsFunc(v.Lookups, lookupView.All) }

func (v storeView) ShowsValues() bool {
	return slices.ContainsFunc(v.Lookups, func(l lookupView) bool { return !l.All() })
}

func (v storeView) ShowsRow() bool {
	return slices.ContainsFunc(v.Lookups, func(l lookupView) bool {
		return !l.Page && slices.ContainsFunc(l.keys, func(k lookupKey) bool { return !k.isSecret })
	})
}

func (v storeView) After() string {
	if v.Cursor == "" {
		return "string"
	}

	return v.Cursor
}

func (l lookupView) All() bool { return len(l.keys) == 0 }

func (l lookupView) joined(separator string, part func(position int, key lookupKey) string) string {
	parts := make([]string, 0, len(l.keys))
	for i, key := range l.keys {
		parts = append(parts, part(i, key))
	}

	return strings.Join(parts, separator)
}

func (l lookupView) Signature() string {
	takes := l.joined("", func(_ int, k lookupKey) string { return ", " + k.argument + " string" })
	if l.Page {
		return l.method + "(ctx context.Context" + takes + ", after *" + l.after + ", limit *int64) ([]" + l.row + ", error)"
	}

	return l.method + "(ctx context.Context" + takes + ") (*" + l.row + ", error)"
}

func (l lookupView) Equal(left, right string) string {
	return l.joined(" && ", func(_ int, k lookupKey) string { return left + "." + k.field + " == " + right + "." + k.field })
}

func (l lookupView) Matches(row string) string {
	if l.All() {
		return "true"
	}

	return l.joined(" && ", func(_ int, k lookupKey) string { return row + "." + k.field + " == " + k.value() })
}

func (k lookupKey) value() string {
	if k.isSecret {
		return "digestOf(" + k.argument + ")"
	}

	return k.argument
}

func (l lookupView) shown(read func(lookupKey) string) string {
	return "strings.Join([]string{" + l.joined(", ", func(_ int, k lookupKey) string {
		if k.isSecret {
			return `"hidden"`
		}

		return read(k)
	}) + `}, ", ")`
}

func (l lookupView) Shown(row string) string {
	return l.shown(func(k lookupKey) string { return row + k.field })
}

func (l lookupView) Subject() string {
	if l.All() {
		return configgen.Quote(l.snake)
	}

	return l.shown(func(k lookupKey) string { return k.argument })
}

func (l lookupView) Failed(port string) string {
	if l.All() {
		return "failed(" + port + "PageAll, " + l.Subject() + ", err)"
	}

	return "&" + port + "Error{Failure: " + port + "Lookup, By: " + configgen.Quote(l.By) + ", Subject: " + l.Subject() + ", Cause: err}"
}

func (l lookupView) Clauses() string {
	return l.joined(", ", func(i int, k lookupKey) string {
		return configgen.Quote(storeddl.Extract(k.property) + " = ?" + strconv.Itoa(i+1))
	})
}

func (l lookupView) Values() string {
	return l.joined(", ", func(_ int, k lookupKey) string { return k.value() })
}

func (l lookupView) UniqueText() string {
	return "UNIQUE constraint failed: index '" + l.unique + "'"
}

func (w *writer) addStoredTypes() map[string]string {
	from := map[string]string{}

	for _, store := range w.spec.Stores {
		row, _ := w.spec.Type(store.Row)
		stored := controllers.Type{Name: controllers.StoredPrefix + row.Name, Snake: rustname.Snake(controllers.StoredPrefix + row.Name)}

		if !row.HoldsSecret() || from[stored.Name] != "" {
			continue
		}

		from[stored.Name] = row.Name

		for _, field := range row.Fields {
			if !field.Secret {
				stored.Fields = append(stored.Fields, field)
			}
		}

		w.spec.Types = append(w.spec.Types, stored)
	}

	return from
}

func (w *writer) addStores() error {
	for _, store := range w.spec.Stores {
		if err := w.addStore(store); err != nil {
			return fmt.Errorf("store %q: %w", store.Name, err)
		}
	}

	return nil
}

func named(name string) controllers.Shape {
	return controllers.Shape{Kind: controllers.Named, Type: name}
}

func (w *writer) viewOfStore(store controllers.Store) storeView {
	row, _ := w.spec.Type(store.Row)
	answered := row.Name

	if row.HoldsSecret() {
		answered = controllers.StoredPrefix + row.Name
	}

	v := storeView{
		Statements: storeddl.StatementsOf(w.spec, store),
		Header:     header, Package: adapterPackage(store.Name), Port: store.Name, Types: w.packageOf(w.typesPlace()),
		Texts: w.packageOf("internal/util/texts"), JSONValues: w.packageOf(jsonValuesPlace), SqliteLibrary: sqliteLibrary,
		Held: w.goType(named(row.Name)), Row: w.goType(named(answered)), HasSecret: row.HoldsSecret(),
		Key: store.Key, KeyField: goname.Exported(store.Key), KeyArgument: goname.Argument(store.Key), JSON: w.newJSONTypes(),
	}
	v.SchemaError = v.CreatingTheSchema("%s")
	v.MissingText = "the " + v.Snake + " store holds no row under " + store.Key + " "
	v.WriteHeld, v.ReadHeld, v.ReadRow = v.JSON.write("row", named(row.Name)), v.JSON.read(named(row.Name)), v.JSON.read(named(answered))

	for _, field := range row.Fields {
		if field.Secret {
			v.Secrets = append(v.Secrets, goname.Exported(field.Name))
		} else {
			v.PlainFields = append(v.PlainFields, goname.Exported(field.Name))
		}
	}

	if store.Order != "" {
		order, _ := row.Field(store.Order)
		v.Order, v.OrderField, v.Cursor = store.Order, goname.Exported(store.Order), store.Prefix()+"Cursor"
		v.Stamped = order.Format == controllers.FormatDateTime
	}

	for _, declared := range store.Lookups {
		lookup := lookupView{
			Page: declared.Answers == controllers.AnswersPage, By: strings.Join(declared.By, ", "), row: v.Row, after: v.After(), snake: v.Snake,
			unique: storeddl.Index(v.Snake, declared.By), method: goname.Exported(storeddl.Method(declared)),
		}

		for _, name := range declared.By {
			field, _ := row.Field(name)
			lookup.keys = append(lookup.keys, lookupKey{property: name, field: goname.Exported(name), argument: goname.Argument(name), isSecret: field.Secret})
		}

		v.Lookups = append(v.Lookups, lookup)
	}

	if store.Publishes != nil {
		v.Publishes = w.publicationOf(*store.Publishes)
	}

	return v
}

func (w *writer) publicationOf(feed controllers.Feed) *publishView {
	event, _ := w.spec.Type(feed.Event)
	view := &publishView{Event: w.goType(named(event.Name)), KeyField: goname.Exported(feed.Key)}
	view.Function = "func(ctx context.Context, key string, event " + view.Event + ") error"

	for _, field := range event.Fields {
		name := goname.Exported(field.Name)
		view.Fields = append(view.Fields, assignment{Name: name, Value: "row." + name})
	}

	return view
}

func (w *writer) addStore(store controllers.Store) error {
	if err := w.addJSONValues(); err != nil {
		return err
	}

	v := w.viewOfStore(store)
	place := adapterPlace(store.Name)

	files := map[string]string{"port": "store_port", "rows": "store_rows"}
	for _, kind := range store.Adapters {
		files[kind] = "store_" + kind
	}

	for file, template := range files {
		if err := w.render(path.Join(place, filePrefix+file+".go"), template+".go.tmpl", v); err != nil {
			return err
		}
	}

	w.ports = append(w.ports, cellmanifest.Port{Trait: store.Name, Module: "port"})

	if slices.Contains(store.Adapters, controllers.AdapterSqlite) {
		if err := gomodule.CheckLibraries(w.srcDir, "the adapter "+controllers.AdapterSqlite, sqliteLibrary); err != nil {
			return err
		}
	}

	for i, adapter := range storeddl.Adapters(store) {
		adapter.Module, adapter.Type = "adapter", goname.Exported(store.Adapters[i])
		w.provide(v.Package, adapter)
	}

	if store.Publishes == nil {
		return nil
	}

	return w.addFeed(*store.Publishes)
}

func (w *writer) provide(place string, adapter cellmanifest.Adapter) {
	built := builtAdapter{Package: place, New: adapter.Type, Config: adapter.Config, Fields: map[string]string{}, Needs: adapter.Ports}
	for name := range adapter.Config {
		built.Fields[name] = goname.Exported(name)
	}

	w.adapters = append(w.adapters, adapter)
	w.built[adapter.Name] = built
}

func (w *writer) addFeed(feed controllers.Feed) error {
	event, _ := w.spec.Type(feed.Event)
	v := feedView{
		Header: header, Package: adapterPackage(feed.Port()), Port: feed.Port(), Types: w.packageOf(w.typesPlace()),
		Texts: w.packageOf("internal/util/texts"), JSONValues: w.packageOf(jsonValuesPlace),
		Event: w.goType(named(event.Name)), Snake: event.Snake, JSON: w.newJSONTypes(),
	}
	v.Write, v.Read = v.JSON.write("event", named(event.Name)), v.JSON.read(named(event.Name))

	place := adapterPlace(feed.Port())
	if err := w.render(path.Join(place, filePrefix+"port.go"), "feed_port.go.tmpl", v); err != nil {
		return err
	}

	w.ports = append(w.ports, cellmanifest.Port{Trait: feed.Port(), Module: "port"})

	for _, kind := range feed.Adapters {
		if err := w.render(path.Join(place, filePrefix+kind+".go"), "feed_"+kind+".go.tmpl", v); err != nil {
			return err
		}

		adapter := storeddl.FeedAdapter(feed, kind)
		adapter.Module, adapter.Type, adapter.Fallible = "adapter", goname.Exported(kind), true
		w.provide(v.Package, adapter)
	}

	return nil
}
