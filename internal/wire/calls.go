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

package wire

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
)

type Call struct {
	Method  string            `json:"method"`
	Request map[string]string `json:"request"`
	Reply   map[string]string `json:"reply"`
}

type Layout struct {
	Cell  string                     `json:"cell"`
	Calls map[string]configgen.Entry `json:"calls"`
}

type BoundCall struct {
	Controller controllers.Controller
	Method     controllers.Method
	Request    map[string]string
	Reply      map[string]string
}

func ReadLayout(layout map[string]any, cellDir string) (Layout, error) {
	raw, err := json.Marshal(layout)
	if err != nil {
		return Layout{}, fmt.Errorf("reading layout: %w", err)
	}

	read := Layout{}
	if err := configgen.Decode(raw, &read); err != nil {
		return Layout{}, InLayout(fmt.Errorf("reading layout: %w", err))
	}

	absolute, err := filepath.Abs(cellDir)
	if err != nil {
		return Layout{}, fmt.Errorf("finding the directory of the cell: %w", err)
	}

	name := filepath.Base(absolute)
	if read.Cell != "" && read.Cell != name {
		return Layout{}, InLayout(fmt.Errorf("reading layout: cell is %q and the directory of the cell is %s", read.Cell, name), "cell")
	}

	read.Cell = name

	return read, nil
}

func InLayout(err error, path ...any) error {
	return refusal.In(refusal.Config, refusal.At(err, path...), "layout")
}

func FieldFor(program Program, call BoundCall, offered Field) (controllers.Field, bool) {
	input, _ := program.Type(call.Method.Input)

	at := slices.IndexFunc(input.Fields, func(f controllers.Field) bool {
		renamed, isRenamed := call.Request[f.Name]

		return renamed == offered.Name || !isRenamed && f.Ident == offered.Ident
	})
	if at == -1 {
		return controllers.Field{}, false
	}

	return input.Fields[at], true
}

func Bind(calls map[string]configgen.Entry, what string, surface []string, program controllers.Spec, optional ...string) (map[string]BoundCall, []string, error) {
	bound := map[string]BoundCall{}
	called := []string{}
	mistakes := []error{}
	known := slices.Concat(surface, optional)
	isUnknown := func(name string) bool { return !slices.Contains(known, name) }

	for _, name := range slices.Sorted(maps.Keys(calls)) {
		if isUnknown(name) {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("calls names %s, the %ss are %s", name, what, strings.Join(slices.Sorted(slices.Values(known)), ", ")), name))

			continue
		}

		call, err := bind(calls[name], program)
		if err != nil {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("calls %s: %w", name, err), name))

			continue
		}

		bound[name] = call
		called = append(called, call.Controller.Name+"."+call.Method.Name)
	}

	aNameIsMisspelled := slices.ContainsFunc(slices.Collect(maps.Keys(calls)), isUnknown)

	for _, name := range surface {
		if _, given := calls[name]; !given && !aNameIsMisspelled {
			mistakes = append(mistakes, fmt.Errorf("the %s %s has no entry in calls, write method: Controller.method below %s to name the method that answers it", what, name, name))
		}
	}

	if err := errors.Join(mistakes...); err != nil {
		return nil, nil, refusal.At(err, "calls")
	}

	slices.Sort(called)

	return bound, slices.Compact(called), nil
}

func bind(declared configgen.Entry, program controllers.Spec) (BoundCall, error) {
	call := Call{}
	if err := declared.Decode(&call); err != nil {
		return BoundCall{}, err
	}

	controller, method, err := program.Call(call.Method)

	return BoundCall{Controller: controller, Method: method, Request: call.Request, Reply: call.Reply}, refusal.At(err, "method")
}
