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

package goldenpath

import (
	"regexp"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rusttext"
)

func rustCode(source string) string {
	masked := []byte(source)

	for _, span := range rusttext.Spans(source) {
		for index := span.From; index < span.To; index++ {
			if masked[index] != '\n' {
				masked[index] = ' '
			}
		}
	}

	return string(masked)
}

var testAttributeRe = regexp.MustCompile(`#\[\s*cfg\s*\(\s*test\s*\)\s*\]`)

func withoutTestItems(code string) string {
	kept := []byte(code)

	for _, attribute := range testAttributeRe.FindAllStringIndex(code, -1) {
		end := endOfItem(code, attribute[1])
		for index := attribute[0]; index < end; index++ {
			if kept[index] != '\n' {
				kept[index] = ' '
			}
		}
	}

	return string(kept)
}

var (
	furtherAttributeRe = regexp.MustCompile(`^\s*#\[`)
	itemRe             = regexp.MustCompile(`^\s*(?:pub\b\s*(?:\([^)]*\)\s*)?)?(?:(?:async|const|default|extern|fn|impl|mod|static|trait|type|unsafe|use|let)\b|(?:struct|enum|union)\s+\w|macro_rules\s*!)`)
	armBodyRe          = regexp.MustCompile(`^\s*\{`)
	patternGoesOnRe    = regexp.MustCompile(`^\s*(?:=>|\||if\b)`)
)

func endOfItem(code string, start int) int {
	for furtherAttributeRe.MatchString(code[start:]) {
		start = endOfGroup(code, start)
	}

	if itemRe.MatchString(code[start:]) {
		return endOfStatement(code, start)
	}

	return endOfPart(code, start)
}

func endOfGroup(code string, start int) int {
	depth := 0

	for index := start; index < len(code); index++ {
		switch code[index] {
		case '{', '(', '[':
			depth++
		case ')', ']', '}':
			depth--
			if depth == 0 {
				return index + 1
			}
		}
	}

	return len(code)
}

func endOfStatement(code string, start int) int {
	depth := 0

	for index := start; index < len(code); index++ {
		switch code[index] {
		case '{', '(', '[':
			depth++
		case ')', ']', '}':
			depth--
			if depth < 0 {
				return index
			}
			if depth == 0 && code[index] == '}' {
				return index + 1
			}
		case ';':
			if depth == 0 {
				return index + 1
			}
		}
	}

	return len(code)
}

func endOfPart(code string, start int) int {
	depth, angles := 0, 0
	inBody := false

	for index := start; index < len(code); index++ {
		switch code[index] {
		case '{', '(', '[':
			depth++
		case ')', ']', '}':
			depth--
			if depth < 0 {
				return index
			}
			if depth == 0 && code[index] == '}' && !inBody && !patternGoesOnRe.MatchString(code[index+1:]) {
				return index + 1
			}
		case '<':
			if depth == 0 && (!inBody || strings.HasSuffix(code[:index], "::")) {
				angles++
			}
		case '>':
			switch {
			case depth > 0 || code[index-1] == '-':
			case code[index-1] == '=':
				if armBodyRe.MatchString(code[index+1:]) {
					return endOfStatement(code, index+1)
				}

				inBody, angles = true, 0
			case angles > 0:
				angles--
			}
		case ',', ';':
			if depth == 0 && (angles == 0 || code[index] == ';') {
				return index + 1
			}
		}
	}

	return len(code)
}

func blankOut(expression *regexp.Regexp, code string) string {
	return expression.ReplaceAllStringFunc(code, func(found string) string {
		return strings.Map(func(char rune) rune {
			if char == '\n' {
				return char
			}

			return ' '
		}, found)
	})
}

func lineOf(code string, offset int) int {
	return strings.Count(code[:offset], "\n") + 1
}
