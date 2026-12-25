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

package goname_test

import (
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
)

func TestNamesFollowTheFormOfGo(t *testing.T) {
	for _, test := range []struct{ form, got, want string }{
		{"a package", goname.Word("forge-ci"), "forgeci"},
		{"an exported name", goname.Exported("apiToken"), "ApiToken"},
		{"an unexported name", goname.Unexported("MemoStore"), "memoStore"},
		{"an argument", goname.Argument("title"), "givenTitle"},
		{"a file", goname.File("system", "hostName"), "system_host_name.go"},
	} {
		if test.got != test.want {
			t.Errorf("%s is %q and not %q", test.form, test.got, test.want)
		}
	}
}

func TestAWordOfTheLanguageIsNoticed(t *testing.T) {
	for name, want := range map[string]bool{"type": true, "string": true, "nil": true, "len": true, "system": false, "port": false} {
		if got := goname.BelongsToGo(name); got != want {
			t.Errorf("%s: got %t and want %t", name, got, want)
		}
	}
}

func TestAFileNameThatTheCompilerReadsIsNoticed(t *testing.T) {
	for name, want := range map[string]bool{"readWindows": true, "runTest": true, "linux": true, "read": false, "testRun": false} {
		if got := goname.HasMeaningInAFileName(name); got != want {
			t.Errorf("%s: got %t and want %t", name, got, want)
		}
	}
}
