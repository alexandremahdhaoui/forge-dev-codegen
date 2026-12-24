package goldenpath

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

var rawStringRe = regexp.MustCompile(`^(?:b|c)?r(#*)"`)

func rustCode(source string) string {
	masked := []byte(source)

	blank := func(from, to int) {
		for index := from; index < to && index < len(masked); index++ {
			if masked[index] != '\n' {
				masked[index] = ' '
			}
		}
	}

	for index := 0; index < len(source); {
		end := index + 1

		switch {
		case strings.HasPrefix(source[index:], "//"):
			end = endOf(source, index, "\n") - 1
			blank(index, end)
		case strings.HasPrefix(source[index:], "/*"):
			end = endOfBlockComment(source, index)
			blank(index, end)
		case startsName(source, index) && rawStringRe.MatchString(source[index:]):
			opening := rawStringRe.FindStringSubmatch(source[index:])
			end = endOf(source, index+len(opening[0]), `"`+opening[1])
			blank(index, end)
		case source[index] == '"':
			end = endOfQuoted(source, index, '"')
			blank(index, end)
		case source[index] == '\'' && startsCharacter(source[index+1:]):
			end = endOfQuoted(source, index, '\'')
			blank(index, end)
		}

		index = max(end, index+1)
	}

	return string(masked)
}

func startsName(source string, index int) bool {
	return index == 0 || !isNameByte(source[index-1])
}

func isNameByte(char byte) bool {
	return char == '_' || char >= '0' && char <= '9' || char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z'
}

func startsCharacter(rest string) bool {
	_, width := utf8.DecodeRuneInString(rest)

	return strings.HasPrefix(rest, `\`) || strings.HasPrefix(rest[width:], `'`)
}

func endOf(source string, from int, closing string) int {
	length := strings.Index(source[from:], closing)
	if length < 0 {
		return len(source) + 1
	}

	return from + length + len(closing)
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

func endOfQuoted(source string, start int, quote byte) int {
	for index := start + 1; index < len(source); index++ {
		if source[index] == '\\' {
			index++

			continue
		}

		if source[index] == quote {
			return index + 1
		}
	}

	return len(source)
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
