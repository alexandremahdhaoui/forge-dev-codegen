package hexrust_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexrust"
)

const quietCrateManifest = `[workspace]

[package]
name = "quiet-tool"
version = "0.1.0"
edition = "2021"

[[bin]]
name = "quiet"
path = "src/bin/zz_generated_quiet.rs"

[dependencies]
anyhow = "1"

[lints.rust]
warnings = "deny"
`

const quietConfigLoader = `#[derive(Debug)]
pub struct ArgumentError {
    argument: String,
}

impl std::fmt::Display for ArgumentError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "{:?} names no key", self.argument)
    }
}

impl std::error::Error for ArgumentError {}

#[derive(Debug)]
pub struct ConfigError {
    source: ArgumentError,
}

impl std::fmt::Display for ConfigError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "reading the arguments")
    }
}

impl std::error::Error for ConfigError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        Some(&self.source)
    }
}

pub struct QuietToolConfig {}

impl QuietToolConfig {
    pub fn load(args: &[String]) -> Result<Self, ConfigError> {
        match args.first() {
            None => Ok(Self {}),
            Some(argument) => Err(ConfigError {
                source: ArgumentError {
                    argument: argument.clone(),
                },
            }),
        }
    }
}
`

func TestACrateWithNoServerBuildsWithoutAnAsyncRuntimeAndReturnsACorrectExitCode(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	write := writeUnder(t, root)

	files, err := hexrust.Generate(hexrust.Options{
		Service: "quiet-tool",
		SrcDir:  root,
		Wiring:  []byte("binary: quiet\n"),
	})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	for _, f := range files {
		if strings.HasSuffix(f.Path, ".rs") && strings.Contains(f.Content, "tokio") {
			t.Errorf("%s names tokio although the crate has no server\n%s", f.Path, f.Content)
		}

		write(f.Path, f.Content)
	}

	write("Cargo.toml", quietCrateManifest+layerFeatures)
	write("src/config/zz_generated_config.rs", quietConfigLoader)

	binary := buildCrate(t, root, "quiet")

	out, err := exec.Command(binary).CombinedOutput()
	if code := exitCode(t, err); code != 0 {
		t.Errorf("the program returned exit code %d, want 0\n%s", code, out)
	}

	out, err = exec.Command(binary, "--loud").CombinedOutput()
	if code := exitCode(t, err); code != 1 {
		t.Errorf("the program returned exit code %d, want 1\n%s", code, out)
	}

	want := `quiet: loading the configuration: reading the arguments: "--loud" names no key`
	if strings.TrimSpace(string(out)) != want {
		t.Errorf("stderr\n got %q\nwant %q", out, want)
	}
}
