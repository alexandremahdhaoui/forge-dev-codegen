// Copyright 2024 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
package udprust_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/udprust"
)

const (
	program    = "testdata/arena"
	driverCell = "src/driver/udp/forge-dev.yaml"
	clientCell = "src/adapter/arena_client/forge-dev.yaml"
	callsFile  = "controllers.yaml"
	protoFile  = "api/arena.v1.proto"
)

func checkHealthOverHTTP(t *testing.T, binary string) {
	t.Helper()

	var complaints strings.Builder

	address := programtest.FreeAddress(t)
	server := exec.Command(binary)
	server.Env = []string{
		"HOME=" + t.TempDir(),
		"ARENA_HEALTH_ADDR=" + address,
		"ARENA_OBSERVABILITY_DIRECTORY_PATH=" + t.TempDir(),
		"ARENA_ENTRY_VERIFIER_SECRET_GREETING=welcome",
		"ARENA_ENTRY_VERIFIER_SECRET_SECRET=only-for-this-test",
	}
	server.Stderr = &complaints

	if err := server.Start(); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"/healthz", "/readyz"} {
		programtest.AwaitHealth(t, address, path, programtest.HealthyAnswer)
	}

	_ = server.Process.Kill()
	_ = server.Wait()

	if t.Failed() {
		t.Fatalf("the program prints %q", complaints.String())
	}
}

func TestTheProgramSpeaksUDPAsItsProtoDocumentSays(t *testing.T) {
	root := programtest.Copy(t, program)
	programtest.Build(t, root)
	target := t.TempDir()

	programtest.MustCargo(t, root, target, "clippy", "--all-targets", "--", "-D", "warnings")
	programtest.MustCargo(t, root, target, "test")

	const line = "calling Hello: no answer came within the timeLimit of 50ms\n"
	if printed := programtest.MustCargo(t, root, target, "test", "--test", "arena", "a_client_that_gets_no_answer", "--", "--nocapture"); strings.Count(printed, line) != 1 {
		t.Errorf("the client does not print exactly one line %q\n%s", line, printed)
	}

	const slow = "calling Hello: no answer came within the timeLimit of 2s"

	printed := programtest.MustCargo(t, root, target, "test", "--test", "arena", "a_call_above_the_limit", "--", "--nocapture")
	if waiting := programtest.WaitingTimes(printed, slow, 2); strings.Count(printed, slow+"\n") != 2 || len(waiting) != 1 || waiting[0] <= 0 || waiting[0] > 2*time.Second {
		t.Errorf("the client prints not two lines %q and one line with a waiting time of at most 2s\n%s", slow, printed)
	}

	const tooLong = ": a datagram is longer than the limit of 508 bytes\n"
	if printed := programtest.MustCargo(t, root, target, "test", "--test", "arena", "a_datagram_that_breaks_the_frame", "--", "--nocapture"); strings.Count(printed, tooLong) != 1 {
		t.Errorf("the server does not print exactly one line %q\n%s", tooLong, printed)
	}

	const behind = " events behind and continues with the next event\n"
	if printed := programtest.MustCargo(t, root, target, "test", "--test", "arena", "a_session_that_is_too_far_behind", "--", "--nocapture"); strings.Count(printed, behind) != 1 {
		t.Errorf("the server does not print exactly one line %q\n%s", behind, printed)
	}

	programtest.CheckLayers(t, root)
	checkHealthOverHTTP(t, filepath.Join(target, "debug", "arena"))
	checkTheMeasurements(t, root, filepath.Join(target, "debug", "arena"))

	const (
		driver = "src/driver/udp/mod.rs"
		client = "src/adapter/arena_client/mod.rs"

		streams  = "peer.streams = JoinSet::new();"
		kept     = "std::mem::forget(std::mem::replace(&mut peer.streams, JoinSet::new()));"
		followed = "peer.address = address;\n\n        true"
	)

	for name, wrong := range map[string]struct{ test, old, replacement string }{
		"a_goodbye_ends_the_session_once":                                                {"zz_generated_vectors", "if self.sessions.close(&frame.session_id) {", "if self.sessions.close(&frame.session_id) || true {"},
		"sixty_four_silent_sessions_end_and_a_new_player_enters":                         {"sessions", "ended.push(*session_id);", "if ended.is_empty() { ended.push(*session_id); }"},
		"the_end_of_a_silent_session_goes_to_stderr":                                     {"sessions", "peer.logged.silence = Some(max_idle_ms);", "let _ = max_idle_ms;"},
		"a_client_without_heartbeats_keeps_its_session_with_any_valid_datagram":          {"sessions", "peer.silent_ticks = 0;\n        }", "let _ = peer;\n        }"},
		"a_stranger_neither_closes_nor_extends_a_session":                                {"sessions", followed, "peer.silent_ticks = 0;\n        " + followed},
		"a_client_that_starts_again_with_its_session_id_gets_only_the_new_events":        {"sessions", streams, kept},
		"a_client_that_repeats_its_hello_keeps_one_stream":                               {"sessions", streams, kept},
		"sessions_that_end_at_once_leave_no_stream_behind":                               {"sessions", "self.peers().remove(session_id).is_some()", "self.peers().remove(session_id).map(std::mem::forget).is_some()"},
		"the_events_of_a_session_open_with_the_trace_of_its_hello":                       {"sessions", "with_ids(Some(ids), async { self.send_events(&socket, frame.session_id) }).await;", "self.send_events(&socket, frame.session_id);"},
		"the_streams_end_with_the_server":                                                {"sessions", "peers: Arc::downgrade(&self.sessions.peers)", "peers: { std::mem::forget(self.sessions.peers.clone()); Arc::downgrade(&self.sessions.peers) }"},
		"a_server_sends_events_without_a_new_thread":                                     {"sessions", "peer.streams.spawn(events);", "peer.streams.spawn(async {});\n            std::thread::spawn(move || drop(events));"},
		"a_session_survives_two_lost_heartbeats_and_ends_after_three":                    {"sessions", " + TICKS_FOR_THE_NETWORK", " + 0 * TICKS_FOR_THE_NETWORK"},
		"a_busy_client_sends_no_heartbeat":                                               {"sessions", "sent.send_replace(());", "let _ = sent;"},
		"a_client_follows_the_idle_time_in_its_configuration":                            {"sessions", "max_idle / HEARTBEATS_IN_THE_IDLE_TIME", "max_idle.max(Duration::from_secs(60)) / HEARTBEATS_IN_THE_IDLE_TIME"},
		"the_heartbeat_ends_with_the_session_and_with_the_client":                        {"sessions", "*self.heartbeat() = None;", ""},
		"a_measure_comes_back":                                                           {"zz_generated_vectors", "flag: message.flag", "flag: !message.flag"},
		"a_move_gives_the_session_id_to_the_controller":                                  {"zz_generated_vectors", "sender: frame.session_id.to_vec()", "sender: vec![]"},
		"a_measure_of_an_unknown_session_is_dropped":                                     {"zz_generated_vectors", "if !opens && !self.sessions.follow", "if false && !self.sessions.follow"},
		"a_count_reaches_its_session":                                                    {"zz_generated_vectors", "wire::COUNT_HASH, events", "wire::HELLO_HASH, events"},
		"a_wrong_secret_opens_no_session":                                                {"zz_generated_vectors", "told.drop_from(peer, cause);", "let _ = cause;\n                    send(&socket, &wire::datagram_of(&frame.session_id, frame.hash, &wire::Welcome::default()).unwrap(), peer).await;"},
		"an_event_reaches_only_its_session_at_the_latest_address_of_the_session":         {"arena", followed, "let _ = (peer, address);\n\n        true"},
		"a_second_hello_ends_the_events_of_the_first_one":                                {"arena", streams, kept},
		"a_session_that_is_too_far_behind_continues_with_a_new_event":                    {"arena", "                    continue;\n", "                    return;\n"},
		"each_session_sends_at_most_one_event_after_the_next_hello":                      {"arena", "            tokio::task::yield_now().await;\n", ""},
		"a_full_driver_refuses_a_new_session_and_still_accepts_a_known_one":              {"arena", " || peers.contains_key(session_id)", " || !peers.contains_key(session_id)"},
		"a_controller_reads_the_session_id_and_a_method_without_an_answer_sends_nothing": {"arena", "Ok(None) => {}", "Ok(None) => send(&socket, datagram, peer).await"},
		"a_call_above_the_limit_sends_nothing_and_its_waiting_time_counts":               {"arena", "Semaphore::new(calls as usize)", "Semaphore::new(calls as usize + 1)"},
		"a_place_is_free_again_after_each_call":                                          {"arena", "Ok(place) => place.ok(),", "Ok(place) => place.ok().map(tokio::sync::SemaphorePermit::forget),"},
		"a_method_that_waits_does_not_stop_the_other_work_of_the_program":                {"arena", "_ => tokio::task::block_in_place(method),", "_ => method(),"},
		"a_datagram_that_breaks_the_frame_gets_no_answer":                                {"arena", "frame.version != wire::SCHEMA_VERSION", "frame.version == 0"},
	} {
		file := driver
		if !strings.Contains(programtest.Read(t, root, driver), wrong.old) {
			file = client
		}

		right := programtest.Read(t, root, file)
		programtest.Change(t, root, file, wrong.old, wrong.replacement)

		out, err := programtest.Cargo(t, root, target, "test", "--test", wrong.test, "--", "--exact", name)
		if err == nil || !strings.Contains(out, name+" ... FAILED") {
			t.Errorf("the test %s accepts a wrong driver: %v\n%s", name, err, out)
		}

		programtest.Write(t, root, file, right)
	}

	const pause = "receiving no datagram for 50ms: the socket broke\n"

	programtest.Change(t, root, driver, "let (length, peer) = match received {", `let (length, peer) = match received.and(Err(std::io::Error::other("the socket broke"))) {`)

	if out, _ := programtest.Cargo(t, root, target, "test", "--test", "arena", "a_datagram_that_breaks_the_frame", "--", "--nocapture"); !strings.Contains(out, pause) {
		t.Errorf("a server whose socket breaks does not print %q\n%s", pause, out)
	}
}

const answerOnly = `errors:
  secretIsWrong:
    message: the secret is wrong
types:
  Entry:
    secret: string
  Guest:
    greeting: string
  Welcome:
    greeting: string
controllers:
  Session:
    ports:
      - kind: verifyToken
        name: EntryVerifier
        adapters:
          - secret
        spec:
          subject: Guest
    methods:
      open:
        input: Entry
        answer: Welcome
`

func TestADriverWithoutSessionsAndAClientOfOneRpcCompile(t *testing.T) {
	root := programtest.Copy(t, program)

	for _, file := range []string{"tests", "src/controller/game_controller.rs"} {
		if err := os.RemoveAll(root + "/" + file); err != nil {
			t.Fatal(err)
		}
	}

	programtest.Change(t, root, "src/controller/session_controller.rs", "String::from_utf8_lossy(&input.session_id)", "input.secret")
	programtest.Write(t, root, callsFile, answerOnly)
	programtest.Write(t, root, protoFile, `syntax = "proto3";
package sample.arena.v2;
service Arena { rpc Hello(Hello) returns (Welcome); }
message Hello { string secret = 1; }
message Welcome { string greeting = 1; }
`)
	programtest.Write(t, root, driverCell, udpCell+`
layout:
  calls:
    Hello:
      method: Session.open
`)
	programtest.Write(t, root, clientCell, udpCell+"\n")

	built := programtest.Build(t, root)
	if driver := built["src/driver/udp/mod.rs"]; strings.Contains(driver, "ession_id: SessionId") || strings.Contains(built["src/driver/udp/zz_generated_cell.yaml"], "max_sessions") {
		t.Errorf("a driver without the key hello knows sessions\n%s", driver)
	}

	target := t.TempDir()
	programtest.MustCargo(t, root, target, "clippy", "--all-targets", "--", "-D", "warnings")

	const hello = `
layout:
  hello: Hello
`

	programtest.Write(t, root, driverCell, udpCell+hello+"  calls:\n    Hello:\n      method: Session.open\n")
	programtest.Write(t, root, clientCell, udpCell+hello)
	programtest.Build(t, root)
	programtest.MustCargo(t, root, target, "clippy", "--all-targets", "--", "-D", "warnings")
}

const udpCell = `name: arena
kind: udp
proto:
  specPath: ../../../api/arena.v1.proto`

func TestWhatADatagramCannotDoIsRefusedByName(t *testing.T) {
	const (
		move    = "    Move:\n      method: Game.move\n"
		sender  = "      request:\n        sender: sessionId\n"
		hello   = "  hello: Hello\n"
		goodbye = "  goodbye: Goodbye\n"
		methods = "    methods:\n      count:\n        input: Listener\n        stream: Count\n      end:\n        input: Listener\n      leave:"
	)

	for what, tc := range map[string]struct{ cell, file, old, replacement, want string }{
		"an rpc without an entry":                  {"driver/udp", driverCell, move + sender, "", "the rpc Move has no entry in calls"},
		"an entry without an rpc":                  {"driver/udp", driverCell, "    Leave:\n", "    leave:\n", "calls names leave, the rpcs are"},
		"a field that no message fills":            {"driver/udp", driverCell, sender, "", "Step.sender gets no value"},
		"a hello that names no rpc":                {"driver/udp", driverCell, hello, "  hello: Enter\n", "layout.hello names Enter, the rpcs are Count, Goodbye, Hello, Leave, Measure, Move"},
		"a goodbye that names no rpc":              {"driver/udp", driverCell, goodbye, "  goodbye: Exit\n", "layout.goodbye names Exit, the rpcs are Count, Goodbye, Hello, Leave, Measure, Move"},
		"a goodbye without a name":                 {"driver/udp", driverCell, goodbye, "  goodbye: \"\"\n", "goodbye is the name of the rpc that closes a session"},
		"a goodbye without a hello":                {"driver/udp", driverCell, hello, "", "layout.goodbye names Goodbye, and no session opens without layout.hello"},
		"a goodbye that is the hello":              {"driver/udp", driverCell, goodbye, "  goodbye: Hello\n", "layout.hello and layout.goodbye both name Hello"},
		"a goodbye with a field":                   {"driver/udp", driverCell, goodbye, "  goodbye: Move\n", "layout.goodbye names Move, and its messages hold fields, a silent session ends without a message, so let the rpc take and return a message without a field"},
		"a goodbye that gives a stream":            {"driver/udp", callsFile, "      end:\n", "      end:\n        stream: Count\n", "the method gives a stream, and the rpc in layout.goodbye ends every stream"},
		"a goodbye without the session id":         {"driver/udp", driverCell, "      method: Game.end\n", "      method: Game.leave\n", "the input of the method has no field sessionId, so the controller does not learn which session ended"},
		"an rpc with the hash of the heartbeat":    {"driver/udp", protoFile, "rpc Leave(", "rpc " + twinOf("Heartbeat") + "(", "has the function hash of the heartbeat, rename the rpc"},
		"an rpc with the name of the heartbeat":    {"driver/udp", protoFile, "rpc Leave(", "rpc Heartbeat(", "the rpc Heartbeat has the function hash of the heartbeat, rename the rpc"},
		"a hello of a client that names no rpc":    {"adapter/arena_client", clientCell, hello, "  hello: Enter\n", "layout.hello names Enter, the rpcs are"},
		"a hello without a name":                   {"driver/udp", driverCell, hello, "  hello: \"\"\n", "hello is the name of the rpc that opens a session"},
		"events without a session":                 {"driver/udp", driverCell, hello + goodbye, "", "rpc Count calls Game.count: the method gives a stream, and only an open session receives events, name the rpc that opens a session in layout.hello"},
		"a hello that gives a stream":              {"driver/udp", driverCell, hello, "  hello: Count\n", "the rpc in layout.hello answers one message"},
		"an event with an answer":                  {"driver/udp", protoFile, "rpc Count(Count) returns (Nothing)", "rpc Count(Count) returns (Welcome)", "the server sends Count, and nobody answers with Welcome"},
		"a method that changes something":          {"driver/udp", callsFile, methods + " {}", "    ports:\n      - kind: writeFile\n        spec:\n          directory: homeDir\n" + methods + "\n        changes: true", "only a command can show the changes"},
		"a method that needs a subject":            {"driver/udp", callsFile, "leave: {}", "leave:\n        subject: true", "a datagram carries no ticket"},
		"a reply without an answer":                {"driver/udp", callsFile, "        answer: Measures\n", "", "the rpc answers Measures, and the method has no answer"},
		"a key of the old layout":                  {"driver/udp", driverCell, hello, hello + "  push:\n    - Count\n", `unknown key "push"`},
		"a list in a message":                      {"driver/udp", protoFile, "  string secret = 1;", "  repeated string secret = 1;", `field "secret" of message "Hello" is repeated`},
		"a second session id":                      {"driver/udp", protoFile, "  string secret = 1;", "  string session_id = 1;", `field "session_id" of message "Hello" repeats the session id`},
		"a package without a version":              {"driver/udp", protoFile, "sample.arena.v1", "sample.arena", `the package "sample.arena" has no version`},
		"two rpcs with one hash":                   {"driver/udp", protoFile, "  rpc Leave(Nothing) returns (Nothing);", "  rpc " + twinOf("Hello") + "(Nothing) returns (Nothing);", "both have the function hash"},
		"calls of a client":                        {"adapter/arena_client", clientCell, hello, hello + "  calls: {}\n", "a client calls no controller"},
		"a client without the crate of its wire":   {"adapter/arena_client", "Cargo.toml", "\nprost = ", "\nother-prost = ", "Cargo.toml names no prost under [dependencies]"},
		"a driver without the crate of its socket": {"driver/udp", "Cargo.toml", "\ntokio = ", "\nother-tokio = ", "Cargo.toml names no tokio under [dependencies]"},
	} {
		t.Run(what, func(t *testing.T) {
			root := programtest.Copy(t, program)

			if strings.Contains(tc.replacement, "subject: true") {
				programtest.Change(t, root, callsFile, "errors:\n", "login:\n  adapters:\n    - secret\nerrors:\n")
			}

			programtest.Change(t, root, tc.file, tc.old, tc.replacement)

			_, err := programtest.GenerateCell(t, root, tc.cell)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("wanted a refusal that holds %q, got %v", tc.want, err)
			}

			t.Log(err)
		})
	}
}

func twinOf(rpc string) string {
	const service = "sample.arena.v1.Arena/"

	for name := "Twin"; ; name += "a" {
		if udprust.FunctionHash(service+name) == udprust.FunctionHash(service+rpc) {
			return name
		}
	}
}

func TestTheHashOfAnRpcIsTheFoldedFNVOfItsFullName(t *testing.T) {
	for method, want := range map[string]uint8{"": 0x81 ^ 0x1c ^ 0x9d ^ 0xc5, "a": 0xe4 ^ 0x0c ^ 0x29 ^ 0x2c, "foobar": 0xbf ^ 0x9c ^ 0xf9 ^ 0x68} {
		if got := udprust.FunctionHash(method); got != want {
			t.Errorf("the hash of %q is %d, want %d", method, got, want)
		}
	}
}

func TestOnlyAClientThatWaitsForAnAnswerHasLimits(t *testing.T) {
	root := programtest.Copy(t, program)

	for _, waits := range []bool{true, false} {
		if !waits {
			programtest.Change(t, root, protoFile, "returns (Welcome)", "returns (Nothing)")
			programtest.Change(t, root, protoFile, "returns (Measures)", "returns (Nothing)")
		}

		files, err := programtest.GenerateCell(t, root, "adapter/arena_client")
		if err != nil {
			t.Fatal(err)
		}

		manifest := files["src/adapter/arena_client/zz_generated_cell.yaml"]
		for _, held := range []string{"wiring: timeLimit", "time_limit:", "wiring: maxConcurrentCalls", "max_concurrent_calls:", "operations:"} {
			if strings.Contains(manifest, held) != waits {
				t.Errorf("a client that waits for an answer: %t, and its manifest holds %q: %t\n%s", waits, held, !waits, manifest)
			}
		}
	}
}

func TestTheManifestsNameTheCallsOfTheDriverAndTheRpcsOfTheClient(t *testing.T) {
	root := programtest.Copy(t, program)

	for cell, wanted := range map[string][]string{
		"driver/udp":           {"protocol: UDP", "- Game.count", "- Session.open", "type: UdpDriver", "module: driver::udp", "max_sessions:", "max_idle_ms:\n        default: 60000"},
		"adapter/arena_client": {"trait: ArenaClient", "module: port::arena_client", "type: ArenaUdpClient", "operations:\n    - name: Hello\n    - name: Measure\n    type:", "name: Move", "type: Place", "module: types::arena_messages", "session_id:", "max_idle_ms:\n        default: 60000"},
	} {
		files, err := programtest.GenerateCell(t, root, cell)
		if err != nil {
			t.Fatal(err)
		}

		manifest := files["src/"+cell+"/zz_generated_cell.yaml"]

		for _, want := range wanted {
			if !strings.Contains(manifest, want) {
				t.Errorf("the manifest of %s lacks %q\n%s", cell, want, manifest)
			}
		}

		for _, old := range []string{"controllers:", "\n      requires:"} {
			if strings.Contains(manifest, old) {
				t.Errorf("the manifest of %s still holds %q\n%s", cell, old, manifest)
			}
		}
	}
}
