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

package cellmanifest

import "strings"

const (
	ConfigFile = "configFile"
	HomeDir    = "homeDir"

	homeVariable = "HOME"
)

func BelowHome(parameters map[string]map[string]any, path string) string {
	for _, name := range sortedKeys(parameters) {
		if parameters[name]["x-env"] == homeVariable {
			return "{" + name + "}/" + path
		}
	}

	return "{" + HomeDir + "}/" + path
}

func AddConfigFile(parameters map[string]map[string]any, program, path string) {
	if path == "" {
		path = BelowHome(parameters, ".config/"+program+"/config.yaml")
	}

	parameters[ConfigFile] = map[string]any{
		"type":        "string",
		"format":      FormatConfigFile,
		"default":     path,
		"description": "File that holds values for the parameters",
	}
}

func AddHomeDir(parameters map[string]map[string]any) bool {
	if _, declared := parameters[HomeDir]; declared {
		return false
	}

	for _, property := range parameters {
		if text, _ := property["default"].(string); strings.Contains(text, "{"+HomeDir+"}") {
			parameters[HomeDir] = map[string]any{
				"type":        "string",
				"format":      FormatDirectory,
				"x-env":       homeVariable,
				"description": "Home directory of the user",
			}

			return true
		}
	}

	return false
}
