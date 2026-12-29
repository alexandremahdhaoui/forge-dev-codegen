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

package program

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	adaptersKey      = "adapters"
	adapterPolicyKey = "adapterPolicy"
)

var (
	errPrefixIsEmpty = errors.New("envPrefix is empty, remove the key and binary gives the prefix")
	variablePrefix   = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
)

type Wiring struct {
	Binary       string                  `json:"binary"`
	EnvPrefix    *string                 `json:"envPrefix,omitempty"`
	Ports        map[string]WiringPort   `json:"ports,omitempty"`
	Drivers      map[string]WiringDriver `json:"drivers,omitempty"`
	InjectErrors *WiringSwitch           `json:"injectErrors,omitempty"`

	Storage map[string]WiringStorage `json:"storage,omitempty"`
}

func (w Wiring) PrefixOfVariables() string {
	if w.EnvPrefix != nil {
		return *w.EnvPrefix
	}

	return rustname.Upper(w.Binary)
}

type WiringSwitch struct {
	Default *bool `json:"default"`
}

type WiringStorage struct {
	Default string `json:"default"`
}

type WiringPort struct {
	Default   string  `json:"default"`
	TimeLimit *string `json:"timeLimit,omitempty"`

	Adapters map[string]WiringAdapter `json:"adapters,omitempty"`
}

type WiringAdapter struct {
	AdapterPolicy AdapterPolicy `json:"adapterPolicy"`
}

type AdapterPolicy struct {
	MaxConcurrentCalls *int64 `json:"maxConcurrentCalls,omitempty"`
}

func isALimit(number int64) bool { return number >= 1 && number <= math.MaxUint32 }

func placeOfThePolicy(trait, adapter string) []any {
	return []any{"ports", trait, adaptersKey, adapter, adapterPolicyKey}
}

func (p WiringPort) validate(trait string) error {
	for _, adapter := range slices.Sorted(maps.Keys(p.Adapters)) {
		if limit := p.Adapters[adapter].AdapterPolicy.MaxConcurrentCalls; limit != nil && !isALimit(*limit) {
			return refusal.At(
				fmt.Errorf("adapter %q of port %q: maxConcurrentCalls is %d, write a number from 1 to %d such as 50", adapter, trait, *limit, uint32(math.MaxUint32)),
				append(placeOfThePolicy(trait, adapter), cellmanifest.MaxConcurrentCallsKey)...,
			)
		}
	}

	if p.TimeLimit == nil {
		if p.Default == "" && len(p.Adapters) == 0 {
			return refusal.At(fmt.Errorf("port %q is empty, write default to choose one of several adapters, timeLimit such as 5s for a client of another server, or adapters with the adapterPolicy of an adapter that calls in parallel", trait), "ports", trait)
		}

		return nil
	}

	limit, err := time.ParseDuration(*p.TimeLimit)
	if err != nil || limit < time.Millisecond || !configgen.IsDuration(*p.TimeLimit) {
		return refusal.At(fmt.Errorf("port %q: timeLimit is %q, write a time of at least 1ms such as 5s or 500ms", trait, *p.TimeLimit), "ports", trait, cellmanifest.TimeLimitKey)
	}

	return nil
}

type WiringDriver struct {
	Enabled bool         `json:"enabled"`
	Limits  WiringLimits `json:"limits,omitzero"`
}

type WiringLimits struct {
	OpenRequests *int64 `json:"openRequests,omitempty"`
}

func (l WiringLimits) validate(driver string) error {
	if l.OpenRequests == nil || isALimit(*l.OpenRequests) {
		return nil
	}

	return refusal.At(fmt.Errorf("driver %q: openRequests is %d, write a number from 1 to %d such as 256", driver, *l.OpenRequests, uint32(math.MaxUint32)), "drivers", driver, "limits", cellmanifest.OpenRequestsKey)
}

func ParseWiring(doc []byte) (Wiring, error) {
	raw, err := yaml12.ToJSON(doc)
	if err != nil {
		return Wiring{}, fmt.Errorf("reading the wiring: %w", err)
	}

	if err := configgen.RefuseASecondDocument(doc); err != nil {
		return Wiring{}, fmt.Errorf("reading the wiring: %w", err)
	}

	var w Wiring
	if err := errors.Join(unknownKeys(doc), configgen.DecodeKnownKeys(raw, &w)); err != nil {
		return Wiring{}, fmt.Errorf("reading the wiring: %w", err)
	}

	if err := w.validate(); err != nil {
		return Wiring{}, fmt.Errorf("reading the wiring: %w", err)
	}

	return w, nil
}

func unknownKeys(doc []byte) error {
	held := map[string]any{}
	if err := yaml12.Decode(doc, &held); err != nil {
		return nil
	}

	injectErrors, _ := held["injectErrors"].(map[string]any)
	mistakes := []error{
		unknownIn(held, "binary", "drivers", "envPrefix", "injectErrors", "ports", cellmanifest.StorageKey),
		refusal.At(unknownIn(injectErrors, "default"), "injectErrors"),
	}

	if prefix, isPresent := held["envPrefix"]; isPresent && prefix == nil {
		mistakes = append(mistakes, refusal.At(errPrefixIsEmpty, "envPrefix"))
	}

	for _, section := range []struct {
		name string
		keys []string
	}{{"drivers", []string{"enabled", "limits"}}, {"ports", []string{adaptersKey, "default", cellmanifest.TimeLimitKey}}, {cellmanifest.StorageKey, []string{"default"}}} {
		entries, _ := held[section.name].(map[string]any)

		for _, name := range slices.Sorted(maps.Keys(entries)) {
			entry, _ := entries[name].(map[string]any)
			mistakes = append(mistakes, refusal.At(unknownIn(entry, section.keys...), section.name, name))

			if limits, isPresent := entry["limits"]; isPresent {
				mistakes = append(mistakes, refusal.At(checkKeysOfLimits(name, limits), section.name, name, "limits"))
			}

			if adapters, isPresent := entry[adaptersKey]; isPresent && section.name == "ports" {
				mistakes = append(mistakes, checkKeysOfAdapters(name, adapters))
			}
		}
	}

	return errors.Join(mistakes...)
}

func checkKeysOfAdapters(trait string, adapters any) error {
	given, isMap := adapters.(map[string]any)

	switch {
	case len(given) == 0 && (isMap || adapters == nil):
		return refusal.At(fmt.Errorf("port %q: adapters is empty, name an adapter with its adapterPolicy or remove adapters", trait), "ports", trait, adaptersKey)
	case !isMap:
		return nil
	}

	mistakes := []error{}

	for _, name := range slices.Sorted(maps.Keys(given)) {
		place := placeOfThePolicy(trait, name)
		adapter, isMap := given[name].(map[string]any)
		policy, isPolicy := adapter[adapterPolicyKey].(map[string]any)

		isEmpty := given[name] == nil || isMap && adapter[adapterPolicyKey] == nil || isPolicy && len(policy) == 0

		if unknown := errors.Join(refusal.At(unknownIn(adapter, adapterPolicyKey), place[:len(place)-1]...), refusal.At(unknownIn(policy, cellmanifest.MaxConcurrentCallsKey), place...)); unknown != nil {
			mistakes = append(mistakes, unknown)
		} else if isEmpty {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("adapter %q of port %q has no adapterPolicy, or its adapterPolicy is empty. Add a line such as maxConcurrentCalls: 50 below %s, or remove the adapter", name, trait, dotted(place)), place...))
		}
	}

	return errors.Join(mistakes...)
}

func dotted(place []any) string {
	names := []string{}
	for _, name := range place {
		names = append(names, fmt.Sprint(name))
	}

	return strings.Join(names, ".")
}

func checkKeysOfLimits(driver string, limits any) error {
	given, isMap := limits.(map[string]any)
	if err := unknownIn(given, cellmanifest.OpenRequestsKey); err != nil {
		return err
	}

	if limits != nil && !isMap || given[cellmanifest.OpenRequestsKey] != nil {
		return nil
	}

	return fmt.Errorf("driver %q: limits is empty. Add a line such as openRequests: 256 for a driver that answers HTTP or gRPC requests, or remove limits", driver)
}

func unknownIn(held map[string]any, known ...string) error {
	mistakes := []error{}

	for _, key := range slices.Sorted(maps.Keys(held)) {
		if !slices.Contains(known, key) {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("unknown key %q, the keys are binary, drivers, envPrefix, injectErrors, ports and storage, injectErrors has the key default, an entry of storage has the key default, an entry of ports has the keys adapters, default and timeLimit, an entry of adapters has the key adapterPolicy, adapterPolicy has the key maxConcurrentCalls, an entry of drivers has the keys enabled and limits, and limits has the key openRequests", key), key))
		}
	}

	return errors.Join(mistakes...)
}

func (w Wiring) validate() error {
	mistakes := []error{}

	switch {
	case w.Binary == "":
		mistakes = append(mistakes, refusal.At(fmt.Errorf("binary is empty, it names the binary main lands in"), "binary"))
	case !rustname.IsModuleName(rustname.Snake(w.Binary)):
		mistakes = append(mistakes, refusal.At(fmt.Errorf("binary %q is not a name Rust can spell as a module", w.Binary), "binary"))
	}

	switch {
	case w.EnvPrefix == nil:
	case *w.EnvPrefix == "":
		mistakes = append(mistakes, refusal.At(errPrefixIsEmpty, "envPrefix"))
	case !variablePrefix.MatchString(*w.EnvPrefix):
		mistakes = append(mistakes, refusal.At(fmt.Errorf("envPrefix %q starts no name of a variable, use capital letters, digits and underscores, and no digit in front", *w.EnvPrefix), "envPrefix"))
	}

	switch {
	case w.InjectErrors == nil:
	case w.InjectErrors.Default == nil:
		mistakes = append(mistakes, refusal.At(fmt.Errorf("injectErrors names no default, write default: false"), "injectErrors"))
	case *w.InjectErrors.Default:
		mistakes = append(mistakes, refusal.At(fmt.Errorf("injectErrors has default: true, and a program must never fail on request without a decision of its environment, write default: false and switch the injection on in the test environment"), "injectErrors", "default"))
	}

	for _, trait := range slices.Sorted(maps.Keys(w.Ports)) {
		mistakes = append(mistakes, w.Ports[trait].validate(trait))
	}

	for _, name := range slices.Sorted(maps.Keys(w.Drivers)) {
		mistakes = append(mistakes, w.Drivers[name].Limits.validate(name))
	}

	return errors.Join(mistakes...)
}
