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
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

type Port struct {
	cellmanifest.Port
	Names      string
	Adapters   []cellmanifest.Adapter
	IsInjected bool

	ReadsSetting bool
}

func (p *planner) addPorts() error {
	ports, keys, err := p.portsOf(p.Controllers)
	if err != nil {
		return err
	}

	p.Ports = ports
	p.addKeys(keys...)

	return nil
}

func (p *planner) portsOf(consumers []Controller) ([]Port, []Key, error) {
	consumed := map[string][]string{}

	for _, c := range consumers {
		for _, trait := range c.Ports {
			consumed[trait] = append(consumed[trait], fmt.Sprintf("controller %q", c.Trait()))
		}
	}

	cellOf := map[string]string{}
	for _, entry := range p.Merged.Adapters {
		if earlier, taken := cellOf[entry.Adapter.Name]; taken {
			return nil, nil, fmt.Errorf("wiring the ports: %q and %q both provide the adapter %q, rename one of them", earlier, entry.Cell, entry.Adapter.Name)
		}

		cellOf[entry.Adapter.Name] = entry.Cell
	}

	planned := map[string]Port{}
	needs := map[string][]string{}
	queue := sortedKeys(consumed)
	mistakes := []error{}
	keys := []Key{}

	for len(queue) > 0 {
		trait := queue[0]
		queue = queue[1:]

		if _, done := planned[trait]; done {
			continue
		}

		port, itsKeys, err := p.portOf(trait, consumed[trait][0])
		if err != nil {
			mistakes = append(mistakes, err)
		}

		planned[trait] = port
		keys = append(keys, itsKeys...)

		for _, adapter := range port.Adapters {
			for _, needed := range adapter.Ports {
				consumed[needed] = append(consumed[needed], fmt.Sprintf("adapter %q", adapter.Name))
				needs[trait] = append(needs[trait], needed)
				queue = append(queue, needed)
			}
		}
	}

	if err := errors.Join(mistakes...); err != nil {
		return nil, nil, err
	}

	ports, err := inOrderOfTheirNeeds(planned, needs)
	if err != nil {
		return nil, nil, err
	}

	if slices.ContainsFunc(ports, func(port Port) bool { return port.IsInjected }) {
		keys = append(keys, Key{
			Key:         InjectErrorsKey,
			Owner:       "injectErrors of the wiring",
			Type:        "boolean",
			Default:     false,
			Description: "Whether a test can make a port fail, only a test environment sets true",
		})
	}

	return ports, keys, nil
}

func (p *planner) portOf(trait, consumer string) (Port, []Key, error) {
	adapters, chosen, err := p.adaptersOf(trait, consumer)
	if err != nil {
		return Port{}, nil, err
	}

	entry, provided := p.Merged.Ports[trait]
	if !provided {
		return Port{}, nil, fmt.Errorf("wiring port %q: no cell manifest declares that port trait", trait)
	}

	port := Port{
		Port: entry.Port, Names: list(namesOf(adapters)), Adapters: adapters, IsInjected: slices.Contains(p.Injected, trait),
		ReadsSetting: len(adapters) == 1 && len(adapters[0].Settings) > 0,
	}
	port.Trait = trait
	keys := []Key{}

	for _, adapter := range adapters {
		keys = append(keys, keysOfAnAdapter(adapter, p.Wiring.Ports[trait].TimeLimit)...)
	}

	if port.ReadsSetting {
		return port, keys, nil
	}

	return port, append(keys, Key{
		Key:         ConfigKey(trait),
		Owner:       fmt.Sprintf("port %q", trait),
		Type:        "string",
		Default:     chosen,
		Description: "Which " + trait + " adapter to build, one of " + port.Names,
	}), nil
}

func keysOfAnAdapter(adapter cellmanifest.Adapter, timeLimit *string) []Key {
	keys := []Key{}

	for _, field := range sortedKeys(adapter.Config) {
		declared := adapter.Config[field]
		if declared.Wiring == cellmanifest.TimeLimitKey {
			declared.Type, declared.Format, declared.Default = cellmanifest.FieldTypeString, cellmanifest.FormatDuration, *timeLimit
		}

		key := DeclaredKey(ConfigKey(adapter.Name, field), fmt.Sprintf("adapter %q", adapter.Name), declared)
		keys = append(keys, key.PickedBy(ConfigKey(adapter.Implements), adapter.NameInTheWiring()))
	}

	return keys
}

func inOrderOfTheirNeeds(planned map[string]Port, needs map[string][]string) ([]Port, error) {
	order := []Port{}
	built := map[string]bool{}

	for len(order) < len(planned) {
		waiting, builtBefore := []string{}, len(order)

		for _, trait := range sortedKeys(planned) {
			switch {
			case built[trait]:
			case slices.ContainsFunc(needs[trait], func(needed string) bool { return !built[needed] }):
				waiting = append(waiting, trait)
			default:
				built[trait] = true
				order = append(order, planned[trait])
			}
		}

		if len(order) == builtBefore {
			return nil, fmt.Errorf(
				"wiring the ports: the adapters of %s consume each other in a cycle, an adapter cannot need the port it answers",
				list(waiting),
			)
		}
	}

	return order, nil
}

func namesOf(adapters []cellmanifest.Adapter) []string {
	names := make([]string, 0, len(adapters))
	for _, adapter := range adapters {
		names = append(names, adapter.NameInTheWiring())
	}

	return names
}

func (p *planner) adaptersOf(trait, consumer string) ([]cellmanifest.Adapter, string, error) {
	adapters := []cellmanifest.Adapter{}
	isAClient := false

	for _, entry := range p.Merged.Adapters {
		if entry.Adapter.Implements == trait {
			adapters = append(adapters, entry.Adapter)
			isAClient = isAClient || entry.Adapter.Config[cellmanifest.TimeLimitField].Wiring == cellmanifest.TimeLimitKey
		}
	}

	slices.SortFunc(adapters, func(a, b cellmanifest.Adapter) int { return strings.Compare(a.Name, b.Name) })

	provided := namesOf(adapters)

	if len(provided) == 0 {
		return nil, "", fmt.Errorf("wiring the ports: %s consumes port %q and no cell provides an adapter for it", consumer, trait)
	}

	block, isWired := p.Wiring.Ports[trait]
	if err := checkTimeLimit(trait, isAClient, block); err != nil {
		return nil, "", err
	}

	switch {
	case block.Default == "" && len(provided) > 1:
		place := []any{"ports"}
		if isWired {
			place = append(place, trait)
		}

		return nil, "", refusal.At(fmt.Errorf(
			"wiring the ports: %s consumes port %q, the cells provide %s for it and the wiring names no choice",
			consumer, trait, list(provided),
		), place...)
	case block.Default == "":
		return adapters, provided[0], nil
	case len(provided) == 1 && block.TimeLimit != nil:
		return nil, "", refusal.At(fmt.Errorf("wiring port %q: %s is its only adapter, so default chooses nothing, remove default", trait, provided[0]), "ports", trait, "default")
	case len(provided) == 1:
		return nil, "", refusal.At(fmt.Errorf("wiring port %q: %s is its only adapter, so the entry chooses nothing, remove the entry", trait, provided[0]), "ports", trait)
	case slices.Contains(provided, block.Default):
		return adapters, block.Default, nil
	default:
		return nil, "", refusal.At(fmt.Errorf(
			"wiring port %q: the default is %q, which no cell provides, the cells provide %s",
			trait, block.Default, list(provided),
		), "ports", trait, "default")
	}
}

func checkTimeLimit(trait string, isAClient bool, block WiringPort) error {
	switch {
	case isAClient && block.TimeLimit == nil:
		return refusal.At(fmt.Errorf("port %q calls another server and has no timeLimit. Add a line such as timeLimit: 5s below ports.%s", trait, trait), "ports", trait, cellmanifest.TimeLimitKey)
	case !isAClient && block.TimeLimit != nil:
		return refusal.At(fmt.Errorf("port %q waits for no other server, so timeLimit limits nothing, remove timeLimit", trait), "ports", trait, cellmanifest.TimeLimitKey)
	default:
		return nil
	}
}

func (p *planner) refuseChoicesWithoutAPort() error {
	consumed := map[string]bool{}

	for _, port := range p.Ports {
		consumed[port.Trait] = true
	}

	for _, c := range p.Commands {
		for _, port := range c.Ports {
			consumed[port.Trait] = true
		}
	}

	mistakes := []error{}

	for _, trait := range sortedKeys(p.Wiring.Ports) {
		if !consumed[trait] {
			unused := fmt.Errorf("wiring port %q: no controller and no adapter consumes this port, the consumed ports are %s", trait, list(sortedKeys(consumed)))
			mistakes = append(mistakes, refusal.At(unused, "ports", trait))
		}
	}

	return errors.Join(mistakes...)
}
