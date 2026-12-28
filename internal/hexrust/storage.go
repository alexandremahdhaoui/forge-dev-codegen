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
	"errors"
	"fmt"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/storeddl"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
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

func checkStorage(spec controllers.Spec, wiring program.Wiring) error {
	mistakes := []error{}
	names := []string{}

	for _, domain := range spec.Domains() {
		names = append(names, domain.Name)
		mistakes = append(mistakes, checkChoice(domain, wiring.Storage))
	}

	for _, name := range sortedKeys(wiring.Storage) {
		if !slices.Contains(names, name) {
			unknown := fmt.Errorf("wiring the storage: no store of %s has the domain %q, the domains are %s", controllers.File, name, list(names))
			mistakes = append(mistakes, refusal.At(unknown, cellmanifest.StorageKey, name))
		}
	}

	for _, store := range spec.Stores {
		if _, wired := wiring.Ports[store.Name]; wired {
			moved := fmt.Errorf("wiring port %q: it is a store, and one choice counts for all stores of a domain, so write default below %s.%s", store.Name, cellmanifest.StorageKey, store.Domain)
			mistakes = append(mistakes, refusal.At(moved, "ports", store.Name))
		}
	}

	return errors.Join(mistakes...)
}

func checkChoice(domain controllers.Domain, storage map[string]program.WiringStorage) error {
	chosen, wired := storage[domain.Name]
	place := []any{cellmanifest.StorageKey}

	if wired {
		place = append(place, domain.Name)
	}

	switch {
	case len(domain.Kinds) == 1 && wired:
		return refusal.At(fmt.Errorf("wiring the storage of %s: %s is its only adapter, so the entry chooses nothing, remove the entry", domain.Name, domain.Kinds[0]), place...)
	case len(domain.Kinds) > 1 && chosen.Default == "":
		return refusal.At(fmt.Errorf("wiring the storage of %s: its stores have the adapters %s and the wiring names no default, write default: %s below %s.%s",
			domain.Name, list(domain.Kinds), domain.Kinds[len(domain.Kinds)-1], cellmanifest.StorageKey, domain.Name), place...)
	case chosen.Default != "" && !slices.Contains(domain.Kinds, chosen.Default):
		return refusal.At(fmt.Errorf("wiring the storage of %s: the default is %q, and its stores have the adapters %s", domain.Name, chosen.Default, list(domain.Kinds)), append(place, "default")...)
	default:
		return nil
	}
}

type choice struct {
	Key         string
	Owner       string
	What        string
	Default     string
	Description string
	Candidates  []candidate
}

type candidate struct {
	Adapter  string
	Word     string
	Owner    string
	Prefix   string
	Database string
}

func (c choice) words() string {
	words := []string{}
	for _, candidate := range c.Candidates {
		words = append(words, candidate.Word)
	}

	return list(words)
}

func choiceOfStorage(store controllers.Store, domain controllers.Domain, wired program.WiringStorage) choice {
	c := choice{
		Key: program.StorageKey(domain.Name), Owner: fmt.Sprintf("domain %q", domain.Name), What: cellmanifest.StorageKey, Default: wired.Default,
		Description: "Storage of the domain " + domain.Name + ", one of " + list(domain.Kinds),
	}

	if c.Default == "" {
		c.Default = domain.Kinds[0]
	}

	for _, kind := range domain.Kinds {
		c.Candidates = append(c.Candidates, candidate{
			Adapter: rustname.AdapterName(store.Prefix(), kind), Word: kind, Owner: c.Owner, Prefix: program.StorageKey(domain.Name, kind), Database: kind,
		})
	}

	return c
}

func (p *plan) choiceOf(trait, consumer string, wiring program.Wiring, merged cellmanifest.Merged) (choice, error) {
	if store, isStore := p.spec.Store(trait); isStore {
		return choiceOfStorage(store, p.spec.DomainOf(store), wiring.Storage[store.Domain]), nil
	}

	names, chosen, err := portBlock(trait, consumer, wiring, merged)
	c := choice{
		Key: program.ConfigKey(trait), Owner: fmt.Sprintf("port %q", trait), What: "adapter", Default: chosen,
		Description: "Which " + trait + " adapter to build, one of " + list(names),
	}

	for _, name := range names {
		c.Candidates = append(c.Candidates, candidate{Adapter: name, Word: name, Owner: fmt.Sprintf("adapter %q", name), Prefix: name})
	}

	return c, err
}

func (p *plan) addKey(key specKey) {
	if !slices.ContainsFunc(p.Keys, func(k specKey) bool { return k.Key == key.Key && k.Owner == key.Owner }) {
		p.Keys = append(p.Keys, key)
	}
}
