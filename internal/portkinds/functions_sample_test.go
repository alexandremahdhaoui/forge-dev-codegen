package portkinds

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const sampleTool = "sample-tool"

func portOf(kind Kind) CommandPort {
	settings := map[string]string{}
	for setting := range kind.Settings {
		settings[setting] = setting
	}

	return CommandPort{Kind: kind.Kind, Settings: settings}
}

func cellOf(kinds ...Kind) CommandCell {
	formats := map[string]string{}
	command := Command{Name: "sample"}

	for _, kind := range kinds {
		command.Ports = append(command.Ports, portOf(kind))

		for setting, declared := range kind.Settings {
			formats[setting] = declared.Type
		}
	}

	cell := CommandCell{Tool: sampleTool, Commands: []Command{command}}
	for _, name := range sortedKeys(formats) {
		cell.Parameters = append(cell.Parameters, Parameter{Name: name, Format: formats[name]})
	}

	return cell
}

func kindsOf(table Table) []Kind {
	kinds := []Kind{}
	for _, name := range table.Functions().Names() {
		kinds = append(kinds, table.kinds[name])
	}

	return kinds
}

func modulesOf(ports CommandPorts, module string) (map[string]string, error) {
	files, err := ports.RustFiles(sampleHeader, "crate::"+module+"::")
	if err != nil {
		return nil, err
	}

	byPath := map[string]string{"mod.rs": "pub mod adapter;\npub mod port;\npub mod types;\n"}

	for _, file := range files {
		byPath[path.Join(file.Layer, file.Alias+".rs")] = file.Content
		byPath[path.Join(file.Layer, "mod.rs")] += "pub mod " + file.Alias + ";\n"
	}

	if _, held := byPath["adapter/mod.rs"]; !held {
		return nil, fmt.Errorf("the ports of %s rendered no adapter", module)
	}

	return byPath, nil
}

func outcomeOfFunction(t *testing.T, table Table, name string) string {
	t.Helper()

	kind := table.kinds[name]

	ports, err := table.ResolveCommands(Rust, cellOf(kind))
	if err != nil {
		return "refused: " + err.Error()
	}

	files, err := modulesOf(ports, "sample")
	if err != nil {
		return "refused: " + err.Error()
	}

	outcome, err := json.Marshal([]interface{}{files, ports.Crates(), ports.Command("sample"), functionCases(kind), table.Owners(Rust)})
	if err != nil {
		t.Fatalf("writing the outcome of %s: %v", name, err)
	}

	return string(outcome)
}

func sandboxText(value interface{}) string {
	return "sandbox.text(" + strconv.Quote(fmt.Sprint(value)) + ")"
}

func sandboxTexts(value interface{}) string {
	texts := []string{}

	entries, _ := value.([]interface{})
	for _, entry := range entries {
		texts = append(texts, sandboxText(entry))
	}

	return "vec![" + strings.Join(texts, ", ") + "]"
}

func requestValue(module, typeName string, value interface{}) string {
	types := module + "::types::run::"

	switch typeName {
	case "boolean":
		return fmt.Sprint(value)
	case "bytes":
		return sandboxText(value) + ".into_bytes()"
	case "mode":
		return "0o" + fmt.Sprint(value)
	case "optionalFile":
		held, known := value.(map[string]interface{})
		if !known {
			return "None"
		}

		return "Some(" + types + "FileContent { mode: 0o" + fmt.Sprint(held["mode"]) + ", content: " + sandboxText(held["content"]) + ".into_bytes() })"
	case "optionalString":
		if value == nil {
			return "None"
		}

		return "Some(" + sandboxText(value) + ")"
	case "stringList":
		return sandboxTexts(value)
	case "variables":
		held, _ := value.(map[string]interface{})
		variables := []string{}

		for _, name := range sortedKeys(held) {
			variables = append(variables, types+"Variable { name: "+sandboxText(name)+", value: "+sandboxText(held[name])+" }")
		}

		return "vec![" + strings.Join(variables, ", ") + "]"
	case "commitContent":
		held, old := value.(map[string]interface{})
		if !old {
			return types + "CommitContent::WorkingDirectory"
		}

		return types + "CommitContent::OldCommit { commit: " + sandboxText(held["commit"]) + ", paths: " + sandboxTexts(held["paths"]) + " }"
	default:
		return sandboxText(value)
	}
}

func requestOf(module string, kind Kind, takes map[string]interface{}) string {
	if len(kind.Takes) == 0 {
		return ""
	}

	fields := []string{}
	for _, argument := range kind.Takes {
		fields = append(fields, argument.Name+": "+requestValue(module, argument.Type, takes[argument.Name]))
	}

	return module + "::types::run::" + rustname.Pascal(kind.Kind) + " { " + strings.Join(fields, ", ") + " }"
}

var shownAnswers = map[string]string{
	"bytes":        "sandbox::read(answer)",
	"optionalFile": `answer.map_or("nothing".to_string(), |file| format!("{:04o} {}", file.mode, sandbox::read(file.content)))`,
	"string":       "answer",
	"builtCommit": `answer.files.into_iter().fold(answer.commit, |text, (name, file)| {
        let mode = if file.executable { " with mode 0755" } else { "" };
        format!("{text}\n{name}{mode}: {}", sandbox::read(file.content))
    }) + "\n"`,
}

func functionName(kind Kind) string {
	names := map[string]string{}
	for setting := range kind.Settings {
		names[setting] = setting
	}

	name, _ := expand(kind.Function, names)

	return name
}

func functionCases(kind Kind) string {
	module := "sample_crate::" + rustname.Snake(kind.Kind)
	out := ""

	for _, c := range kind.functionCases {
		settings := []string{}
		for _, setting := range sortedKeys(kind.Settings) {
			settings = append(settings, setting+": sandbox.path("+strconv.Quote(setting)+")")
		}

		out += "\n#[test]\nfn " + rustname.Snake(kind.Kind) + "_" + testName(c.Name) + "() {\n"
		out += "    let sandbox = sandbox::Sandbox::new();\n"
		out += "    let settings = " + module + "::types::sample_ports::SampleSettings { " + strings.Join(settings, ", ") + " };\n"

		for _, call := range c.Calls {
			for _, line := range call.Given {
				out += "    sandbox.run(" + strconv.Quote(line) + ");\n"
			}

			if kind.Undo == "" {
				out += readCall(module, kind, call)
			} else {
				out += changeCall(module, kind, call)
			}

			for _, check := range call.Then {
				out += "    assert_eq!(sandbox.run(" + strconv.Quote(check.Run) + "), " + strconv.Quote(*check.Prints) + ");\n"
			}
		}

		out += "}\n"
	}

	return out
}

func readCall(module string, kind Kind, call FunctionCall) string {
	out := "    let reads = " + module + "::adapter::sample_reads_system::SampleReadsSystem::new(settings.clone());\n"
	out += "    let result = " + module + "::port::sample_reads::SampleReads::" + functionName(kind) + "(&reads"

	if request := requestOf(module, kind, call.Takes); request != "" {
		out += ", " + request
	}

	out += ");\n"

	if call.Refuses != "" {
		return out + refusal("result.expect_err(\"the call was accepted\")", call.Refuses)
	}

	out += "    let answer = result.unwrap_or_else(|error| panic!(\"{}\", sandbox.chain(&error)));\n"

	return out + "    let shown = " + shownAnswers[kind.Answers] + ";\n    assert_eq!(sandbox.hidden(&shown), " + strconv.Quote(*call.Answers) + ");\n"
}

func refusal(expression, want string) string {
	return "    let refusal = sandbox.chain(&" + expression + ");\n    assert!(refusal.contains(" + strconv.Quote(want) + "), \"{refusal}\");\n"
}

func changeCall(module string, kind Kind, call FunctionCall) string {
	out := "    let run = " + module + "::adapter::run_system::RunSystem::new(sandbox.path(\"state\"));\n"
	out += "    use " + module + "::port::run::Run;\n"
	out += "    assert!(run.recover().expect(\"recovering\").is_empty());\n"
	out += "    let mut changes = " + module + "::types::sample_ports::SampleChanges::new(&settings);\n"
	out += "    changes." + functionName(kind) + "(" + requestOf(module, kind, call.Takes) + ");\n"

	if call.Refuses != "" {
		return "    {\n" + out + refusal("run.check(changes.into_list()).and_then(|checked| checked.perform()).expect_err(\"the changes were accepted\")", call.Refuses) + "    }\n"
	}

	shows := []string{}
	for _, shown := range call.Shows {
		shows = append(shows, strconv.Quote(shown))
	}

	out += "    let checked = run.check(changes.into_list()).unwrap_or_else(|error| panic!(\"{}\", sandbox.chain(&error)));\n"
	out += "    let shown: Vec<String> = checked.show().into_iter().map(|change| sandbox.shown(&change.action, &change.target, change.before, change.after) + &sandbox.shown_mode(change.mode_before, change.mode_after)).collect();\n"
	out += "    let expected: &[&str] = &[" + strings.Join(shows, ", ") + "];\n"
	out += "    assert_eq!(shown, expected);\n"
	out += "    checked.perform().unwrap_or_else(|error| panic!(\"{}\", sandbox.chain(&error)));\n"

	return "    {\n" + out + "    }\n"
}

func functionManifest(ports CommandPorts) string {
	manifest := "[workspace]\n\n[package]\nname = \"sample-crate\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[dependencies]\n"
	for _, crate := range ports.Crates() {
		crate.Optional = false
		manifest += crate.Line() + "\n"
	}

	return manifest + "\n[dev-dependencies]\nmockall = \"0.15.0\"\ntempfile = \"3\"\n"
}

func writeFunctionCrate(t *testing.T, table Table) (string, int) {
	t.Helper()

	root := t.TempDir()
	groups := map[string][]Kind{"everything": kindsOf(table)}

	for _, kind := range kindsOf(table) {
		groups[rustname.Snake(kind.Kind)] = []Kind{kind}
	}

	library := ""
	cases := "#![allow(clippy::pedantic)]\n#[path = \"support/sandbox.rs\"]\nmod sandbox;\n"
	count := 0

	for _, module := range sortedKeys(groups) {
		ports, err := table.ResolveCommands(Rust, cellOf(groups[module]...))
		if err != nil {
			t.Fatalf("resolving %s: %v", module, err)
		}

		files, err := modulesOf(ports, module)
		if err != nil {
			t.Fatalf("rendering %s: %v", module, err)
		}

		for file, content := range files {
			writeFile(t, filepath.Join(root, "src", module, file), content)
		}

		library += "pub mod " + module + ";\n"

		if module == "everything" {
			writeFile(t, filepath.Join(root, "Cargo.toml"), functionManifest(ports))

			if err := ports.CheckCrates(filepath.Join(root, "src")); err != nil {
				t.Fatalf("checking the manifest of the sample crate: %v", err)
			}

			continue
		}

		cases += functionCases(groups[module][0])
		count += len(groups[module][0].functionCases)
	}

	support, err := os.ReadFile("testdata/functions/cases_sandbox.rs")
	if err != nil {
		t.Fatalf("reading the sandbox: %v", err)
	}

	writeFile(t, filepath.Join(root, "src", "lib.rs"), library)
	writeFile(t, filepath.Join(root, "tests", "support", "sandbox.rs"), string(support))
	writeFile(t, filepath.Join(root, "tests", "cases.rs"), cases)

	return root, count
}

func gitWithoutTheSettingsOfTheUser(t *testing.T) {
	t.Helper()

	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	for _, person := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+person+"_NAME", "Sample")
		t.Setenv("GIT_"+person+"_EMAIL", "sample@example.org")
	}
}

func TestEveryCaseOfEveryKindOfACommandHoldsAgainstTheGeneratedRustCode(t *testing.T) {
	gitWithoutTheSettingsOfTheUser(t)

	root, count := writeFunctionCrate(t, embeddedTable(t))

	runCargo(t, root, "clippy", "--all-targets", "--", "-D", "warnings")

	out := runCargo(t, root, "test", "--test", "cases", "--", "--test-threads=1")
	if want := fmt.Sprintf("test result: ok. %d passed", count); !strings.Contains(out, want) {
		t.Fatalf("cargo never reported %q, so some cases did not run\n%s", want, out)
	}
}
