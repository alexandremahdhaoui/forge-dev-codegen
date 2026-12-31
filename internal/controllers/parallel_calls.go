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
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layoutports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
)

const (
	ParallelKind    = "callInParallel"
	ParallelAdapter = "threads"

	callsKey = "calls"
)

type ParallelPort struct {
	Name   string
	Calls  string
	Input  string
	Answer *Shape
}

func (s *Spec) addParallelPort(declared layoutports.Spec) error {
	port, err := s.parallelPort(declared)
	if err != nil {
		return fmt.Errorf("%s port %q: %w", ParallelKind, declared.Name, err)
	}

	s.ParallelPorts = append(s.ParallelPorts, port)

	return nil
}

func (s *Spec) parallelPort(declared layoutports.Spec) (ParallelPort, error) {
	if declared.Adapters == nil || !slices.Equal(*declared.Adapters, []string{ParallelAdapter}) {
		return ParallelPort{}, fmt.Errorf("adapters is a list with the one name %s", ParallelAdapter)
	}

	raw, err := json.Marshal(declared.Settings)
	if err != nil {
		return ParallelPort{}, fmt.Errorf("reading spec: %w", err)
	}

	if _, err := keysOf(raw, callsKey); err != nil {
		return ParallelPort{}, fmt.Errorf("spec: %w", err)
	}

	call, _ := declared.Settings[callsKey].(string)

	_, method, err := s.Call(call)
	if err != nil {
		return ParallelPort{}, fmt.Errorf("calls: %w", err)
	}

	switch {
	case method.Input == "":
		return ParallelPort{}, fmt.Errorf("calls: %s has no input, and each entry of the list is the input of one call", call)
	case method.Subject:
		return ParallelPort{}, fmt.Errorf("calls: %s carries subject: true, and only a driver checks a ticket", call)
	case method.Changes:
		return ParallelPort{}, fmt.Errorf("calls: %s carries changes: true, and only a command can show the changes and ask", call)
	case method.FailsAfter:
		return ParallelPort{}, fmt.Errorf("calls: %s carries failAfter: true, and only a command gives an answer together with a failure", call)
	case method.Stream != "":
		return ParallelPort{}, fmt.Errorf("calls: %s gives a stream, and each call gives one answer", call)
	}

	return ParallelPort{Name: declared.Name, Calls: call, Input: method.Input, Answer: method.Answer}, nil
}

func (s *Spec) calledBy(c Controller) []Controller {
	called := []Controller{}

	for _, port := range s.ParallelPorts {
		if slices.Contains(c.Ports, port.Name) {
			controller, _, _ := s.Call(port.Calls)
			called = append(called, controller)
		}
	}

	return called
}

func (s *Spec) checkParallelPorts() error {
	for _, c := range s.Controllers {
		if len(s.calledBy(c)) == 0 {
			continue
		}

		if err := s.checkCaller(c); err != nil {
			return refusal.At(fmt.Errorf("controller %q: %w", c.Name, err), "controllers", c.Name, "ports")
		}
	}

	return nil
}

func (s *Spec) checkCaller(c Controller) error {
	if circle := s.circleFrom(c, []string{c.Name}); circle != nil {
		return fmt.Errorf("the ports of the kind %s call each other in a circle: %s", ParallelKind, strings.Join(circle, ", "))
	}

	if store, holdsAStore := find(s.Stores, func(store Store) bool { return slices.Contains(c.Ports, store.Name) }); holdsAStore {
		return fmt.Errorf("it lists the store %s and a port of the kind %s. An open transaction of this controller holds the database, so each call that needs the database waits and then fails. Move the store to another controller", store.Name, ParallelKind)
	}

	if method, changes := find(c.Methods, func(m Method) bool { return m.Changes }); changes {
		return fmt.Errorf("its method %s carries changes: true and it lists a port of the kind %s. The called methods save their rows before the user agrees to the list of changes. Move the method to another controller", method.Name, ParallelKind)
	}

	return nil
}

func (s *Spec) circleFrom(c Controller, path []string) []string {
	for _, called := range s.calledBy(c) {
		longer := append(slices.Clone(path), called.Name)

		if called.Name == path[0] {
			return longer
		}

		if slices.Contains(path, called.Name) {
			continue
		}

		if circle := s.circleFrom(called, longer); circle != nil {
			return circle
		}
	}

	return nil
}
