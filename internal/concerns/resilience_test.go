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

package concerns_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/concerns"
)

const goBreakerProgram = `package main

import (
	"fmt"
	"os"
	"sync"
	"time"

	"breaker/resilience"
)

func main() {
	breaker := resilience.NewBreaker(resilience.Policy{BreakerFailures: 3, BreakerCooldown: time.Second})
	for _, step := range os.Args[1:] {
		var milliseconds int64
		fmt.Sscanf(step[3:], "%d", &milliseconds)
		now := time.UnixMilli(milliseconds)
		switch step[:3] {
		case "ask":
			fmt.Println(breaker.Allow(now))
		case "all":
			var workers sync.WaitGroup
			for range 8 {
				workers.Add(1)
				go func() {
					defer workers.Done()
					for range 5000 {
						breaker.Allow(now)
						breaker.Record(now, false)
					}
				}()
			}
			workers.Wait()
			fmt.Println(breaker.Failures())
		default:
			breaker.Record(now, step[:3] == "ok_")
		}
	}
}
`

const rustBreakerProgram = `mod zz_generated_resilience;
use zz_generated_resilience::{Breaker, Policy};

fn main() {
    let breaker = Breaker::new(Policy {
        timeout_ms: 1,
        max_attempts: 1,
        backoff_base_ms: 1,
        backoff_max_ms: 1,
        breaker_failures: 3,
        breaker_cooldown_ms: 1000,
    });
    for step in std::env::args().skip(1) {
        let now: i64 = step[3..].parse().unwrap();
        if &step[..3] == "ask" {
            println!("{}", breaker.allow(now));
        } else if &step[..3] == "all" {
            std::thread::scope(|workers| {
                for _ in 0..8 {
                    workers.spawn(|| {
                        for _ in 0..5000 {
                            breaker.allow(now);
                            breaker.record(now, false);
                        }
                    });
                }
            });
            println!("{}", breaker.failures());
        } else {
            breaker.record(now, &step[..3] == "ok_");
        }
    }
}
`

const pythonBreakerProgram = `import sys
from threading import Thread

from zz_generated_resilience import Breaker, Policy

sys.setswitchinterval(1e-6)
breaker = Breaker(Policy(1, 1, 1, 1, 3, 1000))


def fail_often(now):
    for _ in range(5000):
        breaker.allow(now)
        breaker.record(now, False)


for step in sys.argv[1:]:
    now = int(step[3:])
    if step[:3] == "ask":
        print(str(breaker.allow(now)).lower())
    elif step[:3] == "all":
        workers = [Thread(target=fail_often, args=(now,)) for _ in range(8)]
        for worker in workers:
            worker.start()
        for worker in workers:
            worker.join()
        print(breaker.failures)
    else:
        breaker.record(now, step[:3] == "ok_")
`

const typescriptBreakerProgram = `import { Breaker } from "./zz_generated.resilience.ts";

const breaker = new Breaker({
  timeoutMs: 1,
  maxAttempts: 1,
  backoffBaseMs: 1,
  backoffMaxMs: 1,
  breakerFailures: 3,
  breakerCooldownMs: 1000,
});
for (const step of process.argv.slice(2)) {
  const now = Number(step.slice(3));
  if (step.startsWith("ask")) {
    console.log(breaker.allow(now));
  } else if (step.startsWith("all")) {
    const failOften = async () => {
      for (let i = 0; i < 5000; i += 1) {
        breaker.allow(now);
        await null;
        breaker.record(now, false);
      }
    };
    await Promise.all(Array.from({ length: 8 }, failOften));
    console.log(breaker.failures);
  } else {
    breaker.record(now, step.startsWith("ok_"));
  }
}
`

func TestTheBreakerOfEveryLanguageStopsCallsAgainAfterEachPause(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		steps string
		want  string
	}{
		"three failures stop the calls until the pause ends": {
			steps: "no_0 no_0 ask0 no_0 ask0 ask999 ask1000",
			want:  "true false false true",
		},
		"a failure after a pause starts the next pause": {
			steps: "no_0 no_0 no_0 no_1000 ask1000 ask1999 ask2000 no_2000 ask2000 ask2999 ask3000",
			want:  "false false true false false true",
		},
		"a success after a pause asks for three new failures": {
			steps: "no_0 no_0 no_0 ok_1000 no_1001 no_1002 ask1002 no_1003 ask1003 ask2002 ask2003",
			want:  "true false false true",
		},
		"a slow call that fails during the pause does not extend the pause": {
			steps: "no_0 no_0 no_0 no_900 ask999 ask1000 no_1000 no_1900 ask1999 ask2000",
			want:  "false true false true",
		},
		"a success during the pause ends the pause and asks for three new failures": {
			steps: "no_0 no_0 no_0 ok_500 ask500 no_600 no_601 ask601 no_602 ask602 ask1601 ask1602",
			want:  "true true false false true",
		},
		"no failure of a parallel call gets lost": {
			steps: "all0 ask999 ask1000",
			want:  "40000 false true",
		},
	}

	for language, build := range map[concerns.Language]func(*testing.T, string) []string{
		concerns.LangGo:         buildGoBreaker,
		concerns.LangRust:       buildRustBreaker,
		concerns.LangPython:     buildPythonBreaker,
		concerns.LangTypeScript: buildTypescriptBreaker,
	} {
		t.Run(string(language), func(t *testing.T) {
			t.Parallel()

			command := build(t, t.TempDir())
			for name, test := range cases {
				t.Run(name, func(t *testing.T) {
					printed := run(t, "", append(command, strings.Fields(test.steps)...))
					if got := strings.Join(strings.Fields(printed), " "); got != test.want {
						t.Errorf("the steps %s answered\n%s\nand not\n%s", test.steps, got, test.want)
					}
				})
			}
		})
	}
}

const pythonProgramWithACallInsideACall = `from threading import Thread

from zz_generated_resilience import Breaker, Policy

breaker = Breaker(Policy(1, 1, 1, 1, 3, 1000))
for _ in range(3):
    breaker.record(0, False)


class TimeThatStartsAnotherCall(int):
    def __sub__(self, earlier):
        self.other_call = Thread(target=lambda: breaker.failures)
        self.other_call.start()
        self.other_call.join(0.2)
        self.other_call_waits = self.other_call.is_alive()
        return int(self) - earlier


for call in (breaker.allow, lambda now: breaker.record(now, False)):
    now = TimeThatStartsAnotherCall(5)
    call(now)
    now.other_call.join()
    print(now.other_call_waits)
`

func TestACallOfThePythonBreakerWaitsForTheRunningCall(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	writeResilience(t, concerns.LangPython, directory)
	write(t, filepath.Join(directory, "main.py"), pythonProgramWithACallInsideACall)

	printed := run(t, "", []string{"python3", filepath.Join(directory, "main.py")})

	if got := strings.Join(strings.Fields(printed), " "); got != "True True" {
		t.Errorf("the other call waited: %s and not True True", got)
	}
}

func buildGoBreaker(t *testing.T, directory string) []string {
	t.Helper()
	writeResilience(t, concerns.LangGo, filepath.Join(directory, "resilience"))
	write(t, filepath.Join(directory, "go.mod"), "module breaker\n\ngo 1.24\n")
	write(t, filepath.Join(directory, "main.go"), goBreakerProgram)
	program := filepath.Join(directory, "breaker")
	run(t, directory, []string{"go", "build", "-race", "-o", program, "."})

	return []string{program}
}

func buildRustBreaker(t *testing.T, directory string) []string {
	t.Helper()
	writeResilience(t, concerns.LangRust, directory)
	write(t, filepath.Join(directory, "main.rs"), rustBreakerProgram)
	program := filepath.Join(directory, "breaker")
	run(t, directory, []string{"rustc", "--edition", "2021", "-o", program, "main.rs"})

	return []string{program}
}

func buildPythonBreaker(t *testing.T, directory string) []string {
	t.Helper()
	writeResilience(t, concerns.LangPython, directory)
	write(t, filepath.Join(directory, "main.py"), pythonBreakerProgram)

	return []string{"python3", filepath.Join(directory, "main.py")}
}

func buildTypescriptBreaker(t *testing.T, directory string) []string {
	t.Helper()
	writeResilience(t, concerns.LangTypeScript, directory)
	write(t, filepath.Join(directory, "main.ts"), typescriptBreakerProgram)

	return []string{"node", "--no-warnings", "--experimental-transform-types", filepath.Join(directory, "main.ts")}
}

func writeResilience(t *testing.T, language concerns.Language, directory string) {
	t.Helper()

	files, err := concerns.EmitResilience(language)
	if err != nil {
		t.Fatalf("emitting resilience for %s: %v", language, err)
	}

	for _, file := range files {
		write(t, filepath.Join(directory, file.Path), file.Content)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("creating the directory of %s: %v", path, err)
	}

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

func run(t *testing.T, directory string, command []string) string {
	t.Helper()

	started := exec.Command(command[0], command[1:]...)
	started.Dir = directory
	started.Env = append(os.Environ(), "GOWORK=off")

	var refusals strings.Builder
	started.Stderr = &refusals

	printed, err := started.Output()
	if err != nil {
		t.Fatalf("running %s: %v\n%s", strings.Join(command, " "), err, refusals.String())
	}

	return string(printed)
}
