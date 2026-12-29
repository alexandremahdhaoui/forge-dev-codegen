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

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

type Port struct {
	cellmanifest.Port
	Key        string
	Unknown    string
	Names      string
	Adapters   []Adapter
	IsInjected bool

	ReadsSetting bool

	BuiltBefore []Controller
}

type Adapter struct {
	cellmanifest.Adapter
	Word     string
	Prefix   string
	Database string

	owner string
}

func (a Adapter) KeyOf(field string) string { return ConfigKey(a.Prefix, field) }

func (p *planner) addPorts() error {
	ports, keys, err := p.portsOf(p.Controllers)
	if err := errors.Join(p.Spec.CheckTransactions(p.Merged.OnlyReads), p.checkStorage(), err); err != nil {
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

	byName := map[string]cellmanifest.AdapterEntry{}
	for _, entry := range p.Merged.Adapters {
		if earlier, taken := byName[entry.Adapter.Name]; taken {
			return nil, nil, fmt.Errorf("wiring the ports: %q and %q both provide the adapter %q, rename one of them", earlier.Cell, entry.Cell, entry.Adapter.Name)
		}

		byName[entry.Adapter.Name] = entry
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

		port, itsKeys, err := p.portOf(trait, consumed[trait][0], byName)
		if err != nil {
			mistakes = append(mistakes, err)
		}

		planned[trait] = port

		for _, key := range itsKeys {
			if !slices.ContainsFunc(keys, func(k Key) bool { return k.Key == key.Key && k.Owner == key.Owner }) {
				keys = append(keys, key)
			}
		}

		for _, adapter := range port.Adapters {
			for _, needed := range slices.Concat(adapter.Ports, p.calledBy(adapter).Ports) {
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

	p.buildCalledControllers(ports, consumers)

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

func (p *planner) calledBy(adapter Adapter) Controller {
	called, _, _ := p.Spec.Call(adapter.Calls)

	return Controller{Controller: called}
}

func (p *planner) buildCalledControllers(ports []Port, consumers []Controller) {
	built := map[string]bool{}

	for i := range ports {
		for _, adapter := range ports[i].Adapters {
			if adapter.Calls == "" {
				continue
			}

			if called := p.calledBy(adapter); !built[called.Name] {
				built[called.Name] = true
				ports[i].BuiltBefore = append(ports[i].BuiltBefore, called)
			}
		}
	}

	for i := range consumers {
		consumers[i].IsBuiltByAPort = built[consumers[i].Name]
	}
}

func (p *planner) portOf(trait, consumer string, byName map[string]cellmanifest.AdapterEntry) (Port, []Key, error) {
	chosen, err := p.choiceOf(trait, consumer, byName)
	if err != nil {
		return Port{}, nil, err
	}

	entry, provided := p.Merged.Ports[trait]
	if !provided {
		return Port{}, nil, fmt.Errorf("wiring port %q: no cell manifest declares that port trait", trait)
	}

	port := Port{Port: entry.Port, Key: chosen.Key, Unknown: chosen.Unknown, Adapters: chosen.Adapters, IsInjected: slices.Contains(p.Injected, trait)}
	port.Trait = trait
	words := []string{}
	keys := []Key{}

	for _, adapter := range port.Adapters {
		words = append(words, adapter.Word)
		port.ReadsSetting = len(port.Adapters) == 1 && len(adapter.Settings) > 0
		keys = append(keys, keysOfAnAdapter(adapter, chosen.Key, p.Wiring.Ports[trait])...)
	}

	port.Names = list(words)

	if port.ReadsSetting {
		return port, keys, nil
	}

	return port, append(keys, Key{Key: chosen.Key, Owner: chosen.Owner, Type: "string", Default: chosen.Default, Description: chosen.Description}), nil
}

func keysOfAnAdapter(adapter Adapter, choice string, wired WiringPort) []Key {
	keys := []Key{}

	for _, field := range sortedKeys(adapter.Config) {
		declared := adapter.Config[field]

		switch declared.Wiring {
		case cellmanifest.TimeLimitKey:
			declared.Type, declared.Format, declared.Default = cellmanifest.FieldTypeString, cellmanifest.FormatDuration, *wired.TimeLimit
		case cellmanifest.MaxConcurrentCallsKey:
			declared.Default = *wired.Adapters[adapter.Name].AdapterPolicy.MaxConcurrentCalls
		}

		keys = append(keys, DeclaredKey(adapter.KeyOf(field), adapter.owner, declared).PickedBy(choice, adapter.Word))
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

func (p *planner) adaptersOf(trait, consumer string) ([]string, string, error) {
	provided := []string{}
	parallel := []string{}
	isAClient := false

	for _, entry := range p.Merged.Adapters {
		if entry.Adapter.Implements == trait {
			provided = append(provided, entry.Adapter.Name)

			if entry.Adapter.Calls != "" {
				parallel = append(parallel, entry.Adapter.Name)
			}

			isAClient = isAClient || entry.Adapter.Config[cellmanifest.TimeLimitField].Wiring == cellmanifest.TimeLimitKey
		}
	}

	slices.Sort(provided)

	if len(provided) == 0 {
		return nil, "", fmt.Errorf("wiring the ports: %s consumes port %q and no cell provides an adapter for it", consumer, trait)
	}

	block, isWired := p.Wiring.Ports[trait]
	if err := errors.Join(checkTimeLimit(trait, isAClient, len(parallel) > 0, block), checkPolicies(trait, provided, parallel, block)); err != nil {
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
		return provided, provided[0], nil
	case len(provided) == 1 && (block.TimeLimit != nil || len(block.Adapters) > 0):
		return nil, "", refusal.At(fmt.Errorf("wiring port %q: %s is its only adapter, so default chooses nothing, remove default", trait, provided[0]), "ports", trait, "default")
	case len(provided) == 1:
		return nil, "", refusal.At(fmt.Errorf("wiring port %q: %s is its only adapter, so the entry chooses nothing, remove the entry", trait, provided[0]), "ports", trait)
	case slices.Contains(provided, block.Default):
		return provided, block.Default, nil
	default:
		return nil, "", refusal.At(fmt.Errorf(
			"wiring port %q: the default is %q, which no cell provides, the cells provide %s",
			trait, block.Default, list(provided),
		), "ports", trait, "default")
	}
}

func checkTimeLimit(trait string, isAClient, callsInParallel bool, block WiringPort) error {
	switch {
	case isAClient && block.TimeLimit == nil:
		return refusal.At(fmt.Errorf("port %q calls another server and has no timeLimit. Add a line such as timeLimit: 5s below ports.%s", trait, trait), "ports", trait, cellmanifest.TimeLimitKey)
	case callsInParallel && block.TimeLimit != nil:
		return refusal.At(fmt.Errorf("port %q calls in parallel, and nothing can stop a call that already runs, so remove timeLimit. The clients of the called method have their own timeLimit", trait), "ports", trait, cellmanifest.TimeLimitKey)
	case !isAClient && block.TimeLimit != nil:
		return refusal.At(fmt.Errorf("port %q waits for no other server, so timeLimit limits nothing, remove timeLimit", trait), "ports", trait, cellmanifest.TimeLimitKey)
	default:
		return nil
	}
}

func checkPolicies(trait string, provided, parallel []string, block WiringPort) error {
	mistakes := []error{}

	for _, adapter := range sortedKeys(block.Adapters) {
		place := placeOfThePolicy(trait, adapter)

		switch {
		case !slices.Contains(provided, adapter):
			mistakes = append(mistakes, refusal.At(fmt.Errorf("port %q has no adapter %q, the adapters are %s", trait, adapter, list(provided)), place[:len(place)-1]...))
		case !slices.Contains(parallel, adapter):
			mistakes = append(mistakes, refusal.At(fmt.Errorf("adapter %q of port %q calls nothing in parallel, so maxConcurrentCalls limits nothing, remove the adapter", adapter, trait), append(place, cellmanifest.MaxConcurrentCallsKey)...))
		}
	}

	if len(mistakes) > 0 {
		return errors.Join(mistakes...)
	}

	for _, adapter := range parallel {
		if place := placeOfThePolicy(trait, adapter); block.Adapters[adapter].AdapterPolicy.MaxConcurrentCalls == nil {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("port %q calls in parallel and has no maxConcurrentCalls. Add a line such as maxConcurrentCalls: 50 below %s", trait, dotted(place)), place...))
		}
	}

	return errors.Join(mistakes...)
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
