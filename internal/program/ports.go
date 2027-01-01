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
	"maps"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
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
	Policy   AdapterPolicy

	KeptEvents *string

	owner string
}

func (a Adapter) KeyOf(field string) string {
	if setting := a.Config[field].Setting; setting != "" {
		return rustname.Snake(setting)
	}

	if a.Config[field].Wiring == cellmanifest.TimeLimitKey {
		return ConfigKey(a.Prefix, defaultOperationKey, cellmanifest.TimeLimitKey)
	}

	return ConfigKey(a.Prefix, field)
}

func (a Adapter) hasAPolicy() bool {
	return waitsForAnAnswer(a.Adapter) || a.Policy.MaxConcurrentCalls != nil
}

func (a Adapter) HasAnOptionalLimit() bool { return limitsItsCalls(a.Adapter) && a.Calls == "" }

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
		keys = append(keys, keysOfAnAdapter(adapter, chosen.Key)...)
	}

	port.Names = list(words)

	if port.ReadsSetting {
		return port, keys, nil
	}

	return port, append(keys, Key{Key: chosen.Key, Owner: chosen.Owner, Type: "string", Default: chosen.Default, Description: chosen.Description}), nil
}

func keysOfAnAdapter(adapter Adapter, choice string) []Key {
	keys := []Key{}

	for _, field := range sortedKeys(adapter.Config) {
		declared := adapter.Config[field]
		if declared.Setting != "" {
			continue
		}

		switch declared.Wiring {
		case cellmanifest.TimeLimitKey:
			declared.Type, declared.Format, declared.Default = cellmanifest.FieldTypeString, cellmanifest.FormatDuration, *adapter.Policy.DefaultOperation.TimeLimit
		case cellmanifest.MaxConcurrentCallsKey:
			if adapter.Policy.MaxConcurrentCalls == nil {
				continue
			}

			declared.Default = *adapter.Policy.MaxConcurrentCalls
		case cellmanifest.KeptEventsKey:
			declared.Default = *adapter.KeptEvents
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
	adapters := map[string]cellmanifest.Adapter{}

	for _, entry := range p.Merged.Adapters {
		if entry.Adapter.Implements == trait {
			adapters[entry.Adapter.Name] = entry.Adapter
		}
	}

	provided := sortedKeys(adapters)
	if len(provided) == 0 {
		return nil, "", fmt.Errorf("wiring the ports: %s consumes port %q and no cell provides an adapter for it", consumer, trait)
	}

	block, isWired := p.Wiring.Ports[trait]
	if err := errors.Join(checkPolicies(trait, adapters, block), checkKeptEvents(trait, adapters, block.KeptEvents)); err != nil {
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
	case len(provided) == 1 && (len(block.Adapters) > 0 || block.KeptEvents != nil):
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

func checkKeptEvents(trait string, adapters map[string]cellmanifest.Adapter, size *string) error {
	keepsEvents := slices.ContainsFunc(slices.Collect(maps.Values(adapters)), func(adapter cellmanifest.Adapter) bool {
		return adapter.Config[cellmanifest.KeptEventsField].Wiring == cellmanifest.KeptEventsKey
	})

	switch {
	case keepsEvents && size == nil:
		return refusal.At(fmt.Errorf(
			"port %q keeps the last events for all its streams and has no keptEvents. Add a line such as keptEvents: %s below ports.%s", trait, exampleOfKeptEvents, trait,
		), placeOfTheKeptEvents(trait)...)
	case !keepsEvents && size != nil:
		return refusal.At(fmt.Errorf("port %q keeps no events, so keptEvents limits nothing, remove keptEvents", trait), placeOfTheKeptEvents(trait)...)
	default:
		return nil
	}
}

func waitsForAnAnswer(adapter cellmanifest.Adapter) bool {
	return adapter.Config[cellmanifest.TimeLimitField].Wiring == cellmanifest.TimeLimitKey
}

func limitsItsCalls(adapter cellmanifest.Adapter) bool {
	return adapter.Config[cellmanifest.MaxConcurrentCallsField].Wiring == cellmanifest.MaxConcurrentCallsKey
}

func checkPolicies(trait string, adapters map[string]cellmanifest.Adapter, block WiringPort) error {
	if block.MisplacedTimeLimit != nil {
		return refuseAMisplacedTimeLimit(trait, adapters)
	}

	mistakes := []error{}

	for _, name := range sortedKeys(block.Adapters) {
		adapter, isProvided := adapters[name]
		if !isProvided {
			place := placeOfThePolicy(trait, name)
			unknown := fmt.Errorf("port %q has no adapter %q, the adapters are %s", trait, name, list(sortedKeys(adapters)))
			mistakes = append(mistakes, refusal.At(unknown, place[:len(place)-1]...))

			continue
		}

		mistakes = append(mistakes, refuseUselessKeys(trait, adapter, block.Adapters[name].AdapterPolicy))
	}

	if err := errors.Join(mistakes...); err != nil {
		return err
	}

	for _, name := range sortedKeys(adapters) {
		mistakes = append(mistakes, refuseMissingKeys(trait, adapters[name], block.Adapters[name].AdapterPolicy))
	}

	return errors.Join(mistakes...)
}

func refuseAMisplacedTimeLimit(trait string, adapters map[string]cellmanifest.Adapter) error {
	places := []string{}

	for _, name := range sortedKeys(adapters) {
		if waitsForAnAnswer(adapters[name]) {
			places = append(places, dotted(placeInThePolicy(trait, name, defaultOperationKey)))
		}
	}

	advice := "write timeLimit below " + strings.Join(places, " and below ")
	if len(places) == 0 {
		advice = "remove timeLimit, because no adapter of the port has a timeLimit"
	}

	return refusal.At(fmt.Errorf("unknown key %q below ports.%s, %s", cellmanifest.TimeLimitKey, trait, advice), "ports", trait, cellmanifest.TimeLimitKey)
}

func refuseUselessKeys(trait string, adapter cellmanifest.Adapter, policy AdapterPolicy) error {
	mistakes := []error{}

	if policy.DefaultOperation.TimeLimit != nil && !waitsForAnAnswer(adapter) {
		reason := "waits for no answer, so timeLimit limits nothing, remove defaultOperation"
		if adapter.Calls != "" {
			reason = "calls in parallel, and nothing can stop a call that already runs, so remove defaultOperation. The clients of the called method have their own timeLimit"
		}

		mistakes = append(mistakes, refusal.At(fmt.Errorf("adapter %q of port %q %s", adapter.Name, trait, reason), placeOfTheTimeLimit(trait, adapter.Name)...))
	}

	if policy.MaxConcurrentCalls != nil && !limitsItsCalls(adapter) {
		mistakes = append(mistakes, refusal.At(
			fmt.Errorf("adapter %q of port %q takes no maxConcurrentCalls, remove maxConcurrentCalls", adapter.Name, trait),
			placeInThePolicy(trait, adapter.Name, cellmanifest.MaxConcurrentCallsKey)...,
		))
	}

	return errors.Join(mistakes...)
}

func refuseMissingKeys(trait string, adapter cellmanifest.Adapter, policy AdapterPolicy) error {
	place := placeOfThePolicy(trait, adapter.Name)

	switch {
	case waitsForAnAnswer(adapter) && policy.DefaultOperation.TimeLimit == nil:
		return refusal.At(fmt.Errorf("adapter %q of port %q waits for an answer and has no timeLimit. Add a line such as timeLimit: 5s below %s", adapter.Name, trait, dotted(append(place, defaultOperationKey))), place...)
	case adapter.Calls != "" && policy.MaxConcurrentCalls == nil:
		return refusal.At(fmt.Errorf("adapter %q of port %q calls in parallel and has no maxConcurrentCalls. Add a line such as maxConcurrentCalls: 50 below %s", adapter.Name, trait, dotted(place)), place...)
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
