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

package nocomment_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/nocomment"
)

func commentsOf(t *testing.T, file, source string) []string {
	t.Helper()

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, file), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}

	findings, err := nocomment.Scan(nocomment.Options{RootDir: root})
	if err != nil {
		t.Fatalf("scanning: %v", err)
	}

	var comments []string
	for _, finding := range findings {
		comments = append(comments, fmt.Sprintf("%d %s", finding.Line, finding.Text))
	}

	return comments
}

func TestATextThatLooksLikeACommentHidesNoRealComment(t *testing.T) {
	for file, sources := range map[string]map[string]string{
		"lib.rs": {
			"a raw text":                                 `let a = r#"forge://x"#;`,
			"a raw text with a quote":                    `let a = r#"say "forge://x" /* "#;`,
			"a raw text with several signs":              `let a = r###"one "## // two"###;`,
			"a raw text without a sign":                  `let a = r"C:\"; let b = "//";`,
			"a raw text of bytes":                        `let a = br##"a"# // b"##;`,
			"a raw text of C":                            `let a = cr#"a " // b"#;`,
			"a text of bytes":                            `let a = b"\"//";`,
			"a text over two lines":                      "let a = \"one \\\n  // two\n// three\";",
			"a character that is a quote":                `let a = ['"', '\'', '\\', b'"', '/']; let b = "//";`,
			"a character outside of ASCII":               `let a = '🥞'; let b = '\u{1F95E}'; let c = "//";`,
			"a lifetime":                                 `fn a<'a>(b: &'a str, c: &'static str) -> &'a str { "//" }`,
			"a label":                                    `'outer: loop { break 'outer; } let a = "//";`,
			"a raw name":                                 `let r#type = "//"; let bar = "/*";`,
			"a name that ends with the letter of a text": `call!(for"//"); let a = "/*";`,
		},
		"main.go": {
			"a raw text with a backslash":  "var a = `C:\\` + \"//\"",
			"a raw text over two lines":    "var a = `one\n// two \" '`",
			"a character that is a quote":  `var a = []rune{'"', '\'', '\\', '/', '` + "`" + `'}; var b = "//"`,
			"a text with a quote":          `var a = "\"//\\"`,
			"a character outside of ASCII": `var a, b = '🥞', "//"`,
		},
		"main.py": {
			"a raw text":                             `a = r"\"# b" + r'\\' + "#"`,
			"a text over three lines":                "a = \"\"\"one\n# two ' \"\" \\\n# three\"\"\"",
			"a raw text over two lines":              "a = rb'''one\\'''# two\n# three'''",
			"a formatted text with a format":         `a = f"{b:#x} {b!r:>{c}} # d {{ # }}"`,
			"a formatted text with a quote inside":   `a = f"{b["#"]} {c['#']} {f"{d["#"]}#"}"`,
			"a formatted text with a name of a sign": `a = f"\N{NUMBER SIGN}# {b}"`,
			"a formatted raw text":                   `a = rf"\{b["#"]}\d#"`,
			"a text that goes on":                    "a = 'one \\\n# two'",
		},
		"main.ts": {
			"a template with a text inside":      "const a = `//${b(\"`\", { c: '}' })}//`;",
			"a template inside a template":       "const a = `${b ? `// ${c}` : \"//\"} /*`;",
			"a pattern with slashes":             `const a = /https?:\/\//; const b = "//";`,
			"a pattern with a class":             `const a = b.replace(/[/*"'` + "`" + `]/g, "//");`,
			"a pattern after a keyword":          `function a(b) { return /"/.test(b) } const c = "//";`,
			"a pattern in a list":                `const a = [/'/, /\/*x/, /\\/]; const b = "//";`,
			"a division":                         `const a = b / c / d; const e = f[0] / (g) / 2; const h = "//";`,
			"a division after a sure value":      `const a = b! / 2; let c = d++ / 2; const e = "//";`,
			"a property with the name of a word": `const a = b.return / 2; const c = "/ //";`,
			"a text with a quote":                `const a = "'//\"" + '"//\'';`,
			"a text that goes on":                "const a = 'one \\\n// two';",
		},
	} {
		start, comment := "", "// real"

		switch file {
		case "main.go":
			start = "package a; "
		case "main.py":
			comment = "# real"
		}

		for name, source := range sources {
			t.Run(file+" "+name, func(t *testing.T) {
				if found := commentsOf(t, file, start+source+"\n"); found != nil {
					t.Errorf("a text counts as a comment: %q", found)
				}

				line := 1
				for _, letter := range source {
					if letter == '\n' {
						line++
					}
				}

				want := []string{fmt.Sprintf("%d %s", line, comment), fmt.Sprintf("%d %s", line+1, comment)}
				if found := commentsOf(t, file, start+source+" "+comment+"\n"+comment+"\n"); !slices.Equal(found, want) {
					t.Errorf("want %q, got %q", want, found)
				}
			})
		}
	}
}

func TestOnlyTheExactLineThatExportsAGoFunctionToCIsNoComment(t *testing.T) {
	const (
		start    = "package main\n\nimport \"C\"\n\n"
		function = "func search(a *C.char) *C.char { return a }\n"
	)

	if found := commentsOf(t, "main.go", start+"//export search\n"+function+"\n//export größe_2\nfunc größe_2() {}\n"); found != nil {
		t.Errorf("a line that exports a function counts as a comment: %q", found)
	}

	for name, test := range map[string]struct{ file, source, want string }{
		"a space in front of export":         {"main.go", start + "// export search\n" + function, "5 // export search"},
		"no name":                            {"main.go", start + "//export\n" + function, "5 //export"},
		"a space in place of the name":       {"main.go", start + "//export \n" + function, "5 //export"},
		"two spaces in front of the name":    {"main.go", start + "//export  search\n" + function, "5 //export  search"},
		"the name of another function":       {"main.go", start + "//export searching\n" + function, "5 //export searching"},
		"the start of the name":              {"main.go", start + "//export sear\n" + function, "5 //export sear"},
		"a text after the name":              {"main.go", start + "//export search the files\n" + function, "5 //export search the files"},
		"a space after the name":             {"main.go", start + "//export search \n" + function, "5 //export search"},
		"an empty line above the function":   {"main.go", start + "//export search\n\n" + function, "5 //export search"},
		"another line above the function":    {"main.go", start + "//export search\nvar a = 1\n" + function, "5 //export search"},
		"a line above a method":              {"main.go", start + "//export search\nfunc (a b) search() {}\n", "5 //export search"},
		"a line above a variable":            {"main.go", start + "//export search\nvar search = 1\n", "5 //export search"},
		"a line above a function with types": {"main.go", start + "//export search\nfunc search[T any](a T) {}\n", "5 //export search"},
		"a line behind code":                 {"main.go", start + "var a = 1 //export search\n" + function, "5 //export search"},
		"a line at the end of the file":      {"main.go", start + "//export search", "5 //export search"},
		"a block":                            {"main.go", start + "/*export search*/\n" + function, "5 /*export search*/"},
		"another line for the compiler":      {"main.go", start + "//go:noinline\n" + function, "5 //go:noinline"},
		"the line in Rust":                   {"lib.rs", "fn a() {}\n//export search\nfn search() {}\n", "2 //export search"},
		"the line in Rust above a Go line":   {"lib.rs", "fn a() {}\n//export search\nfunc search() {}\n", "2 //export search"},
		"the line in TypeScript":             {"main.ts", "let a = 1;\n//export search\nfunc search() {}\n", "2 //export search"},
	} {
		t.Run(name, func(t *testing.T) {
			if found := commentsOf(t, test.file, test.source); !slices.Equal(found, []string{test.want}) {
				t.Errorf("want %q, got %q", test.want, found)
			}
		})
	}
}

func TestACommentIsReportedOnceWithItsLine(t *testing.T) {
	for name, test := range map[string]struct {
		file, source string
		want         []string
	}{
		"a block inside a block in Rust":           {"lib.rs", "fn a() {}\n/* one /* two */ // three\n*/ fn b() {}\n// four", []string{"2 /* one /* two */ // three\n*/", "4 // four"}},
		"documentation in Rust":                    {"lib.rs", "fn a() {}\n/// \"one\nfn b() {} //! 'two", []string{"2 /// \"one", "3 //! 'two"}},
		"a block without an end in Rust":           {"lib.rs", "fn a() {}\n/* one", []string{"2 /* one"}},
		"a text without an end in Rust":            {"lib.rs", "fn a() {} // one\nlet b = r#\"", []string{"1 // one"}},
		"a block inside a block in Go":             {"main.go", "package a\n/* one /* two */ var b = 1 // three", []string{"2 /* one /* two */", "2 // three"}},
		"an empty block in TypeScript":             {"main.ts", "let a = 1;\n/**/ let b = 2; /*/ one */", []string{"2 /**/", "2 /*/ one */"}},
		"a comment in a template":                  {"main.ts", "let a = `${b /* one */}`;", []string{"1 /* one */"}},
		"a comment after a pattern":                {"main.ts", "let a = /b/; // it's\nlet c = \"//\"; // two", []string{"1 // it's", "2 // two"}},
		"a comment in a formatted text":            {"main.py", "a = f\"\"\"{\n  b # one\n}# two\"\"\"\n# three", []string{"2 # one", "4 # three"}},
		"a quote without an end in one line":       {"main.ts", "let a = <b>it's</b>;\n// one", []string{"2 // one"}},
		"the first line of a script":               {"main.ts", "#!/usr/bin/env node\nlet a = 1; // one", []string{"2 // one"}},
		"a comment before Windows line ends in Go": {"main.go", "package a\r\n// one\r\n\r\n// two\r\n", []string{"2 // one", "4 // two"}},
	} {
		t.Run(name, func(t *testing.T) {
			if found := commentsOf(t, test.file, test.source); !slices.Equal(found, test.want) {
				t.Errorf("want %q, got %q", test.want, found)
			}
		})
	}
}
