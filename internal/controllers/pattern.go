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

package controllers

import (
	"fmt"
	"strings"
	"unicode"
)

func ReadPattern(what, text string) (format string, names []string, err error) {
	if strings.ContainsFunc(text, unicode.IsControl) {
		return "", nil, fmt.Errorf("the %s holds a line break or another control character", what)
	}

	if strings.ContainsAny(errorValue.ReplaceAllString(text, ""), "{}") {
		return "", nil, fmt.Errorf("the %s holds a brace that surrounds no name, a value is written as {title}", what)
	}

	for _, found := range errorValue.FindAllStringSubmatch(text, -1) {
		names = append(names, found[1])
	}

	return errorValue.ReplaceAllString(text, "{}"), names, nil
}
