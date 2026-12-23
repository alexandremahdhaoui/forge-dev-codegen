package goldenpath

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clippylist"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
)

var generatedCodeCrates = []string{"chrono", "prost", "serde", "serde_json", "thiserror", "uuid"}

type cargoDependency struct {
	Name     string `json:"name"`
	Rename   string `json:"rename"`
	Kind     string `json:"kind"`
	Optional bool   `json:"optional"`
}

type cargoPackage struct {
	ManifestPath string              `json:"manifest_path"`
	Dependencies []cargoDependency   `json:"dependencies"`
	Features     map[string][]string `json:"features"`
}

func readCargoPackage(rootDir string) (cargoPackage, error) {
	root, err := filepath.Abs(rootDir)
	if err != nil {
		return cargoPackage{}, fmt.Errorf("resolving %q: %w", rootDir, err)
	}

	if root, err = filepath.EvalSymlinks(root); err != nil {
		return cargoPackage{}, fmt.Errorf("resolving %q: %w", rootDir, err)
	}

	var stderr strings.Builder

	command := exec.Command("cargo", "metadata", "--no-deps", "--format-version", "1", "--offline")
	command.Dir = root
	command.Stderr = &stderr

	out, err := command.Output()
	if err != nil {
		return cargoPackage{}, fmt.Errorf("reading Cargo.toml of %q with cargo metadata: %w: %s", rootDir, err, strings.TrimSpace(stderr.String()))
	}

	var metadata struct {
		Packages []cargoPackage `json:"packages"`
	}
	if err := json.Unmarshal(out, &metadata); err != nil {
		return cargoPackage{}, fmt.Errorf("parsing the answer of cargo metadata for %q: %w", rootDir, err)
	}

	for _, found := range metadata.Packages {
		if found.ManifestPath == filepath.Join(root, "Cargo.toml") {
			return found, nil
		}
	}

	return cargoPackage{}, fmt.Errorf("cargo metadata names no package in %q", rootDir)
}

func checkCargoManifest(rootDir string, cratesOfEveryLayer []string) ([]Finding, error) {
	manifest, err := readCargoPackage(rootDir)
	if err != nil {
		return nil, err
	}

	return append(dependencyFindings(manifest, append(cratesOfEveryLayer, generatedCodeCrates...)), featureFindings(manifest)...), nil
}

func dependencyFindings(manifest cargoPackage, ofEveryLayer []string) []Finding {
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
				Message: fmt.Sprintf("every layer reaches the dependency %q, set optional = true and list %q under the feature of its layer", dependency.Name, "dep:"+dependency.name()),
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

func (d cargoDependency) name() string {
	if d.Rename != "" {
		return d.Rename
	}

	return d.Name
}

func featureFindings(manifest cargoPackage) []Finding {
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

				generated, err := isGenerated(full)
				if err != nil {
					return nil, err
				}

				files = append(files, rustFile{
					path:      filepath.ToSlash(filepath.Join(dir, entry.Name())),
					layer:     layer,
					generated: generated,
					code:      rustCode(string(content)),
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

var hiddenCodeRe = regexp.MustCompile(`\bcfg\w*|#\s*!?\s*\[\s*path\b|\binclude\s*!`)

func checkNoCodeIsHidden(rootDir string, cells []string) ([]Finding, error) {
	files, err := layerFiles(rootDir, cells)
	if err != nil {
		return nil, err
	}

	var findings []Finding

	for _, file := range files {
		code := testOnlyRe.ReplaceAllString(file.code, "")
		for _, found := range hiddenCodeRe.FindAllStringIndex(code, -1) {
			findings = append(findings, Finding{
				Rule:    "rust-hidden-code",
				Path:    file.path,
				Message: fmt.Sprintf("line %d hides code from the layer check with %q, a layer allows only cfg(test)", lineOf(code, found[0]), code[found[0]:found[1]]),
			})
		}
	}

	return findings, nil
}

var otherAdapterRe = regexp.MustCompile(`\b(?:adapter|super)\b`)

var reexportRe = regexp.MustCompile(`\b(?:use|type|macro_rules|path)\b`)

func checkAdaptersStandAlone(rootDir string, cells []string) ([]Finding, error) {
	files, err := layerFiles(rootDir, cells)
	if err != nil {
		return nil, err
	}

	var findings []Finding

	for _, file := range files {
		if file.layer != rustlayers.Adapter || filepath.Base(file.path) == "mod.rs" {
			continue
		}

		code := withoutTestItems(file.code)
		for _, found := range otherAdapterRe.FindAllStringIndex(code, -1) {
			findings = append(findings, Finding{
				Rule:    "rust-adapter-uses-adapter",
				Path:    file.path,
				Message: fmt.Sprintf("line %d names %q, an adapter uses only ports and types through a path that starts with crate", lineOf(code, found[0]), code[found[0]:found[1]]),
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

		code := rustCode(string(content))
		for _, found := range reexportRe.FindAllStringIndex(code, -1) {
			findings = append(findings, Finding{
				Rule:    "rust-module-root",
				Path:    filepath.ToSlash(root),
				Message: fmt.Sprintf("line %d gives a layer a second path, this file holds only mod lines", lineOf(code, found[0])),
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

func checkControllersHoldNoAdapter(rootDir string, cells []string) ([]Finding, error) {
	files, err := layerFiles(rootDir, cells)
	if err != nil {
		return nil, err
	}

	var traits []string

	for _, file := range files {
		if file.layer != rustlayers.Port {
			continue
		}

		for _, found := range portTraitRe.FindAllStringSubmatch(withoutTestItems(file.code), -1) {
			traits = append(traits, found[1])
		}
	}

	if len(traits) == 0 {
		return nil, nil
	}

	names := strings.Join(traits, "|")
	adapterRe := regexp.MustCompile(`\bimpl\b[^{};]*\b(` + names + `)\s+for\b|\b(` + names + `)\s+as\s+_?[A-Za-z]`)

	var findings []Finding

	for _, file := range files {
		if file.layer != rustlayers.Controller || file.generated {
			continue
		}

		code := withoutTestItems(file.code)
		for _, found := range adapterRe.FindAllStringSubmatchIndex(code, -1) {
			trait := found[2:4]
			if trait[0] < 0 {
				trait = found[4:6]
			}

			findings = append(findings, Finding{
				Rule:    "rust-adapter-in-controller",
				Path:    file.path,
				Message: fmt.Sprintf("line %d implements or renames the port %q, only an adapter implements a port", lineOf(code, trait[0]), code[trait[0]:trait[1]]),
			})
		}
	}

	return findings, nil
}
