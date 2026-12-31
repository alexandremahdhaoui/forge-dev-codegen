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
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

type Flag struct {
	Key      string
	Name     string
	Short    string
	Value    string
	Switch   bool
	Required bool
	Repeats  bool
	Secret   bool
	Help     string
}

func FlagOf(key configgen.Key, property map[string]any) Flag {
	value := map[configgen.Type]string{
		configgen.TypeInt:      "INTEGER",
		configgen.TypeBool:     "true|false",
		configgen.TypeDuration: "DURATION",
		configgen.TypeEnum:     strings.Join(key.Values, "|"),
		configgen.TypeMap:      "NAME=TEXT",
	}[key.Type]

	switch {
	case key.ConfigFile:
		value = "FILE"
	case cellmanifest.IsPath(property), property["format"] == cellmanifest.FormatFile:
		value = strings.ToUpper(fmt.Sprint(property["format"]))
	case value == "":
		value = "TEXT"
	}

	short, _ := property[cellmanifest.ShortFlag].(string)

	return Flag{
		Name:   key.Flag,
		Short:  short,
		Value:  value,
		Switch: key.Type == configgen.TypeBool,
		Secret: key.Secret,
		Help:   helpOf(key, "[can be repeated]"),
	}
}

func ArgumentOf(key configgen.Key) Flag {
	values := ""

	switch key.Type {
	case configgen.TypeEnum:
		values = "[one of " + strings.Join(key.Values, ", ") + "]"
	case configgen.TypeMap:
		values = "[NAME=TEXT]"
	}

	return Flag{
		Key:      key.Name,
		Name:     key.Flag,
		Value:    strings.ToUpper(strings.ReplaceAll(key.Flag, "-", "_")),
		Required: key.Required,
		Repeats:  holdsSeveralValues(key),
		Secret:   key.Secret,
		Help:     helpOf(key, values),
	}
}

func holdsSeveralValues(key configgen.Key) bool {
	return key.Type == configgen.TypeList || key.Type == configgen.TypeMap
}

func helpOf(key configgen.Key, howToRepeat string) string {
	lines := strings.Split(key.Help, "\n")
	first := []string{lines[0]}

	if holdsSeveralValues(key) {
		first = append(first, howToRepeat)
	}

	first = append(first, "[env: "+key.Env+"]", originOf(key))
	lines[0] = strings.Join(slices.DeleteFunc(first, func(part string) bool { return part == "" }), " ")

	for i, line := range lines {
		lines[i] = withoutControls(line)
	}

	return strings.Join(lines, "\n")
}

func originOf(key configgen.Key) string {
	text := key.Default

	switch {
	case key.Required && key.General:
		return "[required by some commands]"
	case key.Required:
		return "[required]"
	case key.RequiredWhen != nil:
		return "[required when " + key.RequiredWhen.Key + " is " + key.RequiredWhen.Equals + "]"
	case key.Type == configgen.TypeList:
		text = strings.Join(key.DefaultList, ",")
	case key.Type == configgen.TypeMap:
		entries := []string{}
		for _, name := range slices.Sorted(maps.Keys(key.DefaultMap)) {
			entries = append(entries, name+"="+key.DefaultMap[name])
		}

		text = strings.Join(entries, ",")
	}

	if text == "" {
		return ""
	}

	return "[default: " + text + "]"
}

func withoutControls(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}

		return r
	}, text)
}
