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
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
)

const website = "../../demo/website"

func TestAnOperatorGetsItsDriverItsMainAndItsConfig(t *testing.T) {
	files, err := goprogramtest.GenerateRoot(t, goprogramtest.Copy(t, website))
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"cmd/website/zz_generated.main.go", "internal/driver/operatordriver/zz_generated.operator.go", "zz_generated_config_spec.yaml"}
	if got := slices.Sorted(maps.Keys(files)); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}

	if content := files["zz_generated_config_spec.yaml"]; !strings.Contains(content, "healthAddr:\n          default: 0.0.0.0:8081\n") || !strings.Contains(content, "x-listen-protocol: TCP") {
		t.Errorf("the config misses the decided setting healthAddr\n%s", content)
	}
}

func TestTheVariablesOfAnOperatorStartWithTheDeclaredPrefix(t *testing.T) {
	for prefix, wiring := range map[string]string{"WEBSITE": "", "SITES": "envPrefix: SITES\n"} {
		root := goprogramtest.Copy(t, website)
		goprogramtest.Change(t, root, "wiring.yaml", "binary: website\n", "binary: website\n"+wiring)

		files, err := goprogramtest.GenerateRoot(t, root)
		if err != nil {
			t.Fatal(err)
		}

		settings, err := configgen.FromOpenAPI([]byte(files[configgen.SpecFile]), "website")
		if err != nil {
			t.Fatal(err)
		}

		names := []string{}
		for _, key := range settings.Config {
			names = append(names, key.Env)
		}

		want := []string{prefix + "_HEALTH_ADDR", prefix + "_LEADER_ELECTION", prefix + "_METRICS_ADDR", prefix + "_NAMESPACE"}
		if !slices.Equal(names, want) {
			t.Errorf("got  %q\nwant %q", names, want)
		}
	}
}

func TestWhatAnOperatorCannotUseIsRefusedByName(t *testing.T) {
	const typeOfNobody = "types:\n  Reading:\n    place: string\nreconcilers:\n"

	for name, test := range map[string]struct{ file, old, new, want string }{
		"a type that nothing uses":     {"controllers.yaml", "reconcilers:\n", typeOfNobody, "types: a reconciler declares no port yet"},
		"a port in the wiring":         {"wiring.yaml", "binary: website\n", "binary: website\nports:\n  Clock:\n    default: clock_system\n", "holds only the keys binary and envPrefix"},
		"a kind without a definition":  {"controllers.yaml", "object: Website", "object: Shop", "config/crd holds no CustomResourceDefinition of the kind Shop"},
		"a missing library":            {"go.mod", "\tsigs.k8s.io/controller-runtime v", "\tsigs.k8s.io/another v", "the operator driver needs the library sigs.k8s.io/controller-runtime"},
		"commands beside a reconciler": {"forge-dev.yaml", "controller/reconcilercontroller", "driver/clidriver", "a program has either commands or reconcilers"},
	} {
		t.Run(name, func(t *testing.T) {
			root := goprogramtest.Copy(t, website)
			goprogramtest.Change(t, root, test.file, test.old, test.new)

			if _, err := goprogramtest.GenerateRoot(t, root); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}

func TestACrashOfAnOperatorOutsideOfAReconciliationEndsWithTheExitCodeOne(t *testing.T) {
	t.Parallel()

	const main = "cmd/website/zz_generated.main.go"

	root, bin := goprogramtest.Copy(t, website), filepath.Join(t.TempDir(), "website")

	for _, cell := range []string{"cmd/website", "internal/types/v1types", "internal/controller/reconcilercontroller"} {
		generated, err := filepath.Glob(filepath.Join(website, cell, "zz_generated.*.go"))
		if err != nil || len(generated) == 0 {
			t.Fatalf("%s holds the generated files %v and the error is %v", cell, generated, err)
		}

		for _, file := range generated {
			place := filepath.Join(cell, filepath.Base(file))
			goprogramtest.Write(t, root, place, goprogramtest.Read(t, website, place))
		}
	}

	files, err := goprogramtest.GenerateRoot(t, root)
	if err != nil {
		t.Fatal(err)
	}

	for file, content := range files {
		goprogramtest.Write(t, root, file, content)
	}

	goprogramtest.Change(t, root, main, "	log := zap.New()\n", "	log := zap.New()\n	if len(config.HealthAddr) > 0 {\n		panic(\"the operator crashes\")\n	}\n")
	goprogramtest.Go(t, root, "build", "-o", bin, "./cmd/website")

	_, stderr, code := play(t, bin, t.TempDir(), "")
	if code != 1 || !strings.HasPrefix(stderr, "panic: the operator crashes\n\ngoroutine ") {
		t.Errorf("a crash ends with %d and prints\n%s\nwant 1, the text of the crash and the stack", code, stderr)
	}
}

func TestAReconcilerWithoutKubernetesHasNoGeneratedDriverYet(t *testing.T) {
	root := goprogramtest.Copy(t, website)
	goprogramtest.Write(t, root, "controllers.yaml", goprogramtest.Read(t, "../../demo/parking", "controllers.yaml"))

	want := "the reconciler Parking belongs to a program without Kubernetes, and no generator writes the driver of such a program yet"
	if _, err := goprogramtest.GenerateRoot(t, root); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("got  %v\nwant %s", err, want)
	}
}
