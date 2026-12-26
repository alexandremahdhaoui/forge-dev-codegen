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

package controllers_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
)

const (
	statusOfTheChat = "    httpStatus: 404\n"
	noStatus        = `error "chatIsUnknown": it has no httpStatus, and the server of the program answers with this status. Add a line such as httpStatus: 404`
	noServer        = `error "chatIsUnknown": httpStatus has no effect, because the program has no driver of the kind rest or grpc. Remove the line`
)

func readWithDrivers(t *testing.T, content string, kinds ...string) (controllers.Spec, error) {
	t.Helper()

	root := t.TempDir()
	files := map[string]string{"Cargo.toml": "[package]\n", "controllers.yaml": content}

	for _, kind := range kinds {
		files["src/driver/"+kind+"/forge-dev.yaml"] = "kind: " + kind + "\n"
	}

	for name, text := range files {
		path := filepath.Join(root, name)

		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return controllers.Read(root)
}

func TestAnErrorHasAnHTTPStatusExactlyWhenAServerOfTheProgramAnswersWithIt(t *testing.T) {
	withoutAStatus := strings.Replace(program, statusOfTheChat, "", 1)
	teapot := strings.Replace(program, statusOfTheChat, "    httpStatus: 418\n", 1)

	for name, test := range map[string]struct {
		content string
		kinds   []string
		answers bool
		want    string
	}{
		"a status and a REST server":              {program, []string{"rest"}, true, ""},
		"a status and a gRPC server":              {program, []string{"grpc"}, true, ""},
		"no status and no server":                 {withoutAStatus, nil, false, ""},
		"no status and a command":                 {withoutAStatus, []string{"cli"}, false, ""},
		"no status and a REST server":             {withoutAStatus, []string{"cli", "rest"}, true, noStatus},
		"no status and a gRPC server":             {withoutAStatus, []string{"grpc"}, true, noStatus},
		"a status and only a command":             {program, []string{"cli"}, false, noServer},
		"a status and a UDP server":               {program, []string{"udp"}, false, noServer},
		"any status of an error in a REST server": {teapot, []string{"rest"}, true, ""},
		"a status that gRPC lacks":                {teapot, []string{"rest", "grpc"}, true, `error "chatIsUnknown": httpStatus is 418, and gRPC has no code for this status, a program with a gRPC server takes one of 400, 401, 403, 404, 409, 422, 429, 501, 503`},
	} {
		t.Run(name, func(t *testing.T) {
			spec, err := readWithDrivers(t, test.content, test.kinds...)

			switch {
			case test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)):
				t.Errorf("got  %v\nwant %s", err, test.want)
			case test.want == "" && err != nil:
				t.Error(err)
			case test.want == "" && spec.AnswersErrors != test.answers:
				t.Errorf("the program answers errors: %t, want %t", spec.AnswersErrors, test.answers)
			}
		})
	}
}

func TestNoErrorTakesTheNameOfAnErrorThatTheServerGivesItself(t *testing.T) {
	for own := range controllers.ServerErrors() {
		_, err := readWithDrivers(t, strings.Replace(program, "  chatIsUnknown:\n", "  "+own+":\n", 1), "rest")
		if err == nil || !strings.Contains(err.Error(), "the name is reserved, a server gives the error "+own+" itself") {
			t.Errorf("the error %s gives %v", own, err)
		}
	}
}
