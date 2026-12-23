package portkinds

import (
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

func TestEachFunctionThatAKindOwnsNamesThatKind(t *testing.T) {
	owners := embeddedTable(t).Owners(Rust)

	for function, want := range map[string][]string{
		"std::time::SystemTime::now": {"readClock"},
		"std::time::Instant::now":    {"readClock"},
	} {
		if got := owners[function]; !reflect.DeepEqual(got, want) {
			t.Errorf("the owners of %s are %v, want %v", function, got, want)
		}
	}
}

func TestAnOwnedFunctionThatIsNoFullPathOrIsListedTwiceIsRefusedByName(t *testing.T) {
	for _, tc := range []struct{ name, owns, want string }{
		{"a name without its crate", "owns: [now]", `owns names "now", a name is a full path such as std::fs::write`},
		{"a path with a call", `owns: ["std::fs::write()"]`, `owns names "std::fs::write()", a name is a full path such as std::fs::write`},
		{"a function listed twice", "owns: [std::fs::write, std::fs::write]", `owns names "std::fs::write" twice`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := filesOfKind(t, "countUp")
			files["countUp/rust/language.yaml"] = &fstest.MapFile{Data: []byte("crates:\n  memory: []\n" + tc.owns + "\n")}

			_, err := Load(files)
			if err == nil || !strings.Contains(err.Error(), "the port kind countUp: the language rust: language.yaml "+tc.want) {
				t.Fatalf("want a refusal carrying %q, got %v", tc.want, err)
			}
		})
	}
}
