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
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/concerns"
)

const goMetricsProgram = `package main

import (
	"fmt"
	"os"
	"runtime"
	"sync"

	"metrics/telemetry"
)

func used() uint64 {
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats.HeapAlloc
}

func main() {
	registry := telemetry.NewRegistry()
	switch os.Args[1] {
	case "text":
		registry.Inc("calls_total", map[string]string{"status": "200", "say": "a\"b\\c\nd"}, 1, "calls")
		for _, seconds := range []float64{0.25, 0.5, 20} {
			registry.Observe("wait_seconds", map[string]string{"operation": "read,all"}, seconds, "waits")
		}
		registry.Observe("plain_seconds", nil, 1, "plain")
	case "memory":
		before := used()
		for range 2000000 {
			registry.Observe("wait_seconds", nil, 1, "waits")
		}
		fmt.Println(int64(used()) - int64(before))
		registry.Observe("wait_seconds", nil, 1, "waits")
		return
	case "parallel":
		var workers sync.WaitGroup
		for range 8 {
			workers.Add(1)
			go func() {
				defer workers.Done()
				for range 5000 {
					registry.Inc("calls_total", nil, 1, "calls")
					registry.Observe("wait_seconds", nil, 20, "waits")
				}
			}()
		}
		workers.Wait()
	}
	fmt.Print(registry.Render())
}
`

const rustMetricsProgram = `mod zz_generated_telemetry;
use zz_generated_telemetry::Registry;

fn used() -> i64 {
    let pages = std::fs::read_to_string("/proc/self/statm").unwrap();
    pages.split(' ').nth(1).unwrap().parse::<i64>().unwrap() * 4096
}

fn main() {
    let mut registry = Registry::new();
    match std::env::args().nth(1).unwrap().as_str() {
        "text" => {
            registry.inc("calls_total", &[("status", "200"), ("say", "a\"b\\c\nd")], 1.0, "calls");
            for seconds in [0.25, 0.5, 20.0] {
                registry.observe("wait_seconds", &[("operation", "read,all")], seconds, "waits");
            }
            registry.observe("plain_seconds", &[], 1.0, "plain");
        }
        "memory" => {
            let before = used();
            for _ in 0..2_000_000 {
                registry.observe("wait_seconds", &[], 1.0, "waits");
            }
            println!("{}", used() - before);
            return;
        }
        _ => {
            let shared = std::sync::Mutex::new(&mut registry);
            std::thread::scope(|workers| {
                for _ in 0..8 {
                    workers.spawn(|| {
                        for _ in 0..5000 {
                            let mut registry = shared.lock().unwrap();
                            registry.inc("calls_total", &[], 1.0, "calls");
                            registry.observe("wait_seconds", &[], 20.0, "waits");
                        }
                    });
                }
            });
        }
    }
    print!("{}", registry.render());
}
`

const pythonMetricsProgram = `import sys
from threading import Thread

from zz_generated_telemetry import Registry


def used():
    with open("/proc/self/statm") as pages:
        return int(pages.read().split()[1]) * 4096


def work():
    for _ in range(5000):
        registry.inc("calls_total", None, 1, "calls")
        registry.observe("wait_seconds", None, 20, "waits")


sys.setswitchinterval(1e-6)
registry = Registry()
if sys.argv[1] == "text":
    registry.inc("calls_total", {"status": "200", "say": 'a"b\\c\nd'}, 1, "calls")
    for seconds in (0.25, 0.5, 20):
        registry.observe("wait_seconds", {"operation": "read,all"}, seconds, "waits")
    registry.observe("plain_seconds", None, 1, "plain")
elif sys.argv[1] == "memory":
    before = used()
    for _ in range(2000000):
        registry.observe("wait_seconds", None, 1, "waits")
    print(used() - before)
    sys.exit()
else:
    workers = [Thread(target=work) for _ in range(8)]
    for worker in workers:
        worker.start()
    for worker in workers:
        worker.join()
print(registry.render(), end="")
`

const typescriptMetricsProgram = `import { Registry } from "./zz_generated.telemetry.ts";

const used = () => {
  (globalThis as { gc?: () => void }).gc!();
  return process.memoryUsage().heapUsed;
};

const registry = new Registry();
if (process.argv[2] === "text") {
  registry.inc("calls_total", { status: "200", say: 'a"b\\c\nd' }, 1, "calls");
  for (const seconds of [0.25, 0.5, 20]) {
    registry.observe("wait_seconds", { operation: "read,all" }, seconds, "waits");
  }
  registry.observe("plain_seconds", undefined, 1, "plain");
} else if (process.argv[2] === "memory") {
  const before = used();
  for (let i = 0; i < 2000000; i += 1) registry.observe("wait_seconds", undefined, 1, "waits");
  console.log(used() - before);
  registry.observe("wait_seconds", undefined, 1, "waits");
  process.exit();
} else {
  const work = async () => {
    for (let i = 0; i < 5000; i += 1) {
      registry.inc("calls_total", undefined, 1, "calls");
      await null;
      registry.observe("wait_seconds", undefined, 20, "waits");
    }
  };
  await Promise.all(Array.from({ length: 8 }, work));
}
process.stdout.write(registry.render());
`

const textOfTheMetrics = `# HELP calls_total calls
# TYPE calls_total counter
calls_total{say="a\"b\\c\nd",status="200"} 1
# HELP plain_seconds plain
# TYPE plain_seconds histogram
plain_seconds_bucket{le="0.005"} 0
plain_seconds_bucket{le="0.01"} 0
plain_seconds_bucket{le="0.025"} 0
plain_seconds_bucket{le="0.05"} 0
plain_seconds_bucket{le="0.1"} 0
plain_seconds_bucket{le="0.25"} 0
plain_seconds_bucket{le="0.5"} 0
plain_seconds_bucket{le="1"} 1
plain_seconds_bucket{le="2.5"} 1
plain_seconds_bucket{le="5"} 1
plain_seconds_bucket{le="10"} 1
plain_seconds_bucket{le="+Inf"} 1
plain_seconds_sum 1
plain_seconds_count 1
# HELP wait_seconds waits
# TYPE wait_seconds histogram
wait_seconds_bucket{operation="read,all",le="0.005"} 0
wait_seconds_bucket{operation="read,all",le="0.01"} 0
wait_seconds_bucket{operation="read,all",le="0.025"} 0
wait_seconds_bucket{operation="read,all",le="0.05"} 0
wait_seconds_bucket{operation="read,all",le="0.1"} 0
wait_seconds_bucket{operation="read,all",le="0.25"} 1
wait_seconds_bucket{operation="read,all",le="0.5"} 2
wait_seconds_bucket{operation="read,all",le="1"} 2
wait_seconds_bucket{operation="read,all",le="2.5"} 2
wait_seconds_bucket{operation="read,all",le="5"} 2
wait_seconds_bucket{operation="read,all",le="10"} 2
wait_seconds_bucket{operation="read,all",le="+Inf"} 3
wait_seconds_sum{operation="read,all"} 20.75
wait_seconds_count{operation="read,all"} 3
`

func TestTheMetricsOfEveryLanguageHaveTheFormOfPrometheusAndAFixedSize(t *testing.T) {
	t.Parallel()

	const mostBytes = 4 << 20

	for language, build := range map[concerns.Language]func(*testing.T, string) []string{
		concerns.LangGo:         buildGoMetrics,
		concerns.LangRust:       buildRustMetrics,
		concerns.LangPython:     buildPythonMetrics,
		concerns.LangTypeScript: buildTypescriptMetrics,
	} {
		t.Run(string(language), func(t *testing.T) {
			t.Parallel()

			command := build(t, t.TempDir())

			if got := run(t, "", append(command, "text")); got != textOfTheMetrics {
				t.Errorf("the metrics are\n%s\nand not\n%s", got, textOfTheMetrics)
			}

			grown, err := strconv.Atoi(strings.TrimSpace(run(t, "", append(command, "memory"))))
			if err != nil || grown > mostBytes {
				t.Errorf("2 million requests keep %d bytes and %v, want at most %d bytes", grown, err, mostBytes)
			}

			parallel := run(t, "", append(command, "parallel"))
			for _, want := range []string{"calls_total 40000\n", "wait_seconds_sum 800000\n", "wait_seconds_count 40000\n"} {
				if !strings.Contains(parallel, want) {
					t.Errorf("parallel requests get lost, want %q in\n%s", want, parallel)
				}
			}
		})
	}
}

func buildGoMetrics(t *testing.T, directory string) []string {
	t.Helper()
	writeTelemetry(t, concerns.LangGo, filepath.Join(directory, "telemetry"))
	write(t, filepath.Join(directory, "go.mod"), "module metrics\n\ngo 1.24\n")
	write(t, filepath.Join(directory, "main.go"), goMetricsProgram)
	program := filepath.Join(directory, "metrics")
	run(t, directory, []string{"go", "build", "-race", "-o", program, "."})

	return []string{program}
}

func buildRustMetrics(t *testing.T, directory string) []string {
	t.Helper()
	writeTelemetry(t, concerns.LangRust, directory)
	write(t, filepath.Join(directory, "main.rs"), rustMetricsProgram)
	program := filepath.Join(directory, "metrics")
	run(t, directory, []string{"rustc", "--edition", "2021", "-O", "-o", program, "main.rs"})

	return []string{program}
}

func buildPythonMetrics(t *testing.T, directory string) []string {
	t.Helper()
	writeTelemetry(t, concerns.LangPython, directory)
	write(t, filepath.Join(directory, "main.py"), pythonMetricsProgram)

	return []string{"python3", filepath.Join(directory, "main.py")}
}

func buildTypescriptMetrics(t *testing.T, directory string) []string {
	t.Helper()
	writeTelemetry(t, concerns.LangTypeScript, directory)
	write(t, filepath.Join(directory, "main.ts"), typescriptMetricsProgram)

	return []string{"node", "--expose-gc", "--no-warnings", "--experimental-transform-types", filepath.Join(directory, "main.ts")}
}

func writeTelemetry(t *testing.T, language concerns.Language, directory string) {
	t.Helper()

	files, err := concerns.EmitTelemetry(language)
	if err != nil {
		t.Fatalf("emitting telemetry for %s: %v", language, err)
	}

	for _, file := range files {
		write(t, filepath.Join(directory, file.Path), file.Content)
	}
}
