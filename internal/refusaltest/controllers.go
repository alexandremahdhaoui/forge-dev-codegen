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

package refusaltest

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func CheckControllers[I, O any, E entry](
	t testing.TB, input I, cell, controllers string,
	build func(I) (*O, error), check func(context.Context, I) (*O, error), answerOf func(*O) (refusals []E, reads []string),
) {
	t.Helper()

	file := filepath.Join(cell, controllers)

	document, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("reading the controllers: %v", err)
	}

	planted := "colour: red\n" + string(document)
	if err := os.WriteFile(file, []byte(planted), 0o600); err != nil {
		t.Fatalf("planting the mistake: %v", err)
	}

	CheckInput(t, input, map[string]string{controllers: planted}, build, check, func(output *O) []E {
		refusals, reads := answerOf(output)
		if !slices.Equal(reads, []string{controllers}) {
			t.Errorf("the answer lists %v as read files, want %s", reads, controllers)
		}

		return refusals
	}, controllers+`:1: unknown key "colour", the keys are controllers, errors, login, reconcilers, settings, stores, types`)
}
