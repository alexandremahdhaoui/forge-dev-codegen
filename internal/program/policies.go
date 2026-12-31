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
	"fmt"
	"slices"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/repeats"
)

const (
	PoliciesFile = "zz_generated.adapter_policies.yaml"

	formatOfThePolicies = 1
	aboutThePolicies    = `# These numbers are the defaults of the author, computed from wiring.yaml.
# A flag or an environment variable can replace a number on a running machine.
# This file does not know such a replacement.
`
)

type finalPolicies struct {
	FormatVersion int                  `json:"formatVersion"`
	Program       string               `json:"program"`
	Ports         map[string]finalPort `json:"ports"`
}

type finalPort struct {
	Adapters map[string]finalAdapter `json:"adapters"`
}

type finalAdapter struct {
	MaxConcurrentCalls *int64                    `json:"maxConcurrentCalls,omitempty"`
	Operations         map[string]finalOperation `json:"operations"`
}

type finalOperation struct {
	MayBeRepeated bool         `json:"mayBeRepeated"`
	TimeLimit     string       `json:"timeLimit"`
	Retries       finalRetries `json:"retries"`
}

type finalRetries struct {
	MaxRetries         int           `json:"maxRetries"`
	ExponentialBackoff *finalBackoff `json:"exponentialBackoff,omitempty"`
}

type finalBackoff struct {
	InitialDelay  string   `json:"initialDelay"`
	LargestDelays []string `json:"largestDelays"`
}

func (p Plan) Policies() (string, error) {
	final := finalPolicies{FormatVersion: formatOfThePolicies, Program: p.Document.Binary, Ports: map[string]finalPort{}}

	ports := slices.Clone(p.Ports)
	for _, command := range p.Commands {
		ports = append(ports, command.Ports...)
	}

	for _, port := range ports {
		adapters := map[string]finalAdapter{}

		for _, adapter := range port.Adapters {
			if waitsForAnAnswer(adapter.Adapter) && len(adapter.Operations) == 0 {
				return "", fmt.Errorf("adapter %q of port %q waits for an answer, and its cell manifest names no operations", adapter.Name, port.Trait)
			}

			if adapter.hasAPolicy() {
				adapters[adapter.Name] = finalAdapter{MaxConcurrentCalls: adapter.Policy.MaxConcurrentCalls, Operations: adapter.finalOperations()}
			}
		}

		if len(adapters) > 0 {
			final.Ports[port.Trait] = finalPort{Adapters: adapters}
		}
	}

	if len(final.Ports) == 0 {
		return "", nil
	}

	body, err := yaml.Marshal(final)
	if err != nil {
		return "", fmt.Errorf("writing %s: %w", PoliciesFile, err)
	}

	return p.Document.Header + "\n" + aboutThePolicies + string(body), nil
}

func (a Adapter) finalOperations() map[string]finalOperation {
	operations := map[string]finalOperation{}
	if a.Policy.DefaultOperation.TimeLimit == nil {
		return operations
	}

	for _, declared := range a.Operations {
		operation := finalOperation{TimeLimit: *a.Policy.DefaultOperation.TimeLimit, MayBeRepeated: declared.MayBeRepeated}
		if declared.MayBeRepeated {
			delays := repeats.DelaysOfARead()
			operation.Retries = finalRetries{MaxRetries: len(delays), ExponentialBackoff: &finalBackoff{InitialDelay: delays[0], LargestDelays: delays}}
		}

		operations[declared.Name] = operation
	}

	return operations
}
