package cmd_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/udprust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const secretVerifierSpec = `
openapi: 3.1.0
info: { title: Door, version: 1.0.0 }
paths:
  /door:
    get:
      operationId: openDoor
      x-controller: door
      x-ports:
        - { kind: verifyToken, name: DoorVerifier, adapters: [secret], spec: { subject: Person } }
      responses:
        "204": { description: open }
components:
  schemas:
    Person:
      type: object
      required: [name]
      properties: { name: { type: string } }
`

const secretGateProto = `syntax = "proto3";
package door.v1;

service DoorDatagram {
  rpc Knock(Hello) returns (Welcome);
}

message Hello {
  string password = 1;
}

message Welcome {
  string greeting = 1;
}
`

func TestNoGeneratorAndNoGeneratedFileComparesASecretWithAnEqualitySign(t *testing.T) {
	sources, secrets := generatedSecretCells(t)

	kinds, err := portkinds.Embedded()
	if err != nil {
		t.Fatalf("reading the port kinds: %v", err)
	}

	for _, name := range kinds.Names() {
		kind, _ := kinds.Kind(name)
		for _, adapter := range kind.Adapters {
			secrets = append(secrets, secretFields(adapter.Config)...)
		}
	}

	if len(secrets) == 0 {
		t.Fatal("no adapter declares a secret, so this test checks nothing")
	}

	for path, source := range repositorySources(t) {
		sources[path] = source
	}

	slices.Sort(secrets)
	comparison := secretComparison(slices.Compact(secrets))

	for path, source := range sources {
		for _, found := range comparison.FindAllString(source, -1) {
			t.Errorf("%s compares a secret with %q, use the constant time function of the language", path, strings.TrimSpace(found))
		}
	}
}

func TestTheSecretRuleFindsEveryFormOfAComparison(t *testing.T) {
	comparison := secretComparison([]string{"secret"})

	for _, source := range []string{
		"if offered != self.secret {",
		"if request.{{ .GateSecretField }} == self.secret {",
		"if self.secret == offered {",
		"if self.secret.as_bytes() == offered.as_bytes() {",
		"if offered == &self.secret {",
		"if offered\n    == self.secret {",
		"if (offered !== config.secret) {",
		"if offered == c.secret:",
		"if offered.eq(&self.secret) {",
		"if self.secret.ne(offered) {",
	} {
		if !comparison.MatchString(source) {
			t.Errorf("the rule misses %q", source)
		}
	}

	for _, source := range []string{
		"verify_slices_are_equal(offered.as_bytes(), self.secret.as_bytes())",
		"secret: config.secret,",
		"if offered == self.secretary {",
	} {
		if comparison.MatchString(source) {
			t.Errorf("the rule refuses %q, which compares no secret", source)
		}
	}
}

func secretComparison(fields []string) *regexp.Regexp {
	field := `\b(?:` + strings.Join(fields, "|") + `)\b`
	path := `[&*(]*(?:\w+(?:\.|::))*`

	return regexp.MustCompile(strings.Join([]string{
		field + `(?:\.\w+\(\))*\s*[!=]==?`,
		`[!=]==?\s*` + path + field,
		field + `(?:\.\w+\(\))*\.(?:eq|ne|cmp)\(`,
		`\.(?:eq|ne|cmp)\(` + path + field,
	}, "|"))
}

func secretFields(config map[string]cellmanifest.ConfigField) []string {
	fields := []string{}

	for name, field := range config {
		if field.Secret {
			fields = append(fields, regexp.QuoteMeta(name))
		}
	}

	return fields
}

func generatedSecretCells(t *testing.T) (map[string]string, []string) {
	t.Helper()

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Cargo.toml"), []byte("[dependencies]\naws-lc-rs = \"1\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	sources := map[string]string{}

	rest, err := restrust.Generate([]byte(secretVerifierSpec), restrust.Options{Service: "door", Side: restrust.SideBoth, SrcDir: root})
	if err != nil {
		t.Fatalf("generating the rest cell: %v", err)
	}

	for _, f := range rest {
		sources["the generated rest cell "+f.Path] = f.Content
	}

	adapters := []string{udprust.GateAdapterSecret}

	udp, err := udprust.Generate([]byte(secretGateProto), udprust.Options{
		Service: "door",
		Hello:   "Knock",
		Gate:    udprust.GateSpec{Field: "password", Adapters: &adapters},
		SrcDir:  root,
	})
	if err != nil {
		t.Fatalf("generating the udp cell: %v", err)
	}

	for _, f := range udp {
		sources["the generated udp cell "+f.Path] = f.Content
	}

	secrets := []string{}

	for path, source := range sources {
		if !strings.HasSuffix(path, cellmanifest.FileName) {
			continue
		}

		manifest, err := cellmanifest.Parse([]byte(source))
		if err != nil {
			t.Fatalf("reading %s: %v", path, err)
		}

		for _, adapter := range manifest.Provides.Adapters {
			secrets = append(secrets, secretFields(adapter.Config)...)
		}
	}

	return sources, secrets
}

func repositorySources(t *testing.T) map[string]string {
	t.Helper()

	sources := map[string]string{}

	err := filepath.WalkDir("..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if entry.IsDir() {
			if slices.Contains([]string{".git", ".forge", "build", "target", "node_modules"}, entry.Name()) {
				return filepath.SkipDir
			}

			return nil
		}

		if !slices.Contains([]string{".go", ".py", ".rs", ".ts"}, filepath.Ext(path)) || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		content, err := os.ReadFile(path)
		sources[path] = string(content)

		return err
	})
	if err != nil {
		t.Fatalf("reading the sources of the repository: %v", err)
	}

	return sources
}
