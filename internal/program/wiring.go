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
	"encoding/json"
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
	adaptersKey         = "adapters"
	adapterPolicyKey    = "adapterPolicy"
	defaultOperationKey = "defaultOperation"
	exampleOfKeptEvents = "8MB"
	mainKey             = "main"
	handwritten         = "handwritten"
	valuesOfMain        = "the only value is handwritten, and without the key the generator writes main"
)

var (
	errPrefixIsEmpty = errors.New("envPrefix is empty, remove the key and binary gives the prefix")
	variablePrefix   = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
	sizeOfAList      = regexp.MustCompile(`^[1-9][0-9]{0,8}(kB|MB|GB|KiB|MiB|GiB)$`)
)

type Wiring struct {
	Binary       string                  `json:"binary"`
	EnvPrefix    *string                 `json:"envPrefix,omitempty"`
	Ports        map[string]WiringPort   `json:"ports,omitempty"`
	Drivers      map[string]WiringDriver `json:"drivers,omitempty"`
	InjectErrors *WiringSwitch           `json:"injectErrors,omitempty"`

	Storage map[string]WiringStorage `json:"storage,omitempty"`

	Main string `json:"main,omitempty"`
}

func (w Wiring) HasAHandwrittenMain() bool { return w.Main == handwritten }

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
	Default  string                   `json:"default"`
	Adapters map[string]WiringAdapter `json:"adapters,omitempty"`

	KeptEvents *string `json:"keptEvents,omitempty"`

	MisplacedTimeLimit json.RawMessage `json:"timeLimit,omitempty"`
}

type WiringAdapter struct {
	AdapterPolicy AdapterPolicy `json:"adapterPolicy"`
}

type AdapterPolicy struct {
	DefaultOperation   OperationPolicy `json:"defaultOperation,omitzero"`
	MaxConcurrentCalls *int64          `json:"maxConcurrentCalls,omitempty"`
}

type OperationPolicy struct {
	TimeLimit *string `json:"timeLimit,omitempty"`
}

func isALimit(number int64) bool { return number >= 1 && number <= math.MaxUint32 }

func isATime(text string) bool {
	limit, err := time.ParseDuration(text)

	return err == nil && limit >= time.Millisecond && configgen.IsDuration(text)
}

func placeOfTheKeptEvents(trait string) []any {
	return []any{"ports", trait, cellmanifest.KeptEventsKey}
}

func placeOfThePolicy(trait, adapter string) []any {
	return []any{"ports", trait, adaptersKey, adapter, adapterPolicyKey}
}

func placeInThePolicy(trait, adapter string, keys ...any) []any {
	return append(placeOfThePolicy(trait, adapter), keys...)
}

func placeOfTheTimeLimit(trait, adapter string) []any {
	return placeInThePolicy(trait, adapter, defaultOperationKey, cellmanifest.TimeLimitKey)
}

func (p WiringPort) validate(trait string) error {
	if p.Default == "" && len(p.Adapters) == 0 && p.KeptEvents == nil && p.MisplacedTimeLimit == nil {
		return refusal.At(fmt.Errorf("port %q is empty, write default to choose one of several adapters, write adapters with the adapterPolicy of an adapter, or write keptEvents for the events of a store", trait), "ports", trait)
	}

	mistakes := []error{}
	if size := p.KeptEvents; size != nil && !sizeOfAList.MatchString(*size) {
		mistakes = append(mistakes, refusal.At(
			fmt.Errorf("port %q: keptEvents is %q, write a number above 0 with one of the units kB, MB, GB, KiB, MiB and GiB, such as %s", trait, *size, exampleOfKeptEvents),
			placeOfTheKeptEvents(trait)...,
		))
	}

	for _, adapter := range slices.Sorted(maps.Keys(p.Adapters)) {
		mistakes = append(mistakes, p.Adapters[adapter].AdapterPolicy.validate(trait, adapter))
	}

	return errors.Join(mistakes...)
}

func (p AdapterPolicy) validate(trait, adapter string) error {
	mistakes := []error{}

	if number := p.MaxConcurrentCalls; number != nil && !isALimit(*number) {
		mistakes = append(mistakes, refusal.At(
			fmt.Errorf("adapter %q of port %q: maxConcurrentCalls is %d, write a number from 1 to %d such as 50", adapter, trait, *number, uint32(math.MaxUint32)),
			placeInThePolicy(trait, adapter, cellmanifest.MaxConcurrentCallsKey)...,
		))
	}

	if limit := p.DefaultOperation.TimeLimit; limit != nil && !isATime(*limit) {
		mistakes = append(mistakes, refusal.At(
			fmt.Errorf("adapter %q of port %q: timeLimit is %q, write a time of at least 1ms such as 5s or 500ms", adapter, trait, *limit),
			placeOfTheTimeLimit(trait, adapter)...,
		))
	}

	return errors.Join(mistakes...)
}

type WiringDriver struct {
	Enabled bool         `json:"enabled"`
	Limits  WiringLimits `json:"limits,omitzero"`
}

type WiringLimits struct {
	OpenRequests     *int64  `json:"openRequests,omitempty"`
	RequestTimeLimit *string `json:"requestTimeLimit,omitempty"`
}

var examplesOfLimits = map[string]string{cellmanifest.OpenRequestsKey: "256", cellmanifest.RequestTimeLimitKey: "30s"}

func (l WiringLimits) values() map[string]any {
	values := map[string]any{}

	if l.OpenRequests != nil {
		values[cellmanifest.OpenRequestsKey] = *l.OpenRequests
	}

	if l.RequestTimeLimit != nil {
		values[cellmanifest.RequestTimeLimitKey] = *l.RequestTimeLimit
	}

	return values
}

func placeOfALimit(driver, key string) []any { return []any{"drivers", driver, "limits", key} }

func (l WiringLimits) validate(driver string) error {
	mistakes := []error{}

	if number := l.OpenRequests; number != nil && !isALimit(*number) {
		mistakes = append(mistakes, refusal.At(
			fmt.Errorf("driver %q: openRequests is %d, write a number from 1 to %d such as 256", driver, *number, uint32(math.MaxUint32)),
			placeOfALimit(driver, cellmanifest.OpenRequestsKey)...,
		))
	}

	if limit := l.RequestTimeLimit; limit != nil && !isATime(*limit) {
		mistakes = append(mistakes, refusal.At(
			fmt.Errorf("driver %q: requestTimeLimit is %q, write a time of at least 1ms such as 30s or 500ms", driver, *limit),
			placeOfALimit(driver, cellmanifest.RequestTimeLimitKey)...,
		))
	}

	return errors.Join(mistakes...)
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
		unknownIn(held, "binary", "drivers", "envPrefix", "injectErrors", mainKey, "ports", cellmanifest.StorageKey),
		refusal.At(unknownIn(injectErrors, "default"), "injectErrors"),
	}

	if value, isPresent := held[mainKey]; isPresent && (value == nil || value == "") {
		mistakes = append(mistakes, refusal.At(fmt.Errorf("main is empty, %s", valuesOfMain), mainKey))
	}

	if prefix, isPresent := held["envPrefix"]; isPresent && prefix == nil {
		mistakes = append(mistakes, refusal.At(errPrefixIsEmpty, "envPrefix"))
	}

	for _, section := range []struct {
		name string
		keys []string
	}{{"drivers", []string{"enabled", "limits"}}, {"ports", []string{adaptersKey, "default", cellmanifest.KeptEventsKey, cellmanifest.TimeLimitKey}}, {cellmanifest.StorageKey, []string{"default"}}} {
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
		defaultOperation, _ := policy[defaultOperationKey].(map[string]any)

		isEmpty := given[name] == nil || isMap && adapter[adapterPolicyKey] == nil || isPolicy && len(policy) == 0

		unknown := errors.Join(
			refusal.At(unknownIn(adapter, adapterPolicyKey), place[:len(place)-1]...),
			refusal.At(unknownIn(policy, defaultOperationKey, cellmanifest.MaxConcurrentCallsKey), place...),
			refusal.At(unknownIn(defaultOperation, cellmanifest.TimeLimitKey), placeInThePolicy(trait, name, defaultOperationKey)...),
		)

		switch {
		case unknown != nil:
			mistakes = append(mistakes, unknown)
		case isEmpty:
			mistakes = append(mistakes, refusal.At(fmt.Errorf("adapter %q of port %q has no adapterPolicy, or its adapterPolicy is empty. Write defaultOperation or maxConcurrentCalls below %s, or remove the adapter", name, trait, dotted(place)), place...))
		default:
			mistakes = append(mistakes, refuseKeysWithoutAValue(trait, name, policy), refuseKeysWithoutAValue(trait, name, defaultOperation, defaultOperationKey))
		}
	}

	return errors.Join(mistakes...)
}

func refuseKeysWithoutAValue(trait, adapter string, held map[string]any, outside ...any) error {
	mistakes := []error{}

	for _, key := range slices.Sorted(maps.Keys(held)) {
		if inside, isMap := held[key].(map[string]any); held[key] == nil || isMap && len(inside) == 0 {
			wrong := fmt.Errorf("adapter %q of port %q: %s has no value, write a value or remove the key", adapter, trait, key)
			mistakes = append(mistakes, refusal.At(wrong, placeInThePolicy(trait, adapter, append(slices.Clone(outside), key)...)...))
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
	if err := unknownIn(given, cellmanifest.OpenRequestsKey, cellmanifest.RequestTimeLimitKey); err != nil {
		return err
	}

	if limits != nil && !isMap || given[cellmanifest.OpenRequestsKey] != nil || given[cellmanifest.RequestTimeLimitKey] != nil {
		return nil
	}

	return fmt.Errorf("driver %q: limits is empty. Write openRequests and requestTimeLimit for a driver that answers HTTP or gRPC requests, or remove limits", driver)
}

func unknownIn(held map[string]any, known ...string) error {
	mistakes := []error{}

	for _, key := range slices.Sorted(maps.Keys(held)) {
		if !slices.Contains(known, key) {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("unknown key %q, the keys are binary, drivers, envPrefix, injectErrors, main, ports and storage, injectErrors has the key default, an entry of storage has the key default, an entry of ports has the keys adapters, default and keptEvents, an entry of adapters has the key adapterPolicy, adapterPolicy has the keys defaultOperation and maxConcurrentCalls, defaultOperation has the key timeLimit, an entry of drivers has the keys enabled and limits, and limits has the keys openRequests and requestTimeLimit", key), key))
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

	if w.Main != "" && !w.HasAHandwrittenMain() {
		mistakes = append(mistakes, refusal.At(fmt.Errorf("main is %q, %s", w.Main, valuesOfMain), mainKey))
	}

	for _, trait := range slices.Sorted(maps.Keys(w.Ports)) {
		mistakes = append(mistakes, w.Ports[trait].validate(trait))
	}

	for _, name := range slices.Sorted(maps.Keys(w.Drivers)) {
		mistakes = append(mistakes, w.Drivers[name].Limits.validate(name))
	}

	return errors.Join(mistakes...)
}
