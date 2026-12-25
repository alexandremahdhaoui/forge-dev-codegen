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

package caserun

import (
	"os"
	"path"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

type write struct {
	Directory string
	Path      string
	Text      []byte
	Mode      os.FileMode
}

type program struct {
	Variables []string
	Words     []string
	Stdin     string
}

type piece struct {
	Text  string
	Place string
}

func (j job) directoriesBeforeTheFirstRun() []string {
	directories := []string{}

	for _, place := range j.Places {
		if place.Variable == home {
			directories = append(directories, place.Name)
		}
	}

	return directories
}

func (j job) writeOf(given file) write {
	w := write{Directory: path.Dir(given.Path), Path: given.Path, Text: given.Text, Mode: modeOfAGivenFile}

	if slices.ContainsFunc(j.Places, func(place vectorcase.Place) bool { return place.Name == given.Path }) {
		w.Mode = modeOfAProgram
	}

	return w
}

func (j job) programOf(r run) program {
	variables := []string{"PATH=" + searchPath}

	for _, name := range j.Undeclared {
		variables = append(variables, name+"="+valueOfAnUndeclaredVariable)
	}

	for _, place := range j.Places {
		variables = append(variables, place.Variable+"={"+place.Name+"}")
	}

	return program{Variables: variables, Words: r.Words, Stdin: r.Stdin}
}

func (j job) piecesOf(text string) []piece {
	pieces := []piece{}

	for text != "" {
		at, name := len(text), ""

		for _, place := range j.Places {
			if found := strings.Index(text, "{"+place.Name+"}"); found != -1 && found < at {
				at, name = found, place.Name
			}
		}

		if at > 0 {
			pieces = append(pieces, piece{Text: text[:at]})
		}

		if name == "" {
			break
		}

		pieces = append(pieces, piece{Place: name})
		text = text[at+len(name)+len("{}"):]
	}

	return pieces
}
