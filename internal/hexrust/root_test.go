package hexrust_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexrust"
)

type configProperty struct {
	Default      any    `json:"default"`
	Description  string `json:"description"`
	Env          string `json:"x-env"`
	Flag         string `json:"x-flag"`
	Secret       bool   `json:"x-secret"`
	RequiredWhen *struct {
		Key    string `json:"key"`
		Equals string `json:"equals"`
	} `json:"x-required-when"`
}

func TestEveryFileOfTheRootHasItsPlace(t *testing.T) {
	files, err := generate(t, copyOfTheProgram(t), cellsOfTheProgram...)
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"src/adapter/mod.rs",
		"src/adapter/zz_generated_chat_event_memory_feed.rs",
		"src/adapter/zz_generated_chat_memory.rs",
		"src/adapter/zz_generated_chat_sqlite.rs",
		"src/adapter/zz_generated_clock_system.rs",
		"src/adapter/zz_generated_note_reads_system.rs",
		"src/adapter/zz_generated_pass_memory.rs",
		"src/adapter/zz_generated_run_system.rs",
		"src/adapter/zz_generated_ticket_verifier_client.rs",
		"src/adapter/zz_generated_ticket_verifier_secret.rs",
		"src/bin/zz_generated_social.rs",
		"src/config/mod.rs",
		"src/controller/mod.rs",
		"src/controller/zz_generated_authentication_controller.rs",
		"src/controller/zz_generated_authentication_controller_impl.rs",
		"src/controller/zz_generated_changes.rs",
		"src/controller/zz_generated_changes_run.rs",
		"src/controller/zz_generated_controller_error.rs",
		"src/controller/zz_generated_friend_controller.rs",
		"src/controller/zz_generated_friend_controller_impl.rs",
		"src/controller/zz_generated_port_errors.rs",
		"src/driver/mod.rs",
		"src/lib.rs",
		"src/port/mod.rs",
		"src/port/zz_generated_chat_event_subscribe.rs",
		"src/port/zz_generated_chat_store.rs",
		"src/port/zz_generated_identity_client.rs",
		"src/port/zz_generated_ticket_verifier.rs",
		"src/types/mod.rs",
		"src/types/zz_generated_identity_messages.rs",
		"src/types/zz_generated_mood.rs",
		"src/types/zz_generated_subject.rs",
		"src/util/mod.rs",
		"zz_generated_clippy.toml",
		"zz_generated_config_spec.yaml",
	} {
		if files[want] == "" {
			t.Errorf("the root holds no %s", want)
		}
	}

	if _, built := files[hexrust.BuildScriptFile]; built {
		t.Error("no cell has a build script and the root has one")
	}

	for path, content := range files {
		if strings.Contains(content, "#[path") {
			t.Errorf("%s names a file with an attribute", path)
		}
	}
}

func TestTheRootMountsTheLayersAndEachLayerMountsItsCells(t *testing.T) {
	files, err := generate(t, copyOfTheProgram(t), cellsOfTheProgram...)
	if err != nil {
		t.Fatal(err)
	}

	for path, want := range map[string]string{
		"src/lib.rs":            "#[cfg(feature = \"layer-types\")]\npub mod types;\npub mod util;\n",
		"src/driver/mod.rs":     "\npub mod lines;\npub mod tray;\n",
		"src/adapter/mod.rs":    "\npub mod identity_client;\npub mod zz_generated_chat_event_memory_feed;\n",
		"src/util/mod.rs":       "\npub mod first_line;\n",
		"src/controller/mod.rs": "#[cfg(feature = \"layer-controller\")]\nmod friend_controller;\n",
	} {
		if !strings.Contains(files[path], want) {
			t.Errorf("%s lacks %q\n%s", path, want, files[path])
		}
	}

	if strings.Contains(files["src/lib.rs"], "lines") || strings.Contains(files["src/driver/mod.rs"], "pub use") {
		t.Error("the root mounts a cell, or the drivers export names")
	}
}

func TestEveryKeyOfTheConfigNamesItsProgramAndItsOwner(t *testing.T) {
	root := copyOfTheProgram(t)
	change(t, root, "src/adapter/identity_client/zz_generated_cell.yaml", ", description: The endpoint the identity client dials", "")

	files, err := generate(t, root, cellsOfTheProgram...)
	if err != nil {
		t.Fatal(err)
	}

	var spec struct {
		Paths      any `json:"paths"`
		Components struct {
			Schemas map[string]struct {
				Required   []string                  `json:"required"`
				Properties map[string]configProperty `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}

	if err := yaml.Unmarshal([]byte(files[hexrust.ConfigSpecFile]), &spec); err != nil {
		t.Fatal(err)
	}

	held := spec.Components.Schemas["Spec"]
	if spec.Paths != nil || !slices.Equal(held.Required, []string{"homeDir"}) {
		t.Errorf("the spec has the paths %v and requires %v", spec.Paths, held.Required)
	}

	if endpoint := held.Properties["identity_client_endpoint"]; endpoint.Description != "The identity client endpoint of social" {
		t.Errorf("a key without a description gets %q", endpoint.Description)
	}

	secrets, waiting := []string{}, map[string]string{}

	for name, property := range held.Properties {
		if property.Secret {
			secrets = append(secrets, name)
		}

		if property.RequiredWhen != nil {
			waiting[name] = property.RequiredWhen.Key + " is " + property.RequiredWhen.Equals
		}
	}

	if !slices.Equal(secrets, []string{"ticket_verifier_secret_secret"}) {
		t.Errorf("the secrets are %v", secrets)
	}

	if want := map[string]string{
		"identity_client_endpoint":      "identity_client is identity_client",
		"ticket_verifier_secret_id":     "ticket_verifier is ticket_verifier_secret",
		"ticket_verifier_secret_secret": "ticket_verifier is ticket_verifier_secret",
	}; !reflect.DeepEqual(waiting, want) {
		t.Errorf("the waiting keys are %v, want %v", waiting, want)
	}

	for name, want := range map[string]configProperty{
		"chat_store":       {Default: "chat_sqlite", Env: "SOCIAL_CHAT_STORE", Flag: "chat-store"},
		"chat_sqlite_path": {Default: ":memory:", Env: "SOCIAL_CHAT_SQLITE_PATH", Flag: "chat-sqlite-path"},
		"clock":            {Default: "clock_system", Env: "SOCIAL_CLOCK", Flag: "clock"},
		"driver_lines":     {Default: true, Env: "SOCIAL_DRIVER_LINES", Flag: "driver-lines"},
		"lines_addr":       {Default: "127.0.0.1:0", Env: "SOCIAL_LINES_ADDR", Flag: "lines-addr"},
		"noteDir":          {Default: "{homeDir}/notes", Env: "SOCIAL_NOTE_DIR"},
		"homeDir":          {Env: "HOME"},
		"stateDir":         {Default: "{homeDir}/.local/state/social", Env: "SOCIAL_STATE_DIR"},
	} {
		got := held.Properties[name]
		if got.Default != want.Default || got.Env != want.Env || got.Flag != want.Flag {
			t.Errorf("the key %s is %+v, want %+v", name, got, want)
		}
	}
}

func TestTheRootIncludesTheBuildScriptOfEachCellFromItsNewPlace(t *testing.T) {
	const generator, withScript = "generator: a test\n", "generator: a test\nbuildScript: zz_generated_build.rs\n"

	root := copyOfTheProgram(t)
	change(t, root, "src/driver/lines/zz_generated_cell.yaml", generator, withScript)
	change(t, root, "src/adapter/identity_client/zz_generated_cell.yaml", generator, withScript)

	files, err := generate(t, root, cellsOfTheProgram...)
	if err != nil {
		t.Fatal(err)
	}

	script := files[hexrust.BuildScriptFile]

	for _, want := range []string{
		`include!("src/adapter/identity_client/zz_generated_build.rs");`,
		`include!("src/driver/lines/zz_generated_build.rs");`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("the build script lacks %q\n%s", want, script)
		}
	}

	first, second := strings.Index(script, "build_identity_client("), strings.Index(script, "build_lines(")

	if strings.Count(script, "fn main()") != 1 || first == -1 || first > second {
		t.Errorf("the build script calls the cells in another order\n%s", script)
	}
}

func TestAProgramWithoutALoginAndWithoutAClientHasNoneOfTheirFiles(t *testing.T) {
	root := t.TempDir()
	write := writeUnder(t, root)

	write("Cargo.toml", "[package]\nname = \"plain\"\n\n[dependencies]\nserde = \"1\"\nserde-saphyr = \"3.1\"\n")
	write("controllers.yaml", "types:\n  Word: { text: string }\ncontrollers:\n  Word:\n    methods:\n      say: { input: Word }\n")
	write("wiring.yaml", "binary: plain\ndrivers:\n  lines: { enabled: false }\n")
	write("src/driver/lines/forge-dev.yaml", "name: plain\n")
	write("src/driver/lines/zz_generated_cell.yaml", "version: \"1\"\ncell: lines\ngenerator: a test\nprovides:\n  drivers:\n    - { name: lines, type: LineDriver, module: \"driver::lines\", calls: [Word.say] }\n")

	files, err := generate(t, root, "driver/lines")
	if err != nil {
		t.Fatal(err)
	}

	for _, unwanted := range []string{
		"src/controller/zz_generated_authentication_controller.rs",
		"src/controller/zz_generated_changes.rs",
		"src/controller/zz_generated_port_errors.rs",
		"src/port/zz_generated_ticket_verifier.rs",
		"src/port/zz_generated_token_source.rs",
		"src/types/zz_generated_run.rs",
		"src/types/zz_generated_subject.rs",
		"src/util/mod.rs",
	} {
		if _, given := files[unwanted]; given {
			t.Errorf("the root holds %s", unwanted)
		}
	}

	if strings.Contains(files["src/types/zz_generated_word.rs"], "serde") {
		t.Error("a type that no store holds needs serde")
	}
}

const (
	specFile   = "controllers.yaml"
	wiringFile = "wiring.yaml"
	linesFile  = "src/driver/lines/zz_generated_cell.yaml"
	clientFile = "src/adapter/identity_client/zz_generated_cell.yaml"
)

func TestAMistakeOfTheRootIsRefusedByName(t *testing.T) {
	for name, c := range map[string]struct{ file, old, replacement, want string }{
		"a missing controllers.yaml":          {specFile, "", "", "has no controllers.yaml, the file stands beside Cargo.toml"},
		"a mistake in controllers.yaml":       {specFile, "row: Pass,", "row: Passt,", `store "PassStore": its row Passt is not a type with fields`},
		"a setting that nobody uses":          {specFile, "types:\n", "  spareDir: { type: string, format: directory, description: Spare }\ntypes:\n", `setting "spareDir": no port and no default of another setting uses it`},
		"a port that nobody provides":         {specFile, "      - PassStore\n", "      - PassStore\n      - WorldClient\n", `controller "Friend": port WorldClient is not declared, and no cell of src/adapter provides it`},
		"a type with the name of a file":      {specFile, "  Span: {", "  Run: { a: string }\n  Span: {", "two declarations of controllers.yaml both give the file src/types/zz_generated_run.rs, rename one of them"},
		"a login through a missing client":    {specFile, "client: { port: IdentityClient", "client: { port: WorldClient", `declaring the client adapter of TicketVerifier: port "WorldClient" is provided by no cell, the cells provide IdentityClient`},
		"a login through a missing rpc":       {specFile, "rpc: VerifyTicket", "rpc: VerifyAll", `port "IdentityClient" serves no rpc "VerifyAll", it serves VerifyTicket`},
		"an unknown request field":            {specFile, "request: { token: token }", "request: { ticket: token }", `request field "ticket" is not a field of VerifyTicketRequest, which declares token`},
		"a missing request field":             {specFile, "request: { token: token }, ", "", `request field "token" of VerifyTicketRequest is not mapped, every request field names its source`},
		"an unknown source":                   {specFile, "request: { token: token }", "request: { token: bearer }", `request field "token" maps source "bearer", the sources are token`},
		"a missing field of the subject":      {specFile, ", reply: { id: account_id }", "", `Subject field "id" is not mapped from the reply, every Subject field names a reply field`},
		"an unknown reply field":              {specFile, "reply: { id: account_id }", "reply: { id: account }", `reply field "account" is not a field of VerifyTicketReply, which declares account_id, roles`},
		"an unknown field of the subject":     {specFile, "reply: { id: account_id }", "reply: { id: account_id, name: account_id }", `reply maps Subject field "name", which Subject does not declare, Subject declares id`},
		"a subject from a list":               {specFile, "reply: { id: account_id }", "reply: { id: roles }", `Subject field "id" is a String and its reply field "roles" is a Vec<`},
		"a ticket in a number":                {clientFile, "name: token, number: 1, kind: scalar, scalar: string", "name: token, number: 1, kind: scalar, scalar: uint64", `request field "token" is a u64 and its source "token" is a String`},
		"a default that no adapter has":       {wiringFile, "chat_sqlite", "postgres", `wiring port "ChatStore": the default is "postgres", which no cell provides, the cells provide chat_memory, chat_sqlite`},
		"a port with two adapters":            {wiringFile, "  ChatStore: { default: chat_sqlite }\n", "", `controller "FriendController" consumes port "ChatStore", the cells provide chat_memory, chat_sqlite for it and the wiring names no choice`},
		"a port without a default":            {wiringFile, "{ default: chat_sqlite }", "{}", `port "ChatStore" names no default, a wiring entry exists to pick which adapter main builds`},
		"an unknown key in the wiring":        {wiringFile, "ports:", "portz:", `unknown field "portz"`},
		"an adapter described in the wiring":  {wiringFile, "{ default: chat_sqlite }", "{ default: chat_sqlite, adapters: {} }", `unknown field "adapters"`},
		"a wiring without a binary":           {wiringFile, "binary: social\n", "", "binary is empty, it names the binary main lands in"},
		"a driver that no cell provides":      {wiringFile, "  lines:", "  web: { enabled: true }\n  lines:", `wiring driver "web": no cell manifest provides a driver with that name, the cells provide lines, spare`},
		"a driver that the wiring forgets":    {wiringFile, "  lines: { enabled: true }\n", "", `cell "lines" provides driver "lines" and the wiring never names it`},
		"a cell without a generator":          {"src/adapter/identity_client/forge-dev.yaml", "", "", "src/adapter/identity_client/forge-dev.yaml is missing, a listed cell owns its own generator"},
		"a cell that is not built":            {linesFile, "", "", "src/driver/lines/zz_generated_cell.yaml is missing, build the cell before the root"},
		"a cell with another name":            {linesFile, "cell: lines", "cell: line", `its manifest names the cell "line", set layout.cell to "lines"`},
		"a driver cell with a port":           {linesFile, "provides:\n", "provides:\n  ports: [{ trait: Clock, module: \"port::clock\" }]\n", "it provides a port or an adapter, a client is a cell of its own in src/adapter"},
		"a driver cell with a controller":     {linesFile, "provides:\n", "provides:\n  controllers: [{ trait: A, impl: B, module: c }]\n", "it provides a controller, controllers.yaml declares every controller"},
		"a client cell with a driver":         {clientFile, "provides:\n", "provides:\n  drivers: [{ name: a, type: A, module: a, calls: [Note.read] }]\n", "it provides a driver, a driver is a cell of its own in src/driver"},
		"a driver without a call":             {linesFile, "calls: [Friend.accept, Friend.dropOldRequests, Friend.list, Friend.watch, Note.read]", "requires: [FriendController]", `wiring driver "lines": its manifest names no method under calls`},
		"a call of an unknown controller":     {linesFile, "Friend.accept", "Friends.accept", "controllers.yaml has no controller Friends, the controllers are Friend, Note"},
		"a call of an unknown method":         {linesFile, "Friend.accept", "Friend.agree", "controller Friend has no method agree, the methods are accept, dropOldRequests, list, watch"},
		"a server that changes files":         {linesFile, "Note.read", "Note.read, Note.write", `wiring driver "lines": it calls Note.write, which changes something, and only a command can show the changes and ask`},
		"two adapters with one name":          {clientFile, "- name: identity_client", "- name: chat_sqlite", `"identity_client" and "controllers.yaml" both provide the adapter "chat_sqlite", rename one of them`},
		"two owners of one key":               {clientFile, "- name: identity_client\n      type: IdentityWordClient\n      module: adapter::identity_client\n      implements: IdentityClient\n      config:\n        endpoint:", "- name: driver\n      type: IdentityWordClient\n      module: adapter::identity_client\n      implements: IdentityClient\n      config:\n        lines:", `both spell the config key "driver_lines", rename one so each key has one owner`},
		"a required number of an adapter":     {clientFile, "type: string, required: true", "type: integer, required: true", `config field "endpoint" of adapter "identity_client" in cell "identity_client" is required and of type "integer"`},
		"a secret with a default":             {clientFile, "type: string, required: true", "type: string, secret: true, default: open", `config field "endpoint" of adapter "identity_client" in cell "identity_client" is marked secret and carries a default`},
		"a secret that is not required":       {clientFile, "type: string, required: true", "type: string, secret: true", `config field "endpoint" of adapter "identity_client" in cell "identity_client" is marked secret and is not required`},
		"a port of a cell and of the spec":    {clientFile, "trait: IdentityClient", "trait: ChatStore", "controllers.yaml declares the port ChatStore and the cell identity_client provides the same name, rename one of them"},
		"messages of a client in two modules": {clientFile, "type: Role\n          module: types::identity_messages", "type: Role\n          module: types::role_messages", "one client has one module"},
		"a port of a client in the cell":      {clientFile, "module: port::identity_client", "module: adapter::identity_client::port", "the module of a port starts with port::"},
		"a cell that needs an unknown port":   {clientFile, "ports: []", "ports: [Moon]", `cell "identity_client" requires port "Moon" and no cell manifest declares that port trait`},
		"adapters that need each other":       {clientFile, "implements: IdentityClient\n", "implements: IdentityClient\n      ports: [TicketVerifier]\n", "the adapters of IdentityClient, TicketVerifier consume each other in a cycle"},
		"a token that nobody provides":        {clientFile, "implements: IdentityClient\n      config:\n        endpoint: { type: string, required: true, description: The endpoint the identity client dials }\nrequires:\n  ports: []", "implements: IdentityClient\n      ports: [TokenSource]\nrequires:\n  ports: [TokenSource]", `adapter "identity_client" consumes port "TokenSource" and no cell provides an adapter for it`},
	} {
		t.Run(name, func(t *testing.T) {
			root := copyOfTheProgram(t)

			if c.old == "" {
				if err := os.Remove(filepath.Join(root, c.file)); err != nil {
					t.Fatal(err)
				}
			} else {
				change(t, root, c.file, c.old, c.replacement)
			}

			if _, err := generate(t, root, cellsOfTheProgram...); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("the error is %v, want %s", err, c.want)
			}
		})
	}
}

func TestAWrongListOfCellsIsRefusedByName(t *testing.T) {
	for name, c := range map[string]struct {
		cells []string
		want  string
	}{
		"a cell in the old place":     {[]string{"lines"}, `mounting cell "lines": a cell is a directory of src/driver or src/adapter, such as driver/rest or adapter/identity_client`},
		"a cell in a cell":            {[]string{"driver/lines/deep"}, "a cell is a directory of src/driver or src/adapter"},
		"a name that is no module":    {[]string{"driver/my-lines"}, `"my-lines" is not a name Rust can spell as a module`},
		"a cell that is listed twice": {[]string{"driver/tray", "driver/tray"}, `mounting cell "driver/tray": it is listed twice`},
		"a driver without a mod.rs":   {[]string{"driver/web"}, "src/driver/web/forge-dev.yaml is missing, a listed cell owns its own generator"},
		"a method that nobody calls":  {[]string{"driver/lines", "adapter/identity_client"}, "no driver calls Note.write, remove the method from controllers.yaml or call it in a driver"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := generate(t, copyOfTheProgram(t), c.cells...); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("the error is %v, want %s", err, c.want)
			}
		})
	}
}

func TestTheLayoutHoldsOnlyTheListOfCells(t *testing.T) {
	cells, err := hexrust.CellsFromLayout(map[string]any{"cells": []any{"driver/rest", "adapter/identity_client"}})
	if err != nil || !slices.Equal(cells, []string{"driver/rest", "adapter/identity_client"}) {
		t.Errorf("the cells are %v and the error is %v", cells, err)
	}

	for want, layout := range map[string]map[string]any{
		`reading layout: unknown key "helpers", the only key is cells`:       {"helpers": []any{"presence"}},
		`reading layout: unknown key "ports", the only key is cells`:         {"cells": []any{}, "ports": []any{}},
		"cells is a list of directories below src, such as driver/rest":      {"cells": "rest"},
		"reading cells entry 1: it is a directory below src, such as driver": {"cells": []any{"driver/rest", 7}},
	} {
		if _, err := hexrust.CellsFromLayout(layout); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the error is %v, want %s", err, want)
		}
	}
}

func TestTheRootNeedsAServiceNameAndAWiring(t *testing.T) {
	for want, options := range map[string]hexrust.Options{
		"the service name is required":       {Wiring: []byte("binary: a")},
		"names no wiring file":               {Service: "a"},
		`binary "1a" is not a name Rust can`: {Service: "a", Wiring: []byte("binary: 1a")},
	} {
		if _, err := hexrust.Generate(options); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the error is %v, want %s", err, want)
		}
	}
}
