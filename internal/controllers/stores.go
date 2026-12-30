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

package controllers

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	StoreSuffix     = "Store"
	SubscribeSuffix = "Subscribe"

	AnswersOne  = "one"
	AnswersPage = "page"

	AdapterMemory = "memory"
	AdapterSqlite = "sqlite"
)

type Store struct {
	Name      string
	Domain    string
	Row       string
	Key       string
	Lookups   []Lookup
	Order     string
	Publishes *Feed
	Adapters  []string
}

type Lookup struct {
	By      []string
	Answers string
}

type Feed struct {
	Event    string
	Key      string
	Adapters []string
}

func (s Store) Prefix() string { return strings.TrimSuffix(s.Name, StoreSuffix) }

func (f Feed) Port() string { return f.Event + SubscribeSuffix }

func (s *Spec) readStores(d document) error {
	names := slices.Sorted(maps.Keys(d.Stores))

	for _, name := range names {
		store, err := s.storeOf(name, d.Stores[name])
		if err != nil {
			return refusal.At(fmt.Errorf("store %q: %w", name, err), "stores", name)
		}

		s.Stores = append(s.Stores, store)
	}

	if err := refuseEqualNames(names); err != nil {
		return refusal.At(fmt.Errorf("stores: %w", err), "stores")
	}

	return nil
}

func (s *Spec) storeOf(name string, raw json.RawMessage) (Store, error) {
	if err := checkPascalCase(name); err != nil {
		return Store{}, err
	}

	if !strings.HasSuffix(name, StoreSuffix) || name == StoreSuffix {
		return Store{}, fmt.Errorf("the name of a store ends with %s, such as Chat%s", StoreSuffix, StoreSuffix)
	}

	if table := rustname.Snake(strings.TrimSuffix(name, StoreSuffix)); table == "outbox" || strings.HasPrefix(table, "sqlite_") {
		return Store{}, fmt.Errorf("table name %q is reserved, rename the store", table)
	}

	held, err := keysOf(raw, "adapters", "key", "lookups", "order", "publishes", "row", cellmanifest.StorageKey)
	if err != nil {
		return Store{}, err
	}

	store := Store{Name: name}

	if err := readText(held, cellmanifest.StorageKey, "the domain of the store, such as hotel, and all stores of a domain live in one database", &store.Domain); err != nil {
		return Store{}, err
	}

	if err := checkCamelCase(store.Domain); err != nil {
		return Store{}, refusal.At(fmt.Errorf("%s %q: %w", cellmanifest.StorageKey, store.Domain, err), cellmanifest.StorageKey)
	}

	if err := readText(held, "row", "the type that the store holds", &store.Row); err != nil {
		return Store{}, err
	}

	row, known := s.Type(store.Row)
	if !known || row.IsEnum() {
		return Store{}, fmt.Errorf("its row %s is not a type with fields, the types are %s", store.Row, s.typeNames())
	}

	if err := readText(held, "key", "the field that finds one row", &store.Key); err != nil {
		return Store{}, err
	}

	if err := checkKeyField(row, "key", store.Key); err != nil {
		return Store{}, err
	}

	if store.Adapters, err = adaptersOf(held["adapters"], AdapterMemory, AdapterSqlite); err != nil {
		return Store{}, err
	}

	if err := s.readLookups(&store, held["lookups"], row); err != nil {
		return Store{}, err
	}

	if _, given := held["order"]; given {
		if err := store.readOrder(held, row); err != nil {
			return Store{}, err
		}
	}

	if feed, given := held["publishes"]; given {
		if store.Publishes, err = s.feedOf(feed, row); err != nil {
			return Store{}, fmt.Errorf("publishes: %w", err)
		}
	}

	if key, _ := row.Field(store.Key); key.PersonalData {
		return Store{}, refusal.At(fmt.Errorf("its key %q is personal data, and each event in the table outbox holds the key as plain text, use a UUID as the key", store.Key), "key")
	}

	return store, s.checkSecretsOf(store, row)
}

func readText(held map[string]json.RawMessage, key, meaning string, into *string) error {
	if json.Unmarshal(held[key], into) != nil || *into == "" {
		return fmt.Errorf("it names no %s, %s names %s", key, key, meaning)
	}

	return nil
}

func namedField(row Type, what, name string) (Field, error) {
	f, known := row.Field(name)
	if !known {
		return Field{}, fmt.Errorf("its %s names %q, the fields of %s are %s", what, name, row.Name, row.FieldNames())
	}

	return f, nil
}

func checkKeyField(row Type, what, name string) error {
	f, err := namedField(row, what, name)
	if err == nil && f.Shape.Kind != String {
		return fmt.Errorf("its %s names %q, which is %s and has to be string", what, name, f.Shape)
	}

	return err
}

func (s *Spec) checkLookupField(row Type, name string) error {
	f, err := namedField(row, "by", name)
	if err == nil && f.Shape.Kind != String && !s.HasValues(f) {
		return fmt.Errorf("its by names %q, which is %s and has to be string or a type with enum", name, f.Shape)
	}

	return err
}

func (s *Spec) HasValues(f Field) bool {
	held, _ := s.Type(f.Shape.Type)

	return f.Shape.Kind == Named && held.IsEnum()
}

func adaptersOf(raw json.RawMessage, kinds ...string) ([]string, error) {
	var names []string
	if json.Unmarshal(raw, &names) != nil || len(names) == 0 {
		return nil, fmt.Errorf("it names no adapters, adapters is a list of %s", list(kinds))
	}

	return names, checkAdapters(names, kinds)
}

func checkAdapters(names, kinds []string) error {
	for i, name := range names {
		if !slices.Contains(kinds, name) {
			return fmt.Errorf("it names the adapter %q, the adapters are %s", name, list(kinds))
		}

		if slices.Contains(names[:i], name) {
			return fmt.Errorf("it names the adapter %q twice", name)
		}
	}

	return nil
}

func (s *Spec) readLookups(store *Store, raw json.RawMessage, row Type) error {
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil || entries == nil {
		return fmt.Errorf("it names no lookups, write an empty list when the key is the only way in")
	}

	seen := map[string]bool{}

	for i, entry := range entries {
		lookup, err := s.lookupOf(store.Key, entry, row)
		if err != nil {
			return fmt.Errorf("lookup %d: %w", i, err)
		}

		set := strings.Join(slices.Sorted(slices.Values(lookup.By)), " ")
		if seen[set] {
			return fmt.Errorf("lookup %d: another lookup already reads %s", i, fieldsRead(lookup.By))
		}

		seen[set] = true
		store.Lookups = append(store.Lookups, lookup)
	}

	return nil
}

func fieldsRead(by []string) string {
	if len(by) == 0 {
		return "every row"
	}

	return list(by)
}

func (s *Spec) lookupOf(key string, raw json.RawMessage, row Type) (Lookup, error) {
	held, err := keysOf(raw, "answers", "by")
	if err != nil {
		return Lookup{}, err
	}

	lookup := Lookup{}
	if json.Unmarshal(held["by"], &lookup.By) != nil || lookup.By == nil {
		return Lookup{}, fmt.Errorf("by is a list of the fields that the lookup reads")
	}

	for i, name := range lookup.By {
		if err := s.checkLookupField(row, name); err != nil {
			return Lookup{}, err
		}

		if name == key {
			return Lookup{}, fmt.Errorf("it reads %q, which is the key and always finds a row", name)
		}

		if slices.Contains(lookup.By[:i], name) {
			return Lookup{}, fmt.Errorf("it reads %q twice", name)
		}
	}

	if json.Unmarshal(held["answers"], &lookup.Answers) != nil || lookup.Answers != AnswersOne && lookup.Answers != AnswersPage {
		return Lookup{}, fmt.Errorf("answers is %s or %s", AnswersOne, AnswersPage)
	}

	if len(lookup.By) == 0 && lookup.Answers == AnswersOne {
		return Lookup{}, fmt.Errorf("it reads no field and answers %s, a lookup without a field reads every row and answers %s", AnswersOne, AnswersPage)
	}

	return lookup, nil
}

func (s *Store) readOrder(held map[string]json.RawMessage, row Type) error {
	if err := readText(held, "order", "the field that sorts a page", &s.Order); err != nil {
		return err
	}

	if err := checkKeyField(row, "order", s.Order); err != nil {
		return err
	}

	if s.Order == s.Key {
		return fmt.Errorf("its order names %q, which is the key, and a store without an order already sorts by the key", s.Order)
	}

	pages := 0

	for _, lookup := range s.Lookups {
		if lookup.Answers != AnswersPage {
			continue
		}

		pages++

		if slices.Contains(lookup.By, s.Order) {
			return fmt.Errorf("the lookup by %s sorts by %q, and every row of its page holds the same value there", list(lookup.By), s.Order)
		}
	}

	if pages == 0 {
		return fmt.Errorf("it names an order, and no lookup answers a page")
	}

	return nil
}

func (s *Spec) feedOf(raw json.RawMessage, row Type) (*Feed, error) {
	held, err := keysOf(raw, "adapters", "event", "key")
	if err != nil {
		return nil, err
	}

	feed := &Feed{}
	if err := readText(held, "event", "the type that a subscriber receives", &feed.Event); err != nil {
		return nil, err
	}

	if err := readText(held, "key", "the field of "+row.Name+" that a subscriber listens to", &feed.Key); err != nil {
		return nil, err
	}

	if err := checkKeyField(row, "key", feed.Key); err != nil {
		return nil, err
	}

	switch f, _ := row.Field(feed.Key); {
	case f.Secret:
		return nil, fmt.Errorf("its key names %q, which is a secret, and a feed publishes under the plain text", feed.Key)
	case f.PersonalData:
		return nil, fmt.Errorf("its key names %q, which is personal data, and every error of the feed holds the key as plain text, use a UUID as the key", feed.Key)
	}

	if feed.Adapters, err = adaptersOf(held["adapters"], AdapterMemory); err != nil {
		return nil, err
	}

	event, known := s.Type(feed.Event)
	if !known || event.IsEnum() {
		return nil, fmt.Errorf("its event %s is not a type with fields, the types are %s", feed.Event, s.typeNames())
	}

	for _, other := range s.Stores {
		if other.Publishes != nil && other.Publishes.Event == feed.Event {
			return nil, fmt.Errorf("the store %s already publishes %s, one event has one source", other.Name, feed.Event)
		}
	}

	return feed, checkEvent(event, row)
}

func checkEvent(event, row Type) error {
	for _, f := range event.Fields {
		held, known := row.Field(f.Name)

		switch {
		case !known:
			return fmt.Errorf("the event %s has the field %q, and the row %s has none, a saved row fills the event field by field", event.Name, f.Name, row.Name)
		case held.Secret:
			return fmt.Errorf("the event %s has the field %q, which is a secret of %s, and every subscriber would read it", event.Name, f.Name, row.Name)
		case held.PersonalData && !f.PersonalData:
			return fmt.Errorf("the event %s has the field %q, which is personal data in the row %s, add personalData: true to the field of the event", event.Name, f.Name, row.Name)
		case held.Shape.String() != f.Shape.String():
			return fmt.Errorf("the field %q is %s in the event %s and %s in the row %s", f.Name, f.Shape, event.Name, held.Shape, row.Name)
		}
	}

	return nil
}

func (s *Spec) checkSecretsOf(store Store, row Type) error {
	for _, f := range row.Fields {
		if !f.Secret {
			continue
		}

		if f.Name == store.Key {
			return fmt.Errorf("its key %q is a secret, and every error of the store names the key", f.Name)
		}

		if f.Name == store.Order {
			return fmt.Errorf("its order %q is a secret, and the order of digests means nothing", f.Name)
		}

		if !slices.ContainsFunc(store.Lookups, func(l Lookup) bool { return slices.Contains(l.By, f.Name) }) {
			return fmt.Errorf("no lookup reads the secret %q, a store never answers a secret, so nothing could ever use it", f.Name)
		}
	}

	if stored := StoredPrefix + row.Name; row.HoldsSecret() {
		if _, taken := s.Type(stored); taken {
			return fmt.Errorf("the generator writes the type %s, which is %s without its secrets, choose another name for your type", stored, row.Name)
		}
	}

	return nil
}

func (s *Spec) checkRows() error {
	for _, store := range s.Stores {
		row, _ := s.Type(store.Row)

		for _, f := range row.Fields {
			holdsBytes := func(f Field) bool { return f.Shape.innermost().Kind == Bytes }

			if holder := s.holderOf(f.Shape, func(f Field) bool { return f.Secret }, nil); holder != "" {
				return refusal.At(fmt.Errorf("store %q: the field %q holds the type %s, which has a secret, and the store would hold the plain text", store.Name, f.Name, holder), "stores", store.Name)
			}

			if holdsBytes(f) || s.holderOf(f.Shape, holdsBytes, nil) != "" {
				return refusal.At(fmt.Errorf("store %q: the field %q holds bytes, and a store writes a row as JSON text", store.Name, f.Name), "stores", store.Name)
			}
		}
	}

	return nil
}

func (s *Spec) holderOf(shape Shape, wanted func(Field) bool, followed []string) string {
	inner := shape.innermost()
	if inner.Kind != Named || slices.Contains(followed, inner.Type) {
		return ""
	}

	t, _ := s.Type(inner.Type)
	if slices.ContainsFunc(t.Fields, wanted) {
		return inner.Type
	}

	for _, f := range t.Fields {
		if holder := s.holderOf(f.Shape, wanted, append(slices.Clone(followed), inner.Type)); holder != "" {
			return holder
		}
	}

	return ""
}
