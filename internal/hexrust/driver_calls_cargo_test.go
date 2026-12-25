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

package hexrust_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layercheck"
)

const forbiddenInDrivers = `std::fs::rename(p, p)
std::fs::write(p, "")
std::fs::remove_dir_all(p)
std::os::unix::fs::symlink(p, p)
std::path::Path::new(p).canonicalize()
std::path::Path::new(p).is_dir()
std::path::Path::new(p).is_symlink()
std::path::Path::new(p).read_dir()
std::path::Path::new(p).read_link()
tokio::fs::write(p, "")
std::process::Command::new(p)
tokio::process::Command::new(p)
std::time::SystemTime::now()
uuid::Uuid::new_v4()
rand::random::<u64>()`

const allowedInDrivers = `std::net::TcpListener::bind(p)
tokio::net::UdpSocket::bind(p)
std::io::stdin()
std::io::stdout()
std::thread::sleep(std::time::Duration::ZERO)
tokio::time::sleep(std::time::Duration::ZERO)
println!("x")`

func functionThatCalls(name, calls string) string {
	return "pub fn " + name + "(p: &'static str) {\n    let _ = " + strings.ReplaceAll(calls, "\n", ";\n    let _ = ") + ";\n}"
}

func TestADriverChangesNoFileStartsNoProgramAndMakesNoRandomValue(t *testing.T) {
	t.Parallel()

	root := standUpTheLayeredCrate(t)
	file := fileOfLayer[handDriver]

	appendTo(t, root, file, functionThatCalls("listen", allowedInDrivers))
	appendTo(t, root, file, "#[cfg(test)]\nmod tests {\n    #[test]\n    fn a_test_writes_a_file() {\n        let _ = std::fs::write(\"\", \"\");\n    }\n}")

	failures, err := layercheck.Check(context.Background(), root)
	if err != nil || len(failures) != 0 {
		t.Fatalf("a driver that only listens, waits and prints is refused: %v\n%+v", err, failures)
	}

	first, _ := appendTo(t, root, file, functionThatCalls("change", forbiddenInDrivers))

	failures, err = layercheck.Check(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}

	if len(failures) != 1 || failures[0].Run != "the calls that reach outside" {
		t.Fatalf("the check reports %+v", failures)
	}

	for index, call := range strings.Split(forbiddenInDrivers, "\n") {
		if place := fmt.Sprintf("%s:%d:", file, first+1+index); !strings.Contains(failures[0].Output, place) {
			t.Errorf("the check lets a driver call %s", call)
		}
	}

	for _, reason := range []string{"a port of the kind writeFile or writeManagedFile does this", "a port of the kind createUuid does this", "only an adapter does this"} {
		if !strings.Contains(failures[0].Output, reason) {
			t.Errorf("the output names no reason %q\n%s", reason, failures[0].Output)
		}
	}
}
