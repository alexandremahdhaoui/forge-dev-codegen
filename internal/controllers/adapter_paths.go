// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package controllers

import (
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

func (s *Spec) PathsOfAdapters() map[string]string {
	formats := map[string]string{}

	add := func(port, adapter string, config map[string]cellmanifest.ConfigField) {
		for name, field := range config {
			if field.Format != "" && field.Setting == "" {
				formats[strings.Join([]string{rustname.Snake(port), rustname.Snake(adapter), rustname.Snake(name)}, "_")] = field.Format
			}
		}
	}

	for _, port := range s.ToolPorts {
		add(port.Name, ToolAdapter, port.Config)
	}

	for _, port := range s.ConcretePorts {
		for _, adapter := range port.Adapters {
			add(port.Name, adapter.Name, adapter.Config)
		}
	}

	return formats
}
