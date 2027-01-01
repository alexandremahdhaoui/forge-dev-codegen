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
	"maps"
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

const (
	sqliteLibrary = "modernc.org/sqlite"
	storePackage  = "storeadapter"
	storePlace    = "internal/adapter/" + storePackage
)

type databaseView struct {
	Var string
	New string
}

var databases = map[string]databaseView{
	controllers.AdapterMemory: {Var: "memoryDatabase", New: "NewMemoryDatabase"},
	controllers.AdapterSqlite: {Var: "sqliteDatabases", New: "NewSqliteDatabases"},
}

type sharedStoreView struct {
	Header        string
	Types         string
	Texts         string
	JSONValues    string
	Logs          string
	SqliteLibrary string
	HasSecret     bool
	JSON          *jsonTypes
	Databases     []domainView
}

type domainView struct {
	storeddl.Database
}

func (d domainView) Var() string { return domainVar(d.Domain) }

func domainVar(domain string) string { return "DomainOf" + goname.Exported(domain) }

type storeView struct {
	storeddl.Statements

	SchemaError string
	Domain      string

	Header      string
	Port        string
	Var         string
	Types       string
	JSONValues  string
	MissingText string

	Held        string
	Row         string
	HasSecret   bool
	HidesRow    bool
	HidesOrder  bool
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
}

type publishView struct {
	Function string
	Event    string
	KeyField string
	Fields   []assignment
}

type feedView struct {
	Header      string
	Package     string
	Port        string
	Types       string
	Texts       string
	JSONValues  string
	EventStream string
	Event       string
	Snake       string
	Write       string
	Read        string
	JSON        *jsonTypes
}

func (v feedView) Subscribe() string {
	return "Subscribe(ctx context.Context, key string) (" + eventsOf(v.Event) + ", error)"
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
	Field    string
	Argument string
	Type     string
	Values   string
	IsHidden bool
	property string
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
		return !l.Page && slices.ContainsFunc(l.keys, func(k lookupKey) bool { return !k.IsHidden })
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
	takes := l.joined("", func(_ int, k lookupKey) string { return ", " + k.Argument + " " + k.Type })
	if l.Page {
		return l.method + "(ctx context.Context" + takes + ", after *" + l.after + ", limit *int64) ([]" + l.row + ", error)"
	}

	return l.method + "(ctx context.Context" + takes + ") (*" + l.row + ", error)"
}

func (l lookupView) Equal(left, right string) string {
	return l.joined(" && ", func(_ int, k lookupKey) string { return left + "." + k.Field + " == " + right + "." + k.Field })
}

func (l lookupView) Matches(row string) string {
	if l.All() {
		return "true"
	}

	return l.joined(" && ", func(_ int, k lookupKey) string { return k.text(row+"."+k.Field) + " == " + k.value() })
}

func (l lookupView) Checks() []lookupKey {
	return slices.DeleteFunc(slices.Clone(l.keys), func(k lookupKey) bool { return k.Values == "" })
}

func (v storeView) Checks() []lookupKey {
	checks := []lookupKey{}

	for _, lookup := range v.Lookups {
		for _, key := range lookup.Checks() {
			if !slices.Contains(checks, key) {
				checks = append(checks, key)
			}
		}
	}

	return checks
}

func (k lookupKey) text(read string) string {
	if k.Values != "" {
		return "string(" + read + ")"
	}

	return read
}

func (k lookupKey) value() string {
	if k.isSecret {
		return "digestOf(" + k.Argument + ")"
	}

	return k.text(k.Argument)
}

func (l lookupView) shown(read func(lookupKey) string) string {
	return "strings.Join([]string{" + l.joined(", ", func(_ int, k lookupKey) string {
		if k.IsHidden {
			return `"hidden"`
		}

		return k.text(read(k))
	}) + `}, ", ")`
}

func (l lookupView) Shown(row string) string {
	return l.shown(func(k lookupKey) string { return row + k.Field })
}

func (l lookupView) Subject() string {
	if l.All() {
		return configgen.Quote(l.snake)
	}

	return l.shown(func(k lookupKey) string { return k.Argument })
}

func (l lookupView) Failed(port, store string) string { return l.failedBecauseOf("err", port, store) }

func (l lookupView) failedBecauseOf(cause, port, store string) string {
	if l.All() {
		return store + "Failed(" + port + "PageAll, " + l.Subject() + ", " + cause + ")"
	}

	return "&" + port + "Error{Failure: " + port + "Lookup, By: " + configgen.Quote(l.By) + ", Subject: " + l.Subject() + ", Cause: " + cause + "}"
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

func (w *writer) isStore(port string) bool {
	return slices.ContainsFunc(w.spec.Stores, func(s controllers.Store) bool { return s.Name == port })
}

func (w *writer) packageOfPort(port string) string {
	if w.isStore(port) {
		return storePackage
	}

	return adapterPackage(port)
}

func (w *writer) placeOfPort(port string) string {
	return "internal/adapter/" + w.packageOfPort(port)
}

func (w *writer) givenType(port string) string {
	if w.isStore(port) {
		return storePackage + ".Transactional" + port
	}

	return w.packageOfPort(port) + "." + port
}

func (w *writer) addStores() error {
	if len(w.spec.Stores) == 0 {
		return nil
	}

	if err := w.addJSONValues(); err != nil {
		return err
	}

	shared := sharedStoreView{
		Header: header, Types: w.packageOf(w.typesPlace()), Texts: w.packageOf("internal/util/texts"),
		JSONValues: w.packageOf(jsonValuesPlace), Logs: w.packageOf(logsPlace), SqliteLibrary: sqliteLibrary, JSON: w.newJSONTypes(),
	}
	files := map[string]string{"transaction": "transaction", "values": "store_values"}

	for _, database := range storeddl.DatabasesOf(w.spec, w.domainsWithEvents()) {
		shared.Databases = append(shared.Databases, domainView{database})
	}

	for _, store := range w.spec.Stores {
		row, _ := w.spec.Type(store.Row)
		shared.HasSecret = shared.HasSecret || row.HoldsSecret()

		for _, kind := range store.Adapters {
			files[kind] = "database_" + kind
		}

		if err := w.addStore(store, shared.JSON); err != nil {
			return fmt.Errorf("store %q: %w", store.Name, err)
		}
	}

	for file, template := range files {
		if err := w.render(path.Join(storePlace, filePrefix+file+".go"), template+".go.tmpl", shared); err != nil {
			return err
		}
	}

	return nil
}

func named(name string) controllers.Shape {
	return controllers.Shape{Kind: controllers.Named, Type: name}
}

func (w *writer) viewOfStore(store controllers.Store, json *jsonTypes) storeView {
	row, _ := w.spec.Type(store.Row)
	answered := row.Name

	if row.HoldsSecret() {
		answered = controllers.StoredPrefix + row.Name
	}

	v := storeView{
		Statements: storeddl.StatementsOf(w.spec, store, w.domainsWithEvents()),
		Header:     header, Port: store.Name, Var: goname.Unexported(store.Name), Types: w.packageOf(w.typesPlace()), JSONValues: w.packageOf(jsonValuesPlace),
		Held: w.goType(named(row.Name)), Row: w.goType(named(answered)), HasSecret: row.HoldsSecret(),
		HidesRow: len(w.spec.PathsOfPersonalData(row)) > 0,
		Key:      store.Key, KeyField: goname.Exported(store.Key), KeyArgument: goname.Argument(store.Key),
	}
	v.SchemaError, v.Domain = v.CreatingTheSchema("%s"), domainVar(store.Domain)
	v.MissingText = "the " + v.Snake + " store holds no row under " + store.Key + " "
	v.WriteHeld, v.ReadHeld, v.ReadRow = json.write("row", named(row.Name)), json.read(named(row.Name)), json.read(named(answered))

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
		v.Stamped, v.HidesOrder = order.Format == controllers.FormatDateTime, order.PersonalData
	}

	for _, declared := range store.Lookups {
		lookup := lookupView{
			Page: declared.Answers == controllers.AnswersPage, By: strings.Join(declared.By, ", "), row: v.Row, after: v.After(), snake: v.Snake,
			unique: storeddl.Index(v.Snake, declared.By), method: goname.Exported(storeddl.Method(declared)),
		}

		for _, name := range declared.By {
			field, _ := row.Field(name)
			key := lookupKey{property: name, Field: goname.Exported(name), Argument: goname.Argument(name), Type: w.goType(field.Shape), IsHidden: field.IsHidden(), isSecret: field.Secret}

			if w.spec.HasValues(field) {
				held, _ := w.spec.Type(field.Shape.Type)
				key.Values = w.valuesOf(held)
			}

			lookup.keys = append(lookup.keys, key)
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

func (w *writer) addStore(store controllers.Store, json *jsonTypes) error {
	v := w.viewOfStore(store, json)

	for _, part := range append([]string{"port", "rows"}, store.Adapters...) {
		file := filePrefix + rustname.Snake(store.Name) + "_" + part + ".go"
		if err := w.render(path.Join(storePlace, file), "store_"+part+".go.tmpl", v); err != nil {
			return err
		}
	}

	w.ports = append(w.ports, cellmanifest.Port{Trait: store.Name, Module: "port"})
	w.readsOfStore(store.Name, v)
	w.injectIntoStore(v)

	if slices.Contains(store.Adapters, controllers.AdapterSqlite) {
		if err := gomodule.CheckLibraries(w.srcDir, "the adapter "+controllers.AdapterSqlite, sqliteLibrary); err != nil {
			return err
		}
	}

	for i, adapter := range storeddl.Adapters(store) {
		adapter.Module, adapter.Type = "adapter", store.Name+goname.Exported(store.Adapters[i])
		w.provide(storePackage, adapter)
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

	for _, name := range slices.Sorted(maps.Keys(adapter.Settings)) {
		built.Constants = append(built.Constants, assignment{Name: name, Value: adapter.Settings[name]})
	}

	w.adapters = append(w.adapters, adapter)
	w.built[adapter.Name] = built
}

func (w *writer) addFeed(feed controllers.Feed) error {
	event, _ := w.spec.Type(feed.Event)
	v := feedView{
		Header: header, Package: adapterPackage(feed.Port()), Port: feed.Port(), Types: w.packageOf(w.typesPlace()),
		Texts: w.packageOf("internal/util/texts"), JSONValues: w.packageOf(jsonValuesPlace), EventStream: w.packageOf(eventStreamPlace),
		Event: w.goType(named(event.Name)), Snake: event.Snake, JSON: w.newJSONTypes(),
	}
	v.Write, v.Read = v.JSON.write("event", named(event.Name)), v.JSON.read(named(event.Name))

	place := adapterPlace(feed.Port())
	if err := w.render(path.Join(place, filePrefix+"port.go"), "feed_port.go.tmpl", v); err != nil {
		return err
	}

	w.ports = append(w.ports, cellmanifest.Port{Trait: feed.Port(), Module: "port"})
	w.readsOfFeed(v)
	w.injectIntoFeed(v)

	for _, kind := range feed.Adapters {
		if err := w.render(path.Join(place, filePrefix+kind+".go"), "feed_"+kind+".go.tmpl", v); err != nil {
			return err
		}

		adapter := storeddl.FeedAdapter(feed, kind)
		adapter.Module, adapter.Type = "adapter", goname.Exported(kind)
		w.provide(v.Package, adapter)
	}

	return nil
}
