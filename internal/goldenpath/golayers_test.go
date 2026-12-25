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

package goldenpath_test

import (
	"os"
	"path"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
)

const (
	desk    = "../../demo/desk"
	parking = "../../demo/parking"
	website = "../../demo/website"

	clockOfTheDesk     = "\"example.org/desk/internal/adapter/clockadapter\""
	controllerOfADesk  = "internal/controller/notecontroller/extra.go"
	controllersPackage = "package notecontroller\n\n"
	driverOfADesk      = "internal/driver/linesdriver/lines.go"
	driversPackage     = "package linesdriver\n\n"
	adapterOfADesk     = "internal/adapter/clockadapter/extra.go"
	adaptersPackage    = "package clockadapter\n\n"
	typesOfADesk       = "internal/types/desktypes/extra.go"
	typesPackage       = "package desktypes\n\n"
	utilOfADesk        = "internal/util/words/words.go"
	utilsPackage       = "package words\n\n"
)

func programOf(t *testing.T, demo string) string {
	t.Helper()

	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(demo)); err != nil {
		t.Fatal(err)
	}

	return root
}

func TestEachGoDemoFollowsTheLayers(t *testing.T) {
	for _, demo := range []string{desk, parking, website} {
		t.Run(path.Base(demo), func(t *testing.T) {
			for _, finding := range check(t, goldenpath.LayoutGo, demo) {
				t.Errorf("[%s] %s: %s", finding.Rule, finding.Path, finding.Message)
			}
		})
	}
}

func TestEachWrongFileOfAGoProgramIsOneFinding(t *testing.T) {
	for name, test := range map[string]struct{ file, code, rule string }{
		"a controller that imports a driver": {
			controllerOfADesk, controllersPackage + "import _ \"example.org/desk/internal/driver/clidriver\"\n", "go-controller-imports-driver",
		},
		"a driver that imports an adapter": {
			driverOfADesk, driversPackage + "import _ " + clockOfTheDesk + "\n", "go-driver-imports-adapter",
		},
		"a driver that imports a driver": {
			driverOfADesk, driversPackage + "import _ \"example.org/desk/internal/driver/clidriver\"\n", "go-driver-imports-driver",
		},
		"an adapter that imports an adapter": {
			adapterOfADesk, adaptersPackage + "import _ \"example.org/desk/internal/adapter/runadapter\"\n", "go-adapter-imports-adapter",
		},
		"an adapter that imports a controller": {
			adapterOfADesk, adaptersPackage + "import _ \"example.org/desk/internal/controller/notecontroller\"\n", "go-adapter-imports-controller",
		},
		"types that import a controller": {
			typesOfADesk, typesPackage + "import _ \"example.org/desk/internal/controller/notecontroller\"\n", "go-types-imports-controller",
		},
		"a util that imports types": {
			utilOfADesk, utilsPackage + "import _ \"example.org/desk/internal/types/desktypes\"\n", "go-util-imports-types",
		},
		"a controller that uses a mock": {
			controllerOfADesk, controllersPackage + "import _ \"example.org/desk/internal/mocks/clockadaptermock\"\n", "go-controller-imports-mocks",
		},
		"a controller that builds an adapter": {
			controllerOfADesk, controllersPackage + "import clock " + clockOfTheDesk + "\n\nvar _, _ = clock.NewSystem(nil, clock.SystemConfig{})\n", "go-controller-builds-adapter",
		},
		"a controller that hides the constructor of an adapter in a variable": {
			controllerOfADesk, controllersPackage + "import clock " + clockOfTheDesk + "\n\nfunc hidden() { build := clock.NewSystem; _ = build }\n", "go-controller-builds-adapter",
		},
		"a driver that builds a controller": {
			driverOfADesk, driversPackage + "import \"example.org/desk/internal/controller/notecontroller\"\n\nvar _ = notecontroller.New(notecontroller.Ports{})\n", "go-driver-builds-controller",
		},
		"a controller that reads a file": {
			controllerOfADesk, controllersPackage + "import \"os\"\n\nvar _, _ = os.ReadFile(\"a\")\n", "go-outside-of-adapter",
		},
		"a controller that reads the clock": {
			controllerOfADesk, controllersPackage + "import \"time\"\n\nvar _ = time.Now()\n", "go-outside-of-adapter",
		},
		"a util that starts a program": {
			utilOfADesk, utilsPackage + "import \"os/exec\"\n\nvar _ = exec.Command(\"a\")\n", "go-outside-of-adapter",
		},
		"a driver that writes a file": {
			driverOfADesk, driversPackage + "import \"os\"\n\nvar _ = os.WriteFile(\"a\", nil, 0)\n", "go-outside-of-adapter",
		},
		"types that call a server": {
			typesOfADesk, typesPackage + "import \"net/http\"\n\nvar _ = http.Get\n", "go-outside-of-adapter",
		},
		"a driver that reads a variable": {
			driverOfADesk, driversPackage + "import \"os\"\n\nvar _ = os.Getenv(\"A\")\n", "go-environment",
		},
		"an adapter that reads the command line": {
			adapterOfADesk, adaptersPackage + "import \"flag\"\n\nvar _ = flag.Args()\n", "go-environment",
		},
		"an import that hides its names": {
			controllerOfADesk, controllersPackage + "import . \"strings\"\n\nvar _ = ToUpper(\"a\")\n", "go-hidden-use",
		},
		"a link to a private function": {
			controllerOfADesk, controllersPackage + "import _ \"unsafe\"\n\n//go:linkname now time.now\nfunc now()\n", "go-hidden-use",
		},
		"an interface in the types": {typesOfADesk, typesPackage + "type Clock interface{ Now() string }\n", "go-interface-in-types"},
		"an adapter that a person wrote": {
			"internal/adapter/diskadapter/disk.go", "package diskadapter\n\ntype disk struct{}\n", "go-hand-written-adapter",
		},
		"an adapter with a public function": {adapterOfADesk, adaptersPackage + "func Reset() {}\n", "go-concrete-function"},
		"an adapter with a public method":   {adapterOfADesk, adaptersPackage + "func (f *fixed) Reset() {}\n", "go-concrete-function"},
		"a main that a person wrote":        {"cmd/desk/extra.go", "package main\n\nfunc init() {}\n", "go-hand-written-main"},
		"a file outside of the layers":      {"internal/helpers/words.go", "package helpers\n", "go-layout"},
		"a package directly in a layer":     {"internal/controller/words.go", "package controller\n", "go-layout"},
		"a package too deep in a layer":     {"internal/util/words/more/more.go", "package more\n", "go-layout"},
		"a package without its ending":      {"internal/types/words/words.go", "package words\n", "go-layout"},
		"a package with another name":       {"internal/types/wordtypes/words.go", "package types\n", "go-layout"},
		"a layer that uses a package outside of the layers": {
			controllerOfADesk, controllersPackage + "import _ \"example.org/desk/pkg/words\"\n", "go-import-outside-layout",
		},
		"the commands in another place": {"internal/driver/cli.yaml", "commands: {}\n", "go-spec-place"},
	} {
		t.Run(name, func(t *testing.T) {
			root := programOf(t, desk)
			goprogramtest.Write(t, root, test.file, test.code)

			findings := check(t, goldenpath.LayoutGo, root)
			if !hasRule(findings, test.rule) {
				t.Fatalf("the rule %s is silent, the findings are %+v", test.rule, findings)
			}

			for _, finding := range findings {
				if finding.Path != test.file || finding.Rule != test.rule {
					t.Errorf("another finding [%s] %s: %s", finding.Rule, finding.Path, finding.Message)
				}
			}
		})
	}
}

func TestATestMayUseEveryLayer(t *testing.T) {
	root := programOf(t, desk)
	goprogramtest.Write(t, root, "internal/controller/notecontroller/extra_test.go",
		"package notecontroller_test\n\nimport (\n\t\"os\"\n\n\tclock "+clockOfTheDesk+"\n)\n\nvar _, _ = clock.NewSystem(nil, clock.SystemConfig{})\nvar _ = os.Args\n")

	if findings := check(t, goldenpath.LayoutGo, root); len(findings) > 0 {
		t.Errorf("a test is no part of the program, and the findings are %+v", findings)
	}
}
