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

package enginealias

import (
	"path"
	"slices"
	"strings"
)

type Alias struct {
	Alias      string  `json:"alias"`
	Engine     string  `json:"engine"`
	TestRunner []Entry `json:"testRunner"`
}

type Entry struct {
	Engine string `json:"engine"`
}

func Runs(engine, uri string, aliases []Alias) bool {
	scheme, name, _ := strings.Cut(uri, "://")

	for index, declared := range aliases {
		if declared.Alias != name {
			continue
		}

		others := slices.Delete(slices.Clone(aliases), index, index+1)

		return declared.Engine != "" && Runs(engine, declared.Engine, others) ||
			slices.ContainsFunc(declared.TestRunner, func(one Entry) bool { return Runs(engine, one.Engine, others) })
	}

	program, _, _ := strings.Cut(path.Base(uri), "@")

	return scheme != "alias" && program == engine
}
