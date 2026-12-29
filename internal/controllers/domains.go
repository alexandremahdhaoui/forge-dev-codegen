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

package controllers

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

type Domain struct {
	Name   string
	Kinds  []string
	Stores []string
}

func (d Domain) String() string { return d.Name + " with " + list(d.Stores) }

func domainsOf(stores []Store) []Domain {
	domains := []Domain{}

	for _, store := range stores {
		at := slices.IndexFunc(domains, func(d Domain) bool { return d.Name == store.Domain })
		if at == -1 {
			domains = append(domains, Domain{Name: store.Domain, Kinds: slices.Sorted(slices.Values(store.Adapters))})
			at = len(domains) - 1
		}

		domains[at].Stores = append(domains[at].Stores, store.Name)
	}

	slices.SortFunc(domains, func(a, b Domain) int { return strings.Compare(a.Name, b.Name) })

	return domains
}

func (s *Spec) Domains() []Domain { return domainsOf(s.Stores) }

func (s *Spec) DomainOf(store Store) Domain {
	domain, _ := find(s.Domains(), func(d Domain) bool { return d.Name == store.Domain })

	return domain
}

func (s *Spec) checkDomains() error {
	names := []string{}
	for _, domain := range s.Domains() {
		names = append(names, domain.Name)
	}

	if err := refuseEqualNames(names); err != nil {
		return refusal.At(fmt.Errorf("stores: %w", err), "stores")
	}

	mistakes := []error{}

	for _, store := range s.Stores {
		domain := s.DomainOf(store)
		if kinds := slices.Sorted(slices.Values(store.Adapters)); !slices.Equal(kinds, domain.Kinds) {
			mistakes = append(mistakes, refusal.At(fmt.Errorf(
				"store %q: it has the adapters %s, and the store %s of the same domain %s has %s. One setting chooses the adapter of every store of a domain, so give them the same adapters",
				store.Name, list(kinds), domain.Stores[0], domain.Name, list(domain.Kinds),
			), "stores", store.Name, "adapters"))
		}
	}

	return errors.Join(mistakes...)
}

func (s *Spec) storesThatCanChange(c Controller) []Store {
	return slices.DeleteFunc(slices.Clone(s.Stores), func(store Store) bool { return !slices.Contains(c.Ports, store.Name) })
}

func (s *Spec) CheckTransactions(onlyReads func(controller, method string) bool) error {
	mistakes := []error{}

	for _, c := range s.Controllers {
		domains := domainsOf(s.storesThatCanChange(c))
		if len(domains) < 2 {
			continue
		}

		shown := []string{}
		for _, domain := range domains {
			shown = append(shown, domain.String())
		}

		for _, method := range c.Methods {
			if !onlyReads(c.Name, method.Name) {
				mistakes = append(mistakes, refusal.In(refusal.Controllers, fmt.Errorf(
					"controller %q: the method %s can change tables of the domains %s. A method runs in one transaction, and a transaction cannot span two databases. When these tables belong together, give their stores the same %s. When the tables belong to separate domains, split the controller",
					c.Name, method.Name, strings.Join(shown, " and "), cellmanifest.StorageKey,
				), "controllers", c.Name, "methods", method.Name))
			}
		}
	}

	return errors.Join(mistakes...)
}
