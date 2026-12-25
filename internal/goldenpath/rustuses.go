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

package goldenpath

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cargocrate"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clippylist"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
)

var moduleLineRe = regexp.MustCompile(`#!\[\s*(?:allow|deny|forbid|warn)\s*\([^)]*\)\s*\]|(?:#\[\s*cfg\s*\(\s*(?:test|feature\s*=\s*)\)\s*\]\s*)?(?:pub\s+)?mod\s+\w+\s*;`)

var reexportRe = regexp.MustCompile(`\b(?:use|type|macro_rules|path)\b`)

func checkModuleRoots(rootDir string, _ []layerDirectory) ([]Finding, error) {
	var findings []Finding

	for _, root := range []string{"src/lib.rs", DriverDirectory + "/" + moduleFile} {
		content, err := os.ReadFile(filepath.Join(rootDir, root))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("reading %q: %w", root, err)
		}

		rest := blankOut(moduleLineRe, rustCode(string(content)))
		for index, line := range strings.Split(rest, "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}

			problem := "holds other code"
			if reexportRe.MatchString(line) {
				problem = "gives a layer a second path"
			}

			findings = append(findings, Finding{
				Rule:    "rust-module-root",
				Path:    root,
				Message: fmt.Sprintf("line %d %s, this file holds only mod lines", index+1, problem),
			})
		}
	}

	return findings, nil
}

func checkCellsStandAlone(rootDir string, files []rustFile) ([]Finding, error) {
	manifest, err := cargocrate.Read(context.Background(), rootDir)
	if err != nil {
		return nil, err
	}

	var macros []string

	for _, file := range files {
		for _, found := range namedMatches(macroNameRe, file.code) {
			macros = append(macros, found.text)
		}
	}

	crates := cratesWithOneMeaning(manifest, files, macros)

	var findings []Finding

	for _, file := range files {
		rule, repair := "", ""

		switch {
		case file.layer == rustlayers.Driver && file.own != "":
			rule = "rust-driver-uses-driver"
			repair = "a driver uses no other driver, move shared code to a controller or to src/util and write a path to an own file as crate::driver::" + file.own + " or super"
		case file.layer == rustlayers.Adapter && !file.generated && file.own != "":
			rule = "rust-adapter-uses-adapter"
			repair = "an adapter uses no other adapter, move shared code to src/util and write a path to an own file as crate::adapter::" + file.own + " or super"
		case file.layer == rustlayers.Adapter && !file.generated:
			rule = "rust-adapter-uses-adapter"
			repair = "an adapter uses only ports and types through a path that starts with crate"
		default:
			continue
		}

		if file.layer == rustlayers.Adapter {
			file.code = withoutTestItems(file.code)
		}

		file.code = withoutLayersOfCrates(blankOut(visibilityRe, file.code), file.layer, crates)

		for _, found := range slices.Concat(supersThatLeave(file), layersThatLeave(file, macros)) {
			findings = append(findings, Finding{Rule: rule, Path: file.path, Message: fmt.Sprintf("line %d names %q, %s", found.line, found.text, repair)})
		}
	}

	return findings, nil
}

var renameByMacroRe = regexp.MustCompile(`\b(?:as|mod)\s+(?:\$|\[\s*<)`)

func cratesWithOneMeaning(manifest cargocrate.Crate, files []rustFile, macros []string) []string {
	if slices.ContainsFunc(files, func(file rustFile) bool { return renameByMacroRe.MatchString(file.code) }) {
		return nil
	}

	var names []string

	for _, dependency := range manifest.Dependencies {
		name := strings.ReplaceAll(cmp.Or(dependency.Rename, dependency.Name), "-", "_")
		nameRe := regexp.MustCompile(`\b` + name + `\b`)
		renameRe := regexp.MustCompile(`\b(?:as|mod)\s+(?:r#)?` + name + `\b`)

		hasOtherMeaning := func(file rustFile) bool {
			return renameRe.MatchString(file.code) || slices.ContainsFunc(nameRe.FindAllStringIndex(file.code, -1), func(at []int) bool {
				return isInsideAMacroCall(file.code, at[0], macros)
			})
		}

		if dependency.Kind == "" && !slices.ContainsFunc(files, hasOtherMeaning) {
			names = append(names, name)
		}
	}

	return names
}

var pathBeforeGroupRe = regexp.MustCompile(`::\s*\{`)

func withoutLayersOfCrates(code, layer string, crates []string) string {
	masked := []byte(code)

	for _, name := range crates {
		pathRe := regexp.MustCompile(`\b(?:r#)?` + name + `\s*::\s*(?:r#)?` + layer + `\b`)

		for _, at := range pathRe.FindAllStringIndex(code, -1) {
			isBelowAPath := strings.HasSuffix(strings.TrimSpace(code[:at[0]]), "::") || pathBeforeGroupRe.MatchString(importBefore(code, at[0]))
			if !isBelowAPath {
				copy(masked[at[0]:at[1]], blankOut(pathRe, code[at[0]:at[1]]))
			}
		}
	}

	return string(masked)
}

var visibilityRe = regexp.MustCompile(`\bpub\s*\(\s*(?:crate|self|super|in\s[\w:\s]+)\s*\)`)

var (
	superChainRe   = regexp.MustCompile(`\bsuper\b(?:\s*::\s*super\b)*`)
	superRe        = regexp.MustCompile(`\bsuper\b`)
	inlineModuleRe = regexp.MustCompile(`\bmod\s+\w+\s*\{`)
	useRe          = regexp.MustCompile(`\buse\b`)
	nextNameRe     = regexp.MustCompile(`^\s*::\s*(?:r#)?(\w+)`)
	macroNameRe    = regexp.MustCompile(`\bmacro_rules\s*!\s*(\w+)`)
	macroCallRe    = regexp.MustCompile(`\b(\w+)\s*!\s*[({\[]`)

	startOfAnImportRe = regexp.MustCompile(`(?:\buse|[{,])$`)
)

func supersThatLeave(file rustFile) []namedMatch {
	allowed := 1
	if path.Base(file.path) == moduleFile || file.own == "" && file.layer != rustlayers.Util {
		allowed = 0
	}

	var matches []namedMatch

	for _, chain := range superChainRe.FindAllStringIndex(file.code, -1) {
		text := file.code[chain[0]:chain[1]]
		steps := len(superRe.FindAllString(text, -1))

		if before, _, isGroup := strings.Cut(importBefore(file.code, chain[0]), "{"); isGroup {
			steps += len(superRe.FindAllString(before, -1))
		}

		if steps > allowed+inlineModulesAround(file.code, chain[0]) {
			matches = append(matches, namedMatch{line: lineOf(file.code, chain[0]), text: text})
		}
	}

	return matches
}

func importBefore(code string, offset int) string {
	statement := code[strings.LastIndexByte(code[:offset], ';')+1 : offset]

	at := useRe.FindAllStringIndex(statement, -1)
	if at == nil {
		return ""
	}

	return statement[at[len(at)-1][0]:]
}

func inlineModulesAround(code string, offset int) int {
	depth := 0

	for _, module := range inlineModuleRe.FindAllStringIndex(code[:offset], -1) {
		if offset < endOfGroup(code, module[1]-1) {
			depth++
		}
	}

	return depth
}

func layersThatLeave(file rustFile, macros []string) []namedMatch {
	var matches []namedMatch

	for _, word := range regexp.MustCompile(`\b`+file.layer+`\b`).FindAllStringIndex(file.code, -1) {
		before, after := strings.TrimSpace(file.code[:word[0]]), file.code[word[1]:]
		before = strings.TrimSpace(strings.TrimSuffix(before, "r#"))

		next := nextNameRe.FindStringSubmatch(after)
		if next != nil && next[1] == file.own {
			continue
		}

		isPath := strings.HasSuffix(before, "::") || strings.HasPrefix(strings.TrimSpace(after), "::")
		isImported := importBefore(file.code, word[0]) != "" && startOfAnImportRe.MatchString(before)

		if isPath || isImported || isInsideAMacroCall(file.code, word[0], macros) {
			matches = append(matches, namedMatch{line: lineOf(file.code, word[0]), text: file.layer})
		}
	}

	return matches
}

func isInsideAMacroCall(code string, offset int, macros []string) bool {
	return slices.ContainsFunc(macroCallRe.FindAllStringSubmatchIndex(code[:offset], -1), func(call []int) bool {
		return slices.Contains(macros, code[call[2]:call[3]]) && offset < endOfGroup(code, call[1]-1)
	})
}

var (
	crateNameRe     = regexp.MustCompile(`\bcrate\s*::\s*(?:r#)?(\w+|\S)`)
	forbiddenPathRe = regexp.MustCompile(`(?m)^\s*\{\s*path\s*=\s*"([\w:]+)"`)
)

func checkUtilIsPure(rootDir string, files []rustFile) ([]Finding, error) {
	const (
		usesLayer = "a function in src/util uses no layer, pass the value as a parameter or move the function to a controller"
		isOutside = "a function in src/util reads and changes nothing outside, call a port in a controller"
	)

	list, err := os.ReadFile(filepath.Join(rootDir, clippylist.File))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("reading the forbidden functions: %w", err)
	}

	var outside []string
	for _, entry := range forbiddenPathRe.FindAllStringSubmatch(string(list), -1) {
		outside = append(outside, strings.ReplaceAll(entry[1], "::", `\s*::\s*`))
	}

	var findings []Finding

	report := func(file rustFile, found namedMatch, why string) {
		findings = append(findings, Finding{Rule: "rust-util-not-pure", Path: file.path, Message: fmt.Sprintf("line %d names %q, %s", found.line, found.text, why)})
	}

	for _, file := range files {
		if file.layer != rustlayers.Util || file.generated {
			continue
		}

		file.code = blankOut(visibilityRe, file.code)

		for _, found := range namedMatches(crateNameRe, file.code) {
			if found.text != rustlayers.Util {
				found.text = "crate::" + found.text
				report(file, found, usesLayer)
			}
		}

		for _, found := range supersThatLeave(file) {
			report(file, found, usesLayer)
		}

		if outside == nil {
			continue
		}

		for _, found := range namedMatches(regexp.MustCompile(`\b(`+strings.Join(outside, "|")+`)\b`), file.code) {
			report(file, found, isOutside)
		}
	}

	return findings, nil
}

var (
	keptStateRe      = regexp.MustCompile(`(?:^|[^'\w])(static|thread_local)\b`)
	declaredMacroRe  = regexp.MustCompile(`\b(macro_rules)\b`)
	declaredModuleRe = regexp.MustCompile(`\b(mod)\s+\w+\s*[{;]`)
	foreignBlockRe   = regexp.MustCompile(`\b(extern)\s*\{`)
	machineCodeRe    = regexp.MustCompile(`\buse\b[^;]*\b((?:global_|naked_)?asm)\b|\b((?:global_|naked_)?asm)\s*!\s*[(\[{]`)
	attributeRe      = regexp.MustCompile(`#\s*!?\s*\[\s*(\w+)`)
	declaredTypeRe   = regexp.MustCompile(`\b(?:struct|enum|union)\s+(\w+)`)
	implementationRe = regexp.MustCompile(`(?:^|[;{}\]])\s*(?:unsafe\s+)?(impl)\b([^{;]*)\{`)
	whereRe          = regexp.MustCompile(`\bwhere\b`)
	functionRe       = regexp.MustCompile(`\b(pub)\s*(\([^)]*\))?\s*(?:(?:const|async|unsafe|extern)\s+)*fn\s+(\w+)`)
)

func checkConcreteFunctions(_ string, files []rustFile) ([]Finding, error) {
	ownTypes, adapterTypes := map[string][]string{}, map[string][]string{}

	isConcrete := func(file rustFile) bool {
		return file.layer == rustlayers.Adapter && file.own != "" && !file.isCell && !file.generated
	}

	for _, file := range files {
		if !isConcrete(file) {
			continue
		}

		for _, found := range namedMatches(declaredTypeRe, file.code) {
			ownTypes[file.own] = append(ownTypes[file.own], found.text)

			if path.Base(file.path) == "adapter.rs" {
				adapterTypes[file.own] = append(adapterTypes[file.own], found.text)
			}
		}
	}

	var findings []Finding

	for _, file := range files {
		if !isConcrete(file) {
			continue
		}

		report := func(line int, message string) {
			findings = append(findings, Finding{Rule: "rust-concrete-function", Path: file.path, Message: fmt.Sprintf("line %d %s", line, message)})
		}

		for _, refused := range []struct {
			expression *regexp.Regexp
			repair     string
		}{
			{keptStateRe, "keep the value in the struct of adapter.rs"},
			{declaredMacroRe, "write a function"},
			{declaredModuleRe, "write one file for each helper"},
			{foreignBlockRe, "use a crate that Cargo.toml lists"},
			{machineCodeRe, "use a crate that Cargo.toml lists"},
		} {
			for _, found := range namedMatches(refused.expression, file.code) {
				report(found.line, fmt.Sprintf("holds %q, %s", found.text, refused.repair))
			}
		}

		for _, found := range namedMatches(attributeRe, file.code) {
			if found.text != "derive" && found.text != "repr" {
				report(found.line, fmt.Sprintf("holds the attribute %q, only derive and repr are allowed", found.text))
			}
		}

		for _, block := range implementationRe.FindAllStringSubmatchIndex(file.code, -1) {
			target := whereRe.Split(withoutGenerics(file.code[block[4]:block[5]]), 2)[0]
			isOfATrait := forRe.MatchString(target)

			if isOfATrait {
				target = target[forRe.FindStringIndex(target)[1]:]
			}

			target = strings.TrimSpace(target)

			if !slices.Contains(ownTypes[file.own], target) {
				report(lineOf(file.code, block[2]), fmt.Sprintf("adds functions to %q, a type of another directory, write a function without impl", target))

				continue
			}

			if isOfATrait || !slices.Contains(adapterTypes[file.own], target) {
				continue
			}

			body := file.code[:endOfGroup(file.code, block[1]-1)]
			for _, function := range functionRe.FindAllStringSubmatchIndex(body, -1) {
				if function[0] < block[1] || function[4] >= 0 && isKeptInTheDirectory(body[function[4]:function[5]]) {
					continue
				}

				report(lineOf(body, function[2]), fmt.Sprintf("adds the public function %q to the struct of the adapter, only the generated mod.rs decides what other code may call, write pub(super) fn", body[function[6]:function[7]]))
			}
		}
	}

	return findings, nil
}

func isKeptInTheDirectory(visibility string) bool {
	return slices.Contains([]string{"(super)", "(self)"}, strings.Join(strings.Fields(visibility), ""))
}
