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

package hexgo_test

import (
	"math"
	"math/rand/v2"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	hotel        = "testdata/hotel"
	party        = "testdata/party"
	partyInRust  = "../clirust/testdata/party"
	manyAnswers  = 1500
	longestWords = 6
)

type bothPrograms struct {
	inGo, inRust, home string
	environment        []string
	stdin              string
}

type answer struct {
	out, err string
	code     int
}

func buildBoth(t *testing.T, name, goRoot, rustRoot string) bothPrograms {
	t.Helper()

	goprogramtest.Build(t, goRoot)
	goprogramtest.Go(t, goRoot, "vet", "./...")

	if findings, err := goldenpath.Check(goldenpath.Options{Layout: "go", RootDir: goRoot}); err != nil || len(findings) > 0 {
		t.Errorf("the layers of the program %s: %v and the error %v", name, findings, err)
	}

	programtest.Build(t, rustRoot)

	target := t.TempDir()
	both := bothPrograms{inGo: filepath.Join(t.TempDir(), name), inRust: filepath.Join(target, "debug", name), home: t.TempDir()}
	goprogramtest.Go(t, goRoot, "build", "-o", both.inGo, "./cmd/"+name)
	programtest.MustCargo(t, rustRoot, target, "build")

	return both
}

func (b bothPrograms) run(t *testing.T, program string, words []string) answer {
	t.Helper()

	var stdout, stderr strings.Builder

	command := exec.Command(program, words...)
	command.Env = append([]string{"HOME=" + b.home}, b.environment...)
	command.Dir = b.home
	command.Stdin, command.Stdout, command.Stderr = strings.NewReader(b.stdin), &stdout, &stderr
	_ = command.Run()

	return answer{out: stdout.String(), err: stderr.String(), code: command.ProcessState.ExitCode()}
}

func (b bothPrograms) check(t *testing.T, words ...string) answer {
	t.Helper()

	fromGo, fromRust := b.run(t, b.inGo, words), b.run(t, b.inRust, words)
	if fromGo == fromRust {
		return fromGo
	}

	inGo, inRust := strings.Split(fromGo.out, "\n"), strings.Split(fromRust.out, "\n")
	for i := range min(len(inGo), len(inRust)) {
		if inGo[i] != inRust[i] {
			t.Errorf("line %d of %.60q\nGo   %.300q\nRust %.300q", i+1, words, inGo[i], inRust[i])

			return fromGo
		}
	}

	t.Errorf("%.60q\nGo   %d %.300q and %d bytes\nRust %d %.300q and %d bytes", words, fromGo.code, fromGo.err, len(fromGo.out), fromRust.code, fromRust.err, len(fromRust.out))

	return fromGo
}

func randomTexts(random *rand.Rand) []string {
	parts := []string{
		" ", "  ", "\t", "\n", "\n\n", "\r", "-", "?", ":", ": ", ",", "#", " #", ".", "_", "'", "\"", "\\", "&", "*", "!", "|", ">", "%", "@", "`", "[", "]", "{", "}",
		"~", "=", "<<", "---", "...", "null", "True", "no", "Y", "off", "nan", ".inf", "+", "0", "1", "7", "59", "60", "0x", "0o", "0b", "0B", "e", "E", "1e5", ".5", "1_0",
		"2026-12-25", "2026-1-2", "T", "t", "10:30", ":05", ":61", "Z", "+01:00", "a", "ada", "K", "ſ", "\u00a0", "\u0085", "\u2028", "\u200e", "\ufeff", "\uffff", "\ufffd",
		"\x01", "\x07", "\x1b", "\x7f", "\u009b", "🍋", "é", "tea & 🍋", "a: b\nc", "say \"hi\"", "\v", "\f", "\b", strings.Repeat("long ", 30), "9007199254740993",
	}

	texts := slices.Clone(parts)

	for range manyAnswers {
		text := ""
		for range 1 + random.IntN(longestWords) {
			text += parts[random.IntN(len(parts))]
		}

		texts = append(texts, text)
	}

	return slices.DeleteFunc(texts, func(text string) bool { return text == "a" })
}

func randomNumbers(random *rand.Rand) []string {
	numbers := []string{
		"0", "-0", "1", "-1", "9007199254740993", "9223372036854775807", "-9223372036854775808", "9223372036854775808", "0.1", "1.5", "1e15", "1e16", "1e17", "123456789012345680",
		"0.0001", "0.00001", "0.000001", "0.00012345", "1.5e-7", "1.7976931348623157e308", "5e-324", "2.2250738585072014e-308", "1e21", "1e22", "1.25e100", "none",
	}

	for range manyAnswers {
		if number := math.Float64frombits(random.Uint64()); !math.IsNaN(number) && !math.IsInf(number, 0) {
			numbers = append(numbers, strconv.FormatFloat(number, 'g', -1, 64))
		}

		betweenTwoDecimals := math.Ldexp(float64(1<<52+random.Int64N(1<<52)), random.IntN(40)-10)
		numbers = append(numbers, strconv.FormatFloat(betweenTwoDecimals, 'g', -1, 64))
		numbers = append(numbers, strconv.FormatFloat(random.NormFloat64()*math.Pow10(random.IntN(24)-6), 'f', random.IntN(8), 64), strconv.FormatInt(int64(random.Uint64()), 10))
	}

	return numbers
}

func TestGoAndRustPrintTheSameAnswerInEachFormat(t *testing.T) {
	t.Parallel()

	goRoot, rustRoot := goprogramtest.Copy(t, hotel+"/go"), programtest.Copy(t, hotel+"/rust")

	for _, file := range []string{"controllers.yaml", "wiring.yaml"} {
		goprogramtest.Write(t, goRoot, file, goprogramtest.Read(t, hotel, file))
		goprogramtest.Write(t, rustRoot, file, goprogramtest.Read(t, hotel, file))
	}

	commands := goprogramtest.Read(t, hotel, "cli.yaml")
	goprogramtest.Write(t, goRoot, "internal/driver/clidriver/cli.yaml", commands)
	goprogramtest.Write(t, rustRoot, "src/driver/cli/cli.yaml", commands)

	both := buildBoth(t, "hotel", goRoot, rustRoot)
	random := rand.New(rand.NewPCG(20261226, 1))
	texts, numbers := randomTexts(random), randomNumbers(random)

	for _, test := range []struct {
		command string
		formats []string
	}{
		{"rooms", []string{"json", "name", "table", "yaml"}},
		{"stay", []string{"json", "table", "yaml"}},
		{"stays", []string{"json", "name", "table", "yaml"}},
	} {
		for _, format := range test.formats {
			for name, words := range map[string][]string{
				"no entry":           {},
				"one entry":          {"tea & 🍋"},
				"a very long key":    {strings.Repeat("k", 1025), "ada"},
				"many texts":         texts,
				"many numbers":       numbers,
				"not a finite value": {"inf", "-inf", "nan"},
			} {
				t.Run(test.command+" as "+format+" with "+name, func(t *testing.T) {
					both.check(t, append([]string{test.command, "--output", format, "--"}, words...)...)
				})
			}
		}
	}

	t.Run("each text alone", func(t *testing.T) {
		for _, text := range texts[:120] {
			both.check(t, "stays", "-oyaml", "--", text)
			both.check(t, "stays", "-ojson", "--", text)
		}
	})

	t.Run("an empty word is no entry of a list", func(t *testing.T) {
		for _, words := range [][]string{{"stays", ""}, {"stays", "ada", ""}, {"stays", "", "ada"}, {"rooms", "-ojson", "--", "", ""}} {
			if got := both.check(t, words...); got.code != 1 || got.out != "" {
				t.Errorf("%q gives %+v", words, got)
			}
		}
	})

	t.Run("a word in a refusal has the same form", func(t *testing.T) {
		for _, text := range append([]string{"\u0301a", "a\u0301", "\u200d", "'"}, texts[:200]...) {
			both.check(t, "stays", "--", text, "")

			if !strings.HasPrefix(text, "-") {
				both.check(t, text)
			}
		}
	})

	t.Run("two dashes in front of the command are no argument", func(t *testing.T) {
		for _, words := range [][]string{{"--", "stays"}, {"--"}, {"--", "--help"}, {"--", "--"}, {"--config-file=a", "--", "stays"}, {"--config-file", "--", "--", "stays"}} {
			if got := both.check(t, words...); got.code != 2 || got.err != "hotel: unknown argument \"--\", see --help\n" {
				t.Errorf("%q gives %+v", words, got)
			}
		}
	})

	t.Run("a single dash is no command", func(t *testing.T) {
		for _, words := range [][]string{{"-", "stays"}, {"-"}, {"-", "-"}, {"stays", "-", "-ojson"}} {
			both.check(t, words...)
		}
	})

	t.Run("an integer above 2 to the power of 53 keeps every digit", func(t *testing.T) {
		if got := both.check(t, "rooms", "-o", "json", "9007199254740993"); !strings.Contains(got.out, `"pricePerNight": 9007199254740993,`) {
			t.Errorf("got %s", got.out)
		}
	})
}

func TestGoAndRustChooseTheFormatInTheSameWay(t *testing.T) {
	t.Parallel()

	goRoot := goprogramtest.Copy(t, party)
	goprogramtest.Write(t, goRoot, "controllers.yaml", goprogramtest.Read(t, partyInRust, "controllers.yaml"))
	goprogramtest.Write(t, goRoot, "wiring.yaml", goprogramtest.Read(t, partyInRust, "wiring.yaml"))
	goprogramtest.Write(t, goRoot, "internal/driver/clidriver/cli.yaml", goprogramtest.Read(t, partyInRust, "src/driver/cli/cli.yaml"))

	both := buildBoth(t, "party", goRoot, programtest.Copy(t, partyInRust))

	t.Run("the default, each form of the flag and each number of selected items", func(t *testing.T) {
		for _, words := range []string{
			"guests", "guests --output=table", "guests -o name", "guests -oname", "guests -o=name", "guests --output json", "guests --crowd=none -o yaml", "guests --crowd=none",
			"host", "host -o json", "welcome", "seats", "seats --crowd=none", "seats -o name", "cards", "cards ada", "cards -o yaml", "cards ada -o yaml", "cards ada eve -o yaml",
			"cards ada nobody -o yaml", "cards ada -o json", "cards bob -o json", "cards nobody -o json", "cards ada -o name", "guests --crowd=endless -o json", "guests --crowd=endless -o yaml",
			"guests --crowd=endless", "-o json guests", "--output=json guests", "--output json guests", "-ojson guests", "welcome -o json", "welcome --output=json", "-o json welcome",
		} {
			both.check(t, strings.Fields(words)...)
		}
	})

	t.Run("a short flag means the same as its long flag", func(t *testing.T) {
		for words, long := range map[string]string{
			"guests -c none":             "guests --crowd=none",
			"guests -cnone":              "guests --crowd=none",
			"guests -c=none":             "guests --crowd=none",
			"guests -cendless -oyaml":    "guests --crowd=endless --output=yaml",
			"guests -c=":                 "guests --crowd=",
			"guests -c many":             "guests --crowd=many",
			"seats -s":                   "seats --with-side",
			"seats -s=true":              "seats --with-side=true",
			"seats -s=false":             "seats --with-side=false",
			"seats -sc none":             "seats --with-side --crowd=none",
			"seats -scnone -oname":       "seats --with-side --crowd=none --output=name",
			"-c none guests":             "--crowd=none guests",
			"-cnone guests":              "--crowd=none guests",
			"-s seats":                   "--with-side seats",
			"guests -s":                  "guests --with-side",
			"cards ada -- -c":            "cards ada -- -c",
			"guests --crowd=some -cnone": "guests --crowd=some --crowd=none",
		} {
			short, asLong := both.check(t, strings.Fields(words)...), both.check(t, strings.Fields(long)...)
			if short != asLong {
				t.Errorf("%s gives %+v\n%s gives %+v", words, short, long, asLong)
			}
		}
	})

	t.Run("a column with shownWith is there only while its parameter is true", func(t *testing.T) {
		const without, with = "SEAT ROW   GUEST\n2          ada\n<none>     8080\n", "SEAT ROW   SIDE     GUEST\n2          <none>   ada\n<none>     <none>   8080\n"

		for words, want := range map[string]string{
			"seats": without, "seats --with-side=false": without, "seats --with-side": with, "seats -s": with, "seats -s --crowd=none": "", "seats -s -oname": "ada\n8080\n",
		} {
			if got := both.check(t, strings.Fields(words)...); got.out != want {
				t.Errorf("%s prints\n%s\nwant\n%s", words, got.out, want)
			}
		}
	})

	t.Run("the help shows a short flag in front of its long flag", func(t *testing.T) {
		for _, program := range []string{both.inGo, both.inRust} {
			got := both.run(t, program, []string{"seats", "--help"})
			for _, want := range []string{"  -c, --crowd <none|some|endless>  ", "  -s, --with-side[=<true|false>]  "} {
				if !strings.Contains(got.out, want) {
					t.Errorf("%s misses %q\n%s", program, want, got.out)
				}
			}
		}
	})

	t.Run("the help keeps the lines of a description below each other", func(t *testing.T) {
		for _, program := range []string{both.inGo, both.inRust} {
			got := both.run(t, program, []string{"seats", "--help"})
			before, _, _ := strings.Cut(got.out, "Guests that come")
			margin := strings.Repeat(" ", len(before)-strings.LastIndex(before, "\n")-1)
			want := " [default: some]\n" + margin + "none     Nobody comes\n" + margin + "endless  The door stays open\n"

			if !strings.Contains(got.out, want) {
				t.Errorf("%s misses %q\n%s", program, want, got.out)
			}
		}
	})

	t.Run("a command that only reads gets the path as typed and the bytes of a file or of the standard input", func(t *testing.T) {
		absolute := filepath.Join(both.home, "a.txt")
		goprogramtest.Write(t, both.home, "a.txt", "dear \xffa")
		goprogramtest.Write(t, both.home, "drafts/empty.txt", "")

		reader := both
		reader.stdin = "typed"

		for words, want := range map[string]answer{
			"read -l a.txt":                       {out: "a.txt holds 7 bytes: dear \ufffda\n"},
			"read --letter=./a.txt":               {out: "./a.txt holds 7 bytes: dear \ufffda\n"},
			"read -l " + absolute:                 {out: absolute + " holds 7 bytes: dear \ufffda\n"},
			"read -l drafts/../a.txt":             {out: "drafts/../a.txt holds 7 bytes: dear \ufffda\n"},
			"read -l drafts/empty.txt":            {out: "drafts/empty.txt holds 0 bytes: \n"},
			"read -l -":                           {out: "standard input holds 5 bytes: typed\n"},
			"read -l-":                            {out: "standard input holds 5 bytes: typed\n"},
			"read --letter -":                     {out: "standard input holds 5 bytes: typed\n"},
			"read --letter=-":                     {out: "standard input holds 5 bytes: typed\n"},
			"read -l b.txt":                       {err: "party: cannot read b.txt: No such file or directory\n", code: 1},
			"read -l drafts":                      {err: "party: cannot read drafts: Is a directory\n", code: 1},
			"read -l a.txt/b":                     {err: "party: cannot read a.txt/b: Not a directory\n", code: 1},
			"read -l " + strings.Repeat("a", 300): {err: "party: cannot read " + strings.Repeat("a", 300) + ": File name too long\n", code: 1},
		} {
			if got := reader.check(t, strings.Fields(words)...); got != want {
				t.Errorf("%s\ngot  %+v\nwant %+v", words, got, want)
			}
		}
	})

	t.Run("a dash is no command of a program with a secret", func(t *testing.T) {
		both.check(t, "-", "cards")
		both.check(t, "--", "cards")
	})

	t.Run("an empty word hides the other words of a program with a secret", func(t *testing.T) {
		if got := both.check(t, "cards", "ada", ""); got.code != 1 || got.out != "" || strings.Contains(got.err, "ada") {
			t.Errorf("got %+v", got)
		}
	})

	t.Run("a wrong use of the flag gets the same sentence", func(t *testing.T) {
		for words, want := range map[string]string{
			"guests -o xml":           "invalid value 'xml' for '--output <FORMAT>'\n  [possible values: json, name, table, yaml]",
			"guests --output=":        "a value is required for '--output <FORMAT>' but none was supplied\n  [possible values: json, name, table, yaml]",
			"guests -o -":             "invalid value '-' for '--output <FORMAT>'\n  [possible values: json, name, table, yaml]",
			"host -o table":           "invalid value 'table' for '--output <FORMAT>'\n  [possible values: json, yaml]",
			"guests -o":               "a value is required for '--output <FORMAT>' but none was supplied\n  [possible values: json, name, table, yaml]",
			"guests -o --crowd=none":  "a value is required for '--output <FORMAT>' but none was supplied\n  [possible values: json, name, table, yaml]",
			"guests -o json -o yaml":  "the argument '--output <FORMAT>' cannot be used multiple times",
			"guests -o json --output": "a value is required for '--output <FORMAT>' but none was supplied",
		} {
			for _, program := range []string{both.inGo, both.inRust} {
				if got := both.run(t, program, strings.Fields(words)); got.code != 2 || got.out != "" || !strings.Contains(got.err, want) {
					t.Errorf("%s %s\ngot  %+v\nwant %s", program, words, got, want)
				}
			}
		}
	})

	t.Run("the help names the formats and the default", func(t *testing.T) {
		for _, program := range []string{both.inGo, both.inRust} {
			got := both.run(t, program, []string{"guests", "--help"})
			if want := "Format of the output [default: table] [possible values: json, name, table, yaml]\n"; !strings.Contains(got.out, "  -o, --output <FORMAT>  ") || !strings.Contains(got.out, want) {
				t.Errorf("%s misses %s\n%s", program, want, got.out)
			}
		}
	})

	t.Run("no format shows a part of a secret", func(t *testing.T) {
		for _, password := range []string{"-----BEGIN KEY-----\nMIIEvQ==\n-----END KEY-----\n", "pass\nword\"1", "pass\tword\\1", "\u001b[31mpass\"word", "password\u007f1", "12345678"} {
			both.environment = []string{"PARTY_PASSWORD=" + password}

			for _, format := range []string{"json", "name", "table", "yaml"} {
				if got := both.check(t, "badge", "-o", format); got.code != 0 || !strings.Contains(got.out, "hidden") {
					t.Errorf("%q as %s gives %+v", password, format, got)
				}
			}
		}
	})
}
