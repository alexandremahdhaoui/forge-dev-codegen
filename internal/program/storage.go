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

package program

import (
	"errors"
	"fmt"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type choice struct {
	Key         string
	Owner       string
	Unknown     string
	Default     string
	Description string
	Adapters    []Adapter
}

func (p *planner) choiceOf(trait, consumer string, byName map[string]cellmanifest.AdapterEntry) (choice, error) {
	if store, isStore := p.Spec.Store(trait); isStore {
		return choiceOfStorage(store, p.Spec.DomainOf(store), p.Wiring.Storage[store.Domain], byName), nil
	}

	names, chosen, err := p.adaptersOf(trait, consumer)
	c := choice{
		Key: ConfigKey(trait), Owner: fmt.Sprintf("port %q", trait), Unknown: "building " + trait + ": unknown adapter", Default: chosen,
		Description: "Which " + trait + " adapter to build, one of " + list(names),
	}

	for _, name := range names {
		c.Adapters = append(c.Adapters, Adapter{
			Adapter: byName[name].Adapter, Word: name, Prefix: name, Policy: p.Wiring.Ports[trait].Adapters[name].AdapterPolicy, KeptEvents: p.Wiring.Ports[trait].KeptEvents, owner: fmt.Sprintf("adapter %q", name),
		})
	}

	return c, err
}

func choiceOfStorage(store controllers.Store, domain controllers.Domain, wired WiringStorage, byName map[string]cellmanifest.AdapterEntry) choice {
	key := StorageKey(domain.Name)
	c := choice{
		Key: key, Owner: fmt.Sprintf("domain %q", domain.Name), Unknown: "unknown value of --" + FlagName(key), Default: wired.Default,
		Description: "Storage of the domain " + domain.Name + ", one of " + list(domain.Kinds),
	}

	if c.Default == "" {
		c.Default = domain.Kinds[0]
	}

	for _, kind := range domain.Kinds {
		c.Adapters = append(c.Adapters, Adapter{
			Adapter: byName[rustname.AdapterName(store.Prefix(), kind)].Adapter, Word: kind, Prefix: StorageKey(domain.Name, kind), Database: kind, owner: c.Owner,
		})
	}

	return c
}

func (p *planner) checkStorage() error {
	mistakes := []error{}
	names := []string{}

	for _, domain := range p.Spec.Domains() {
		names = append(names, domain.Name)
		mistakes = append(mistakes, checkChoiceOf(domain, p.Wiring.Storage))
	}

	for _, name := range sortedKeys(p.Wiring.Storage) {
		if !slices.Contains(names, name) {
			unknown := fmt.Errorf("wiring the storage: no store of %s has the domain %q, the domains are %s", controllers.File, name, list(names))
			mistakes = append(mistakes, refusal.At(unknown, cellmanifest.StorageKey, name))
		}
	}

	for _, store := range p.Spec.Stores {
		if _, wired := p.Wiring.Ports[store.Name]; wired {
			moved := fmt.Errorf("wiring port %q: it is a store, and one choice counts for all stores of a domain, so write default below %s.%s", store.Name, cellmanifest.StorageKey, store.Domain)
			mistakes = append(mistakes, refusal.At(moved, "ports", store.Name))
		}
	}

	return errors.Join(mistakes...)
}

func checkChoiceOf(domain controllers.Domain, storage map[string]WiringStorage) error {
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
