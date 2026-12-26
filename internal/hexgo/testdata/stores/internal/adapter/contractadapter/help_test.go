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

package contractadapter_test

import (
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"
)

func freePath(t *testing.T) string {
	t.Helper()

	return filepath.Join(t.TempDir(), "store.db")
}

func otherProgram(t *testing.T, path string) *sql.DB {
	t.Helper()

	database, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}

	database.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = database.Close() })

	return database
}

func run(t *testing.T, database *sql.DB, statement string, values ...any) {
	t.Helper()

	if _, err := database.Exec(statement, values...); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}

func must[T any](t *testing.T) func(value T, err error) T {
	t.Helper()

	return func(value T, err error) T {
		t.Helper()

		if err != nil {
			t.Fatal(err)
		}

		return value
	}
}

func done(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

func same(t *testing.T, got, want any) {
	t.Helper()

	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func refused(t *testing.T, err error, want string) {
	t.Helper()

	if err == nil || err.Error() != want {
		t.Errorf("got  %v\nwant %s", err, want)
	}
}
