package hexrust_test

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clirust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexrust"
)

func specFrom(t *testing.T, files []hexrust.File) string {
	t.Helper()

	at := slices.IndexFunc(files, func(f hexrust.File) bool { return f.Path == hexrust.ConfigSpecFile })
	if at == -1 {
		t.Fatal("the generator wrote no config spec")
	}

	return files[at].Content
}

func TestEveryProgramHasAConfigFileWithoutALineInTheSpec(t *testing.T) {
	const line = "configFile: { default: \"{homeDir}/other.yaml\" }\n"

	server := func(wiring string) string {
		files, err := hexrust.Generate(hexrust.Options{
			Service: "songe-hello", SrcDir: standUpCells(t, "rest"), Cells: []string{"rest"},
			Wiring: []byte("binary: hello\ndrivers:\n  rest: { enabled: true }\n" + wiring),
		})
		if err != nil {
			t.Fatalf("generating the server: %v", err)
		}

		return specFrom(t, files)
	}

	tool := func(parameters string) string {
		files, err := generateGreeter(t, "hello", "parameters:\n  name: { type: string, default: a, description: Name }\n"+parameters+"commands:\n  greet: { description: Greet, parameters: [name] }\n", "binary: hello\n")
		if err != nil {
			t.Fatalf("generating the tool: %v", err)
		}

		return specFrom(t, files)
	}

	for name, test := range map[string]struct{ spec, path string }{
		"a server":                     {server(""), "{homeDir}/.config/hello/config.yaml"},
		"a server with another path":   {server(line), "{homeDir}/other.yaml"},
		"a tool":                       {tool(""), "{homeDir}/.config/hello/config.yaml"},
		"a tool with another path":     {tool("  " + line), "{homeDir}/other.yaml"},
		"a home directory by its name": {tool("  home: { type: string, format: directory, x-env: HOME, description: Home }\n"), "{home}/.config/hello/config.yaml"},
	} {
		t.Run(name, func(t *testing.T) {
			binary, err := configgen.FromOpenAPI([]byte(test.spec), "hello")
			if err != nil {
				t.Fatalf("reading the config spec: %v\n%s", err, test.spec)
			}

			found := map[string]configgen.Key{}
			for _, key := range binary.Config {
				found[key.Env] = key
			}

			if file := found["HELLO_CONFIG_FILE"]; !file.ConfigFile || !file.General || file.Flag != "config-file" || file.Default != test.path {
				t.Errorf("the key of the config file is %+v, want the path %s", file, test.path)
			}

			if home := found["HOME"]; !home.General || !home.Required {
				t.Errorf("the key of the home directory is %+v", home)
			}
		})
	}
}

func TestAConfigFileLineInTheWrongPlaceIsRefusedByName(t *testing.T) {
	const tool = "commands:\n  greet: { description: Greet }\n"

	for name, test := range map[string]struct{ wiring, want string }{
		"a line without a path":              {"configFile: {}\n", "configFile names no default, remove the line to keep the usual path"},
		"another key in the line":            {"configFile: { path: a }\n", `unknown field "path"`},
		"the wiring of a tool with cli.yaml": {"configFile: { default: a }\n", `the cell "cli" declares the commands, so its cli.yaml holds the line configFile`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := generateGreeter(t, "greeter", tool, "binary: greeter\n"+test.wiring)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}

	if _, err := clirust.Generate([]byte("parameters: { configFile: { type: string } }\n"+tool), clirust.Options{Tool: "a"}); err == nil {
		t.Fatal("cli.yaml accepts another key than default in the line configFile")
	}
}

func TestAServerReadsItsConfigFileAndStartsWithoutAHomeDirectory(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	write := writeUnder(t, root)

	files, err := hexrust.Generate(hexrust.Options{Service: "quiet-tool", SrcDir: root, Wiring: []byte("binary: quiet\n")})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	for _, f := range files {
		write(f.Path, f.Content)
	}

	binary, err := configgen.FromOpenAPI([]byte(specFrom(t, files)), "quiet-tool")
	if err != nil {
		t.Fatalf("reading the config spec: %v", err)
	}

	loader, err := configgen.Emit(configgen.LangRust, "config", binary)
	if err != nil {
		t.Fatalf("generating the loader: %v", err)
	}

	write("src/config/"+loader.Path, loader.Content)

	manifest := strings.Replace(quietCrateManifest, "anyhow = \"1\"\n", "anyhow = \"1\"\nserde = { version = \"1\", features = [\"derive\"] }\nserde-saphyr = \"3.1\"\n", 1)
	write("Cargo.toml", manifest+layerFeatures)

	program := buildCrate(t, root, "quiet")
	empty, filled := t.TempDir(), t.TempDir()
	writeUnder(t, filled)(filepath.Join(".config", "quiet", "config.yaml"), "colour: red\n")

	t.Run("a file below the root directory is never the usual file", func(t *testing.T) {
		run := exec.Command("bwrap", "--unshare-all", "--die-with-parent", "--clearenv",
			"--ro-bind", "/usr", "/usr", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64",
			"--ro-bind", program, "/program",
			"--ro-bind", filepath.Join(filled, ".config"), "/.config", "/program")

		if out, err := run.CombinedOutput(); err != nil {
			t.Fatalf("a program without a home directory reads /.config/quiet/config.yaml: %v\n%s", err, out)
		}
	})

	for name, test := range map[string]struct {
		env, words []string
		code       int
		want       string
	}{
		"no file at the usual path": {env: []string{"HOME=" + empty}},
		"no home directory":         {env: []string{}},
		"a file at the usual path":  {env: []string{"HOME=" + filled}, code: 1, want: "colour"},
		"a missing file that a flag names": {
			env: []string{"HOME=" + empty}, words: []string{"--config-file", "/missing.yaml"}, code: 1, want: "/missing.yaml",
		},
		"a missing file that a variable names": {env: []string{"QUIET_CONFIG_FILE=/missing.yaml"}, code: 1, want: "/missing.yaml"},
	} {
		t.Run(name, func(t *testing.T) {
			run := exec.Command(program, test.words...)
			run.Env = test.env

			out, err := run.CombinedOutput()
			if code := exitCode(t, err); code != test.code || !strings.Contains(string(out), test.want) {
				t.Fatalf("the program returned exit code %d, want %d with the text %q\n%s", code, test.code, test.want, out)
			}
		})
	}
}
