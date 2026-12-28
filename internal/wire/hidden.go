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

package wire

import (
	"maps"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
)

func (c *Converter) hide(message string, outside Field, inside controllers.Field) {
	if message == "" || !inside.IsHidden() {
		return
	}

	if c.hidden == nil {
		c.hidden = map[string]map[string]bool{}
	}

	if c.hidden[message] == nil {
		c.hidden[message] = map[string]bool{}
	}

	c.hidden[message][outside.Name] = true
}

func (c *Converter) HidesAField(message string) bool { return len(c.hidden[message]) > 0 }

func (c *Converter) MessagesWithHiddenFields() []string { return slices.Sorted(maps.Keys(c.hidden)) }

func (c *Converter) HidingDebugs() []string {
	debugs := []string{}

	for _, name := range c.MessagesWithHiddenFields() {
		m := c.Messages[name]
		fields := ""

		for _, f := range m.Fields {
			shown := "&self." + f.Ident
			if c.hidden[name][f.Name] {
				shown = `&format_args!("hidden")`
			}

			fields += "            .field(\"" + strings.TrimPrefix(f.Ident, "r#") + "\", " + shown + ")\n"
		}

		debugs = append(debugs, "impl std::fmt::Debug for "+m.Rust+" {\n"+
			"    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {\n"+
			"        f.debug_struct(\""+m.Rust[strings.LastIndex(m.Rust, ":")+1:]+"\")\n"+fields+
			"            .finish()\n    }\n}\n")
	}

	return debugs
}
