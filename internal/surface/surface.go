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

package surface

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
)

type Command struct {
	Name        string
	GoName      string
	SnakeName   string
	Description string
}

func Commands(layout map[string]interface{}) ([]Command, error) {
	raw, ok := layout["commands"].([]interface{})
	if !ok || len(raw) == 0 {
		return nil, refusal.In(refusal.Config, fmt.Errorf("at least one command is required"), "layout", "commands")
	}

	commands := make([]Command, 0, len(raw))
	mistakes := []error{}

	for i, entry := range raw {
		m, ok := entry.(map[string]interface{})
		if !ok {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("entry %d is not an object", i), i))

			continue
		}

		name, _ := m["name"].(string)
		if name == "" {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("entry %d has no name", i), i))
		}

		description, _ := m["description"].(string)

		commands = append(commands, Command{
			Name:        name,
			GoName:      Pascal(name),
			SnakeName:   Snake(name),
			Description: description,
		})
	}

	if err := errors.Join(mistakes...); err != nil {
		return nil, refusal.In(refusal.Config, err, "layout", "commands")
	}

	sort.Slice(commands, func(i, j int) bool { return commands[i].Name < commands[j].Name })

	return commands, nil
}

func Pascal(s string) string {
	var b strings.Builder

	up := true

	for _, r := range s {
		switch {
		case r == '-' || r == '_' || r == '.' || r == ' ':
			up = true
		case up:
			b.WriteRune(unicode.ToUpper(r))
			up = false
		default:
			b.WriteRune(r)
		}
	}

	return b.String()
}

func Camel(s string) string {
	p := Pascal(s)
	if p == "" {
		return p
	}

	return strings.ToLower(p[:1]) + p[1:]
}

func Snake(s string) string {
	return strings.NewReplacer("-", "_", ".", "_", " ", "_").Replace(s)
}
