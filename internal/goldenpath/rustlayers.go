package goldenpath

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cargocrate"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clippylist"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/generatedfile"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
)

var generatedCodeCrates = []string{"chrono", "prost", "serde", "serde_json", "thiserror", "uuid"}

func checkCargoManifest(rootDir string, cratesOfEveryLayer []string) ([]Finding, error) {
	manifest, err := cargocrate.Read(context.Background(), rootDir)
	if err != nil {
		return nil, err
	}

	if !manifest.IsPackage() {
		return nil, fmt.Errorf("cargo metadata names no package in %q", rootDir)
	}

	return slices.Concat(
		dependencyFindings(manifest, append(cratesOfEveryLayer, generatedCodeCrates...)),
		featureFindings(manifest),
		libraryRootFindings(manifest),
	), nil
}

func libraryRootFindings(manifest cargocrate.Crate) []Finding {
	root := manifest.LibraryRoot()
	if root == "" || root == "src/lib.rs" {
		return nil
	}

	return []Finding{{
		Rule:    "rust-library-root",
		Path:    "Cargo.toml",
		Message: fmt.Sprintf("the library starts in %s, the layer check needs src/lib.rs, remove path from [lib]", root),
	}}
}

func dependencyFindings(manifest cargocrate.Crate, ofEveryLayer []string) []Finding {
	var findings []Finding

	ofOneLayer := map[string]bool{}

	for _, dependency := range manifest.Dependencies {
		if dependency.Kind != "" || slices.Contains(ofEveryLayer, dependency.Name) {
			continue
		}

		ofOneLayer[dependency.Name] = true

		if !dependency.Optional {
			findings = append(findings, Finding{
				Rule:    "rust-dependency-without-layer",
				Path:    "Cargo.toml",
				Message: fmt.Sprintf("every layer reaches the dependency %q, set optional = true and list %q under the feature of its layer", dependency.Name, "dep:"+cmp.Or(dependency.Rename, dependency.Name)),
			})
		}
	}

	for _, dependency := range manifest.Dependencies {
		if dependency.Kind == "dev" && ofOneLayer[dependency.Name] {
			findings = append(findings, Finding{
				Rule:    "rust-dependency-without-layer",
				Path:    "Cargo.toml",
				Message: fmt.Sprintf("the test dependency %q repeats a dependency of one layer, every layer would reach it during the layer check", dependency.Name),
			})
		}
	}

	return findings
}

func featureFindings(manifest cargocrate.Crate) []Finding {
	var findings []Finding

	wanted := append([]rustlayers.Feature{{Name: "default", Enable: []string{rustlayers.Name(rustlayers.Main)}}}, rustlayers.Features...)

	for _, feature := range wanted {
		has, declared := manifest.Features[feature.Name]
		if !declared {
			findings = append(findings, featureFinding(feature, "is missing"))

			continue
		}

		var layers, others []string

		for _, enabled := range has {
			if strings.HasPrefix(enabled, "dep:") || strings.Contains(enabled, "/") {
				others = append(others, enabled)
			} else {
				layers = append(layers, enabled)
			}
		}

		slices.Sort(layers)

		if !slices.Equal(layers, slices.Sorted(slices.Values(feature.Enable))) {
			findings = append(findings, featureFinding(feature, fmt.Sprintf("enables [%s]", strings.Join(layers, ", "))))
		}

		if len(others) > 0 && !holdsCrates(feature.Name) {
			findings = append(findings, featureFinding(feature, fmt.Sprintf("lists [%s]", strings.Join(others, ", "))))
		}
	}

	return append(findings, extraFeatureFindings(manifest, wanted)...)
}

func extraFeatureFindings(manifest cargocrate.Crate, wanted []rustlayers.Feature) []Finding {
	var names []string
	for _, feature := range wanted {
		names = append(names, feature.Name)
	}

	namesLayer := func(feature string) bool {
		return feature == "default" || strings.HasPrefix(feature, rustlayers.Name(""))
	}

	var findings []Finding

	for _, extra := range slices.Sorted(maps.Keys(manifest.Features)) {
		if slices.Contains(names, extra) || !namesLayer(extra) && !slices.ContainsFunc(manifest.Features[extra], namesLayer) {
			continue
		}

		last := len(names) - 1

		findings = append(findings, Finding{
			Rule:    "rust-layer-feature",
			Path:    "Cargo.toml",
			Message: fmt.Sprintf("the feature %q names a layer, only the features %s and %s may do this", extra, strings.Join(names[:last], ", "), names[last]),
		})
	}

	return findings
}

func holdsCrates(feature string) bool {
	return slices.Contains([]string{
		rustlayers.Name(rustlayers.Adapter),
		rustlayers.Name(rustlayers.Driver),
		rustlayers.Name(rustlayers.Main),
	}, feature)
}

func featureFinding(feature rustlayers.Feature, problem string) Finding {
	crates := "and no crate"
	if holdsCrates(feature.Name) {
		crates = "and the crates of its layer"
	}

	return Finding{
		Rule:    "rust-layer-feature",
		Path:    "Cargo.toml",
		Message: fmt.Sprintf("the feature %q %s, it must hold [%s] %s", feature.Name, problem, strings.Join(feature.Enable, ", "), crates),
	}
}

func checkClippyLink(rootDir string, _ []string) ([]Finding, error) {
	if fileExists(filepath.Join(rootDir, "."+clippylist.Link)) {
		return []Finding{{
			Rule:    "rust-clippy-link",
			Path:    "." + clippylist.Link,
			Message: "clippy reads this file instead of the generated list of forbidden functions, delete it",
		}}, nil
	}

	if target, err := os.Readlink(filepath.Join(rootDir, clippylist.Link)); err == nil && target == clippylist.File {
		return nil, nil
	}

	return []Finding{{
		Rule:    "rust-clippy-link",
		Path:    clippylist.Link,
		Message: fmt.Sprintf("must be a symbolic link to %s, the generated list of forbidden functions", clippylist.File),
	}}, nil
}

type rustFile struct {
	path      string
	layer     string
	generated bool
	code      string
}

func layerFiles(rootDir string, cells []string) ([]rustFile, error) {
	var files []rustFile

	for _, layer := range cellLayers {
		for _, dir := range layerDirsOf(layer, cells) {
			entries, err := layerEntries(rootDir, dir)
			if err != nil {
				return nil, err
			}

			for _, entry := range entries {
				if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".rs") {
					continue
				}

				full := filepath.Join(rootDir, dir, entry.Name())

				content, err := os.ReadFile(full)
				if err != nil {
					return nil, fmt.Errorf("reading %q: %w", full, err)
				}

				source := string(content)

				generated := generatedfile.Is(full, source)
				if generated {
					source = strings.ReplaceAll(source, strings.TrimSpace(rustlayers.Implementation(layer)), "")
				}

				files = append(files, rustFile{
					path:      filepath.ToSlash(filepath.Join(dir, entry.Name())),
					layer:     layer,
					generated: generated,
					code:      rustCode(source),
				})
			}
		}
	}

	return files, nil
}

func layerDirsOf(layer string, cells []string) []string {
	dirs := []string{filepath.Join("src", layer)}
	for _, cell := range cells {
		dirs = append(dirs, filepath.Join("src", cell, layer))
	}

	return dirs
}

var testOnlyRe = regexp.MustCompile(testAttributeRe.String() + `|#\[\s*cfg_attr\s*\(\s*test\s*,`)

const cfgPredicate = `(?:(?:not|any|all|target_has_atomic)\s*\(|[\w:]+\s*=[^=]|(?:true|false|debug_assertions|doc|doctest|miri|overflow_checks|proc_macro|test|unix|windows)\s*[,)])`

const cfgWord = `cfg(?:_attr|_select)?`

var hiddenCodeRe = regexp.MustCompile(strings.Join([]string{
	`#\s*!?\s*\[\s*(?:r#)?(` + cfgWord + `)\b`,
	`(#\s*!?\s*\[\s*path)\b`,
	`(#\s*!?\s*\[\s*\$(?:\(|\w+\s*[^\w\]:\s]|\w+\s+\w))`,
	`\b(` + cfgWord + `\s*!)`,
	`\b(` + cfgWord + `)\s*[(\[{]\s*` + cfgPredicate,
	`\b(?:std|core)\s*::\s*(?:r#)?(` + cfgWord + `)\b`,
	`\buse\b[^;]*\b(?:std|core)\b[^;]*\b(` + cfgWord + `)\b`,
	`\b(include\s*!)`,
}, "|"))

func checkNoCodeIsHidden(rootDir string, cells []string) ([]Finding, error) {
	files, err := layerFiles(rootDir, cells)
	if err != nil {
		return nil, err
	}

	var findings []Finding

	for _, file := range files {
		code := testOnlyRe.ReplaceAllString(file.code, "")
		for _, found := range namedMatches(hiddenCodeRe, code) {
			findings = append(findings, Finding{
				Rule:    "rust-hidden-code",
				Path:    file.path,
				Message: fmt.Sprintf("line %d hides code from the layer check with %q, a layer allows only cfg(test)", found.line, found.text),
			})
		}
	}

	return findings, nil
}

type namedMatch struct {
	line int
	text string
}

func namedMatches(expression *regexp.Regexp, code string) []namedMatch {
	var matches []namedMatch

	for _, groups := range expression.FindAllStringSubmatchIndex(code, -1) {
		for group := 2; group < len(groups); group += 2 {
			if groups[group] >= 0 {
				matches = append(matches, namedMatch{line: lineOf(code, groups[group]), text: code[groups[group]:groups[group+1]]})
			}
		}
	}

	return matches
}

var visibilityRe = regexp.MustCompile(`\bpub\s*\(\s*(?:crate|self|super|in\s[\w:\s]+)\s*\)`)

var otherAdapterRe = regexp.MustCompile(`\b(adapter|super)\s*::|::\s*(?:r#)?(adapter|super)\b|\buse\b[^;]*[{,]\s*(?:r#)?(adapter|super)\b`)

var moduleLineRe = regexp.MustCompile(`#!\[\s*(?:allow|deny|forbid|warn)\s*\([^)]*\)\s*\]|(?:#\[\s*cfg\s*\(\s*(?:test|feature\s*=\s*)\)\s*\]\s*)?(?:pub\s+)?mod\s+\w+\s*;`)

var reexportRe = regexp.MustCompile(`\b(?:use|type|macro_rules|path)\b`)

var (
	macroNameRe   = regexp.MustCompile(`\bmacro_rules\s*!\s*(\w+)`)
	macroCallRe   = regexp.MustCompile(`\b(\w+)\s*!\s*[({\[]`)
	adapterWordRe = regexp.MustCompile(`\b(adapter|super)\b`)
)

func adaptersHandedToMacros(code string, macros []string) []namedMatch {
	var matches []namedMatch

	for _, call := range macroCallRe.FindAllStringSubmatchIndex(code, -1) {
		if !slices.Contains(macros, code[call[2]:call[3]]) {
			continue
		}

		start := call[1] - 1
		for _, found := range namedMatches(adapterWordRe, blankOut(otherAdapterRe, code[start:endOfGroup(code, start)])) {
			matches = append(matches, namedMatch{line: lineOf(code, start) + found.line - 1, text: found.text})
		}
	}

	return matches
}

func checkAdaptersStandAlone(rootDir string, cells []string) ([]Finding, error) {
	files, err := layerFiles(rootDir, cells)
	if err != nil {
		return nil, err
	}

	var macros []string
	for _, file := range files {
		for _, found := range namedMatches(macroNameRe, file.code) {
			macros = append(macros, found.text)
		}
	}

	var findings []Finding

	for _, file := range files {
		if file.layer != rustlayers.Adapter || file.generated || filepath.Base(file.path) == "mod.rs" {
			continue
		}

		code := blankOut(visibilityRe, withoutTestItems(file.code))
		for _, found := range append(namedMatches(otherAdapterRe, code), adaptersHandedToMacros(code, macros)...) {
			findings = append(findings, Finding{
				Rule:    "rust-adapter-uses-adapter",
				Path:    file.path,
				Message: fmt.Sprintf("line %d names %q, an adapter uses only ports and types through a path that starts with crate", found.line, found.text),
			})
		}
	}

	for _, root := range moduleRoots(cells) {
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
				Path:    filepath.ToSlash(root),
				Message: fmt.Sprintf("line %d %s, this file holds only mod lines", index+1, problem),
			})
		}
	}

	return findings, nil
}

func moduleRoots(cells []string) []string {
	roots := []string{filepath.Join("src", "lib.rs")}
	for _, cell := range cells {
		roots = append(roots, filepath.Join("src", cell, "mod.rs"))
	}

	return roots
}

var portTraitRe = regexp.MustCompile(`\bpub\s+trait\s+(\w+)`)

func checkAdaptersAreGenerated(rootDir string, cells []string) ([]Finding, error) {
	files, err := layerFiles(rootDir, cells)
	if err != nil {
		return nil, err
	}

	traits := portTraits(files)

	written, err := handWrittenFiles(rootDir)
	if err != nil {
		return nil, err
	}

	var findings []Finding

	for _, file := range written {
		if slices.Contains(layerDirsOf(rustlayers.Adapter, cells), filepath.FromSlash(path.Dir(file.path))) {
			findings = append(findings, Finding{
				Rule:    "rust-hand-written-adapter",
				Path:    file.path,
				Message: "no generator wrote this file, an adapter comes from a generator of forge-dev-codegen",
			})

			continue
		}

		findings = append(findings, portImplementations(file, traits)...)
	}

	return findings, nil
}

func portTraits(files []rustFile) []string {
	var traits []string

	for _, file := range files {
		if file.layer != rustlayers.Port {
			continue
		}

		for _, found := range portTraitRe.FindAllStringSubmatch(withoutTestItems(file.code), -1) {
			traits = append(traits, found[1])
		}
	}

	return traits
}

func portImplementations(file rustFile, traits []string) []Finding {
	if len(traits) == 0 {
		return nil
	}

	names := strings.Join(traits, "|")
	implementationRe := regexp.MustCompile(`\bimpl\b[^{};]*(\b(?:` + names + `))\s+for\b|\b(` + names + `)\s+as\s+_?[A-Za-z]`)
	code := withoutTestItems(file.code)

	var findings []Finding

	for _, found := range append(namedMatches(implementationRe, code), implementationsOfMacros(code)...) {
		findings = append(findings, Finding{
			Rule:    "rust-hand-written-adapter",
			Path:    file.path,
			Message: fmt.Sprintf("line %d implements or renames the port %q, only a generated adapter implements a port", found.line, found.text),
		})
	}

	return findings
}

var (
	implementationHeadRe = regexp.MustCompile(`\bimpl\b((?:[^{};]|;\s*[*+?])*)`)
	forRe                = regexp.MustCompile(`\bfor\b`)
	oneParameterRe       = regexp.MustCompile(`^\s*\$\w+\s*$`)
)

func implementationsOfMacros(code string) []namedMatch {
	var matches []namedMatch

	for _, head := range implementationHeadRe.FindAllStringSubmatchIndex(code, -1) {
		text := withoutGenerics(code[head[2]:head[3]])

		if found := forRe.FindStringIndex(text); found != nil {
			text = text[:found[0]]
		} else if oneParameterRe.MatchString(text) {
			continue
		}

		if parameter := strings.Index(text, "$"); parameter >= 0 {
			matches = append(matches, namedMatch{line: lineOf(code, head[2]+parameter), text: strings.TrimSpace(text[parameter:])})
		}
	}

	return matches
}

func withoutGenerics(text string) string {
	blanked := []byte(text)
	depth := 0

	for i, char := range blanked {
		closes := char == '>' && (i == 0 || text[i-1] != '-')

		if char == '<' {
			depth++
		}

		if depth > 0 {
			blanked[i] = ' '
		}

		if closes && depth > 0 {
			depth--
		}
	}

	return string(blanked)
}

func handWrittenFiles(rootDir string) ([]rustFile, error) {
	var files []rustFile

	err := filepath.WalkDir(filepath.Join(rootDir, "src"), func(full string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if entry.IsDir() || filepath.Ext(full) != ".rs" || entry.Name() == "mod.rs" {
			return nil
		}

		content, err := os.ReadFile(full)
		if err != nil {
			return err
		}

		if generatedfile.Is(full, string(content)) {
			return nil
		}

		relative, err := filepath.Rel(rootDir, full)
		if err != nil {
			return err
		}

		files = append(files, rustFile{path: filepath.ToSlash(relative), code: rustCode(string(content))})

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("looking for hand written files in %q: %w", rootDir, err)
	}

	return files, nil
}
