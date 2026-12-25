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

package restrust

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

type Pattern struct {
	Declared string
	Portable *regexp.Regexp
}

const nestedGroups = 50

const (
	digits      = `0-9`
	wordLetters = `0-9A-Za-z_`
	blanks      = `\x{9}-\x{d}\x{20}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`
	notLineEnds = `[^\x{a}\x{d}\x{2028}\x{2029}]`
)

var (
	repetition    = regexp.MustCompile(`^\{[0-9]+(,[0-9]*)?\}`)
	groupOpening  = regexp.MustCompile(`^\((\?:|\?<[A-Za-z_$][A-Za-z0-9_$]*>)?`)
	hexEscape     = regexp.MustCompile(`^x([0-9A-Fa-f]{2})`)
	unicodeEscape = regexp.MustCompile(`^u(?:([0-9A-Fa-f]{4})|\{([0-9A-Fa-f]{1,6})\})`)
	unicodeSet    = regexp.MustCompile(`^[pP]\{(Script=)?([A-Za-z_]+)\}`)
)

var setEscapes = map[byte]string{
	'd': "[" + digits + "]",
	'D': "[^" + digits + "]",
	'w': "[" + wordLetters + "]",
	'W': "[^" + wordLetters + "]",
	's': "[" + blanks + "]",
	'S': "[^" + blanks + "]",
}

var controlEscapes = map[byte]rune{'0': 0, 'f': '\f', 'n': '\n', 'r': '\r', 't': '\t', 'v': '\v'}

func ParsePattern(declared string) (*Pattern, error) {
	portable, err := portablePattern(declared)
	if err != nil {
		return nil, fmt.Errorf("pattern %q holds %w", declared, err)
	}

	compiled, err := regexp.Compile(portable)
	if err != nil {
		return nil, fmt.Errorf("pattern %q is no regular expression: %w", declared, err)
	}

	return &Pattern{Declared: declared, Portable: compiled}, nil
}

func portablePattern(declared string) (string, error) {
	if strings.ContainsFunc(declared, unicode.IsControl) {
		return "", fmt.Errorf(`a control character, write its escape such as \n`)
	}

	out := strings.Builder{}
	rest := declared
	nested := 0

	for rest != "" {
		written, left, err := portableStep(rest)
		if err != nil {
			return "", err
		}

		switch rest[0] {
		case '(':
			nested++
		case ')':
			nested--
		}

		if nested > nestedGroups {
			return "", fmt.Errorf("more than %d nested groups, and the crate regex refuses a pattern that is nested too deeply", nestedGroups)
		}

		out.WriteString(written)
		rest = left
	}

	return out.String(), nil
}

func portableStep(rest string) (string, string, error) {
	switch rest[0] {
	case '\\':
		return portableEscape(rest[1:])
	case '[':
		return portableClass(rest[1:])
	case '(':
		opening := groupOpening.FindString(rest)
		if opening == "(" && strings.HasPrefix(rest, "(?") {
			return "", "", refusedGroup(rest)
		}

		return "(?:", rest[len(opening):], nil
	case '{':
		count := repetition.FindString(rest)
		if count == "" {
			return "", "", fmt.Errorf(`a { that starts no count, write \{`)
		}

		return count, rest[len(count):], nil
	case '}', ']':
		return "", "", fmt.Errorf(`a %c that closes nothing, write \%c`, rest[0], rest[0])
	case '.':
		return notLineEnds, rest[1:], nil
	case '^', '$', '|', '*', '+', '?', ')':
		return rest[:1], rest[1:], nil
	}

	letter, left := cutRune(rest)

	return portableRune(letter), left, nil
}

func refusedGroup(rest string) error {
	switch {
	case strings.HasPrefix(rest, "(?=") || strings.HasPrefix(rest, "(?!"):
		return fmt.Errorf("a look ahead, which the crate regex does not know")
	case strings.HasPrefix(rest, "(?<=") || strings.HasPrefix(rest, "(?<!"):
		return fmt.Errorf("a look behind, which the crate regex does not know")
	default:
		return fmt.Errorf("the group %s, a group is ( or (?: or (?<name>", rest[:min(len(rest), 3)])
	}
}

func portableEscape(rest string) (string, string, error) {
	if rest == "" {
		return "", "", fmt.Errorf(`a \ at its end`)
	}

	if set, known := setEscapes[rest[0]]; known {
		return set, rest[1:], nil
	}

	if rest[0] == 'b' || rest[0] == 'B' {
		return "", "", fmt.Errorf(`a word boundary, \%c, which reads other letters in Rust than in JavaScript`, rest[0])
	}

	if rest[0] == 'p' || rest[0] == 'P' {
		return portableUnicodeSet(rest)
	}

	letter, left, err := escapedRune(rest)
	if err != nil {
		return "", "", err
	}

	return portableRune(letter), left, nil
}

func portableUnicodeSet(rest string) (string, string, error) {
	named := unicodeSet.FindStringSubmatch(rest)
	if named == nil {
		return "", "", fmt.Errorf(`the escape \%c without a name in braces`, rest[0])
	}

	table := unicode.Categories
	if named[1] != "" {
		table = unicode.Scripts
	}

	if named[2] == "Cs" {
		return "", "", fmt.Errorf(`\%s, the surrogates, which no text in Rust holds`, named[0])
	}

	if _, known := table[named[2]]; !known {
		return "", "", fmt.Errorf(`\%s, which names neither a category such as \p{L} nor a script such as \p{Script=Latin}`, named[0])
	}

	return `\` + rest[:1] + "{" + named[2] + "}", rest[len(named[0]):], nil
}

func escapedRune(rest string) (rune, string, error) {
	first := rest[0]

	if first >= '1' && first <= '9' || first == 'k' {
		return 0, "", fmt.Errorf(`a back reference, \%c, which the crate regex does not know`, first)
	}

	if first == '0' && len(rest) > 1 && rest[1] >= '0' && rest[1] <= '9' {
		return 0, "", fmt.Errorf(`the escape \0 before a digit`)
	}

	if control, known := controlEscapes[first]; known {
		return control, rest[1:], nil
	}

	for _, escape := range []*regexp.Regexp{hexEscape, unicodeEscape} {
		found := escape.FindStringSubmatch(rest)
		if found == nil {
			continue
		}

		code, err := strconv.ParseUint(strings.Join(found[1:], ""), 16, 32)
		if err != nil || code > unicode.MaxRune || code >= 0xd800 && code <= 0xdfff {
			break
		}

		return rune(code), rest[len(found[0]):], nil
	}

	if first >= '0' && first <= '9' || first >= 'A' && first <= 'Z' || first >= 'a' && first <= 'z' || first == '_' || first >= 0x80 {
		letter, _ := cutRune(rest)

		return 0, "", fmt.Errorf(`the escape \%c, which names no character`, letter)
	}

	return rune(first), rest[1:], nil
}

func portableClass(rest string) (string, string, error) {
	out := "["

	if strings.HasPrefix(rest, "^") {
		out += "^"
		rest = rest[1:]
	}

	if strings.HasPrefix(rest, "]") {
		return "", "", fmt.Errorf("an empty character class")
	}

	for rest != "" {
		if rest[0] == ']' {
			return out + "]", rest[1:], nil
		}

		low, lowIsSet, left, err := classMember(rest)
		if err != nil {
			return "", "", err
		}

		out += low
		rest = left

		if len(rest) < 2 || rest[0] != '-' || rest[1] == ']' {
			continue
		}

		high, highIsSet, left, err := classMember(rest[1:])
		if err != nil {
			return "", "", err
		}

		if lowIsSet || highIsSet {
			return "", "", fmt.Errorf(`a range that starts or ends with a set of characters, write \- for the character -`)
		}

		out += "-" + high
		rest = left
	}

	return "", "", fmt.Errorf("a character class without its end")
}

func classMember(rest string) (string, bool, string, error) {
	if rest[0] != '\\' {
		letter, left := cutRune(rest)

		return portableRune(letter), false, left, nil
	}

	rest = rest[1:]

	if rest == "" {
		return "", false, "", fmt.Errorf(`a \ at its end`)
	}

	switch rest[0] {
	case 'd':
		return digits, true, rest[1:], nil
	case 'w':
		return wordLetters, true, rest[1:], nil
	case 's':
		return blanks, true, rest[1:], nil
	case 'D', 'W', 'S':
		return "", false, "", fmt.Errorf(`\%c inside a character class, write the characters themselves`, rest[0])
	case 'b':
		return portableRune('\b'), false, rest[1:], nil
	case 'p', 'P':
		set, left, err := portableUnicodeSet(rest)

		return set, true, left, err
	}

	letter, left, err := escapedRune(rest)

	return portableRune(letter), false, left, err
}

func portableRune(letter rune) string {
	if letter < unicode.MaxASCII && (unicode.IsLetter(letter) || unicode.IsDigit(letter)) {
		return string(letter)
	}

	return fmt.Sprintf(`\x{%x}`, letter)
}

func cutRune(text string) (rune, string) {
	for _, letter := range text {
		return letter, text[len(string(letter)):]
	}

	return 0, ""
}
