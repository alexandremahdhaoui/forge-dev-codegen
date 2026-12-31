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

package nocomment

import (
	"go/scanner"
	"go/token"
	"regexp"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rusttext"
)

type span struct{ from, to int }

func commentSpans(lang, source string) []span {
	switch lang {
	case "go":
		return goComments(source)
	case "rust":
		return rustComments(source)
	case "python":
		r := reader{source: source}
		r.python(0, false)

		return r.comments
	default:
		r := reader{source: source}
		r.typeScript(0)

		return r.comments
	}
}

func goComments(source string) []span {
	var scan scanner.Scanner

	r := reader{source: source}
	files := token.NewFileSet()
	file := files.AddFile("", files.Base(), len(source))
	scan.Init(file, []byte(source), func(token.Position, string) {}, scanner.ScanComments)

	for {
		position, kind, text := scan.Scan()

		switch kind {
		case token.EOF:
			return r.comments
		case token.COMMENT:
			from := file.Offset(position)
			switch {
			case strings.HasPrefix(text, "/*"):
				r.comment(from, r.after(from+2, "*/"))
			case !isExport(source, from):
				r.comment(from, r.endOfLine(from))
			}
		}
	}
}

var exportRe = regexp.MustCompile(`^//export ([\pL_][\pL\p{Nd}_]*)\nfunc ([\pL_][\pL\p{Nd}_]*)\(`)

func isExport(source string, from int) bool {
	names := exportRe.FindStringSubmatch(source[from:])

	return names != nil && names[1] == names[2] && source[from-1] == '\n'
}

func rustComments(source string) []span {
	var comments []span

	for _, found := range rusttext.Spans(source) {
		if found.IsComment {
			comments = append(comments, span{from: found.From, to: found.To})
		}
	}

	return comments
}

type reader struct {
	source   string
	comments []span
}

func (r *reader) comment(from, to int) int {
	r.comments = append(r.comments, span{from: from, to: to})

	return to
}

func (r *reader) startsWith(index int, text string) bool {
	return index < len(r.source) && strings.HasPrefix(r.source[index:], text)
}

func (r *reader) after(from int, text string) int {
	if from >= len(r.source) {
		return len(r.source)
	}

	length := strings.Index(r.source[from:], text)
	if length == -1 {
		return len(r.source)
	}

	return from + length + len(text)
}

func (r *reader) endOfLine(from int) int {
	if length := strings.IndexByte(r.source[from:], '\n'); length != -1 {
		return from + length
	}

	return len(r.source)
}

func (r *reader) python(index int, isField bool) int {
	depth := 0

	for index < len(r.source) {
		switch char := r.source[index]; {
		case char == '#':
			index = r.comment(index, r.endOfLine(index))

			continue
		case char == '"' || char == '\'':
			index = r.pythonText(index)

			continue
		case strings.IndexByte("([{", char) != -1:
			depth++
		case isField && depth == 0 && char == '}':
			return index + 1
		case isField && depth == 0 && char == ':':
			return r.pythonFormat(index + 1)
		case strings.IndexByte(")]}", char) != -1:
			depth--
		}

		index++
	}

	return index
}

func (r *reader) pythonFormat(index int) int {
	for index < len(r.source) {
		switch r.source[index] {
		case '{':
			index = r.python(index+1, true)
		case '}':
			return index + 1
		default:
			index++
		}
	}

	return index
}

var (
	pythonPrefixRe = regexp.MustCompile(`(?:^|[^\w])([A-Za-z]{1,2})$`)
	signNameRe     = regexp.MustCompile(`^\\N\{[^}\n]*\}`)
)

func (r *reader) pythonText(index int) int {
	prefix := ""
	if found := pythonPrefixRe.FindStringSubmatch(r.source[max(0, index-3):index]); found != nil {
		prefix = strings.ToLower(found[1])
	}

	hasFields, isRaw := strings.ContainsAny(prefix, "ft"), strings.Contains(prefix, "r")
	quote := r.source[index : index+1]
	isLong := r.startsWith(index, strings.Repeat(quote, 3))

	if isLong {
		quote = strings.Repeat(quote, 3)
	}

	index += len(quote)

	for index < len(r.source) {
		switch {
		case hasFields && !isRaw && signNameRe.MatchString(r.source[index:]):
			index += len(signNameRe.FindString(r.source[index:]))
		case hasFields && r.startsWith(index, `\{`):
			index++
		case r.source[index] == '\\':
			index = r.afterEscape(index)
		case r.startsWith(index, quote):
			return index + len(quote)
		case hasFields && r.startsWith(index, "{{"):
			index += 2
		case hasFields && r.source[index] == '{':
			index = r.python(index+1, true)
		case r.source[index] == '\n' && !isLong:
			return index
		default:
			index++
		}
	}

	return index
}

func (r *reader) afterEscape(index int) int {
	if r.startsWith(index+1, "\r\n") {
		return index + 3
	}

	return min(index+2, len(r.source))
}

func (r *reader) typeScript(index int) int {
	isNested := index > 0
	depth, lastEnd := 0, index

	if r.startsWith(index, "#!") {
		index = r.endOfLine(index)
	}

	for index < len(r.source) {
		char := r.source[index]

		switch {
		case r.startsWith(index, "//"):
			index = r.comment(index, r.endOfLine(index))

			continue
		case r.startsWith(index, "/*"):
			index = r.comment(index, r.after(index+2, "*/"))

			continue
		case strings.IndexByte(" \t\r\n", char) != -1:
			index++

			continue
		case char == '"' || char == '\'':
			index = r.typeScriptText(index)
		case char == '`':
			index = r.template(index + 1)
		case char == '/' && startsValue(r.source[:lastEnd]):
			index = r.pattern(index)
		case isNested && char == '}' && depth == 0:
			return index + 1
		default:
			switch char {
			case '{':
				depth++
			case '}':
				depth--
			}

			index++
		}

		lastEnd = index
	}

	return index
}

func (r *reader) typeScriptText(start int) int {
	for index := start + 1; index < len(r.source); {
		switch r.source[index] {
		case '\\':
			index = r.afterEscape(index)
		case r.source[start]:
			return index + 1
		case '\n':
			return index
		default:
			index++
		}
	}

	return len(r.source)
}

func (r *reader) template(index int) int {
	for index < len(r.source) {
		switch {
		case r.source[index] == '\\':
			index = r.afterEscape(index)
		case r.source[index] == '`':
			return index + 1
		case r.startsWith(index, "${"):
			index = r.typeScript(index + 2)
		default:
			index++
		}
	}

	return index
}

func (r *reader) pattern(start int) int {
	isClass := false

	for index := start + 1; index < len(r.source) && r.source[index] != '\n'; index++ {
		switch r.source[index] {
		case '\\':
			index++
		case '[':
			isClass = true
		case ']':
			isClass = false
		case '/':
			if !isClass {
				return index + 1
			}
		}
	}

	return start + 1
}

var (
	lastWordRe     = regexp.MustCompile(`(?:^|[^\w$.])([a-z]+)$`)
	valueEndRe     = regexp.MustCompile("(?:[\\w$)\\]}\"'`\\x{80}-\\x{10FFFF}]|[\\w$)\\]]!|\\+\\+|--)$")
	wordsOfAValue  = []string{"await", "case", "delete", "do", "else", "in", "instanceof", "new", "of", "return", "throw", "typeof", "void", "yield"}
	longestOfWords = 12
)

func startsValue(before string) bool {
	tail := before[max(0, len(before)-longestOfWords):]
	if word := lastWordRe.FindStringSubmatch(tail); word != nil && slices.Contains(wordsOfAValue, word[1]) {
		return true
	}

	return !valueEndRe.MatchString(tail)
}
