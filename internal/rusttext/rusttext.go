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

package rusttext

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

type Span struct {
	From, To  int
	IsComment bool
}

var rawStringRe = regexp.MustCompile(`^(?:b|c)?r(#*)"`)

func Code(source string) string {
	masked := []byte(source)

	for _, span := range Spans(source) {
		for index := span.From; index < span.To; index++ {
			if masked[index] != '\n' {
				masked[index] = ' '
			}
		}
	}

	return string(masked)
}

func Spans(source string) []Span {
	var spans []Span

	for index := 0; index < len(source); {
		end := endOfSpan(source, index)
		if end == index {
			index++

			continue
		}

		spans = append(spans, Span{From: index, To: end, IsComment: source[index] == '/'})
		index = end
	}

	return spans
}

func endOfSpan(source string, index int) int {
	rest := source[index:]

	switch {
	case strings.HasPrefix(rest, "//"):
		return endOf(source, index, "\n", 0)
	case strings.HasPrefix(rest, "/*"):
		return endOfBlockComment(source, index)
	case startsName(source, index) && rawStringRe.MatchString(rest):
		opening := rawStringRe.FindStringSubmatch(rest)
		closing := `"` + opening[1]

		return endOf(source, index+len(opening[0]), closing, len(closing))
	case rest[0] == '"', rest[0] == '\'' && startsCharacter(rest[1:]):
		return endOfQuoted(source, index)
	}

	return index
}

func startsName(source string, index int) bool {
	return index == 0 || !isNameByte(source[index-1])
}

func isNameByte(char byte) bool {
	return char == '_' || char >= utf8.RuneSelf || char >= '0' && char <= '9' || char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z'
}

func startsCharacter(rest string) bool {
	_, width := utf8.DecodeRuneInString(rest)

	return strings.HasPrefix(rest, `\`) || strings.HasPrefix(rest[width:], `'`)
}

func endOf(source string, from int, closing string, width int) int {
	length := strings.Index(source[from:], closing)
	if length < 0 {
		return len(source)
	}

	return from + length + width
}

func endOfBlockComment(source string, start int) int {
	depth := 0

	for index := start; index < len(source); index++ {
		switch {
		case strings.HasPrefix(source[index:], "/*"):
			depth++
			index++
		case strings.HasPrefix(source[index:], "*/"):
			depth--
			index++
			if depth == 0 {
				return index + 1
			}
		}
	}

	return len(source)
}

func endOfQuoted(source string, start int) int {
	for index := start + 1; index < len(source); index++ {
		switch source[index] {
		case '\\':
			index++
		case source[start]:
			return index + 1
		}
	}

	return len(source)
}
