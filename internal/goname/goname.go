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

package goname

import (
	"go/token"
	"slices"
	"strings"
	"unicode"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

var namesOfGeneratedCode = []string{
	"adapter", "any", "answer", "append", "bool", "byte", "cap", "clear", "close", "config", "context", "copy", "ctx", "delete",
	"err", "error", "false", "fmt", "input", "int", "int64", "len", "make", "max", "min", "new", "nil", "panic", "print", "println",
	"recover", "string", "true",
}

func Word(name string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r == '.' || r == ' ' {
			return -1
		}

		return unicode.ToLower(r)
	}, name)
}

func Exported(name string) string { return rustname.Pascal(name) }

func Unexported(name string) string {
	pascal := rustname.Pascal(name)
	if pascal == "" {
		return ""
	}

	return strings.ToLower(pascal[:1]) + pascal[1:]
}

func Argument(name string) string {
	ident := Unexported(name)
	if token.IsKeyword(ident) || slices.Contains(namesOfGeneratedCode, ident) {
		return ident + "Value"
	}

	return ident
}

func File(parts ...string) string {
	words := make([]string, 0, len(parts))
	for _, part := range parts {
		words = append(words, rustname.Snake(part))
	}

	return strings.Join(words, "_") + ".go"
}

func HasMeaningInAFileName(name string) bool {
	words := strings.Split(rustname.Snake(name), "_")

	return slices.Contains(wordsOfTheCompiler, words[len(words)-1])
}

var wordsOfTheCompiler = []string{
	"test", "aix", "android", "darwin", "dragonfly", "freebsd", "illumos", "ios", "js", "linux", "netbsd", "openbsd", "plan9", "solaris",
	"wasip1", "windows", "386", "amd64", "arm", "arm64", "loong64", "mips", "mips64", "mips64le", "mipsle", "ppc64", "ppc64le",
	"riscv64", "s390x", "wasm",
}
