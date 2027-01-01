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

package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"example.org/desk/internal/controller/changescontroller"
	"example.org/desk/internal/driver/clidriver"
	"example.org/desk/internal/types/desktypes"
	"example.org/desk/internal/types/runtypes"
)

const secret = "typed-secret"

type fixed struct {
	name          string
	before, after *runtypes.FileContent
	fromHistory   bool
}

func failed(kept string) error {
	return &changescontroller.Error{Result: "The command stopped before its end", Kept: []string{kept}, Cause: errors.New("the disk is full")}
}

func (f fixed) Warning(context.Context) string {
	return map[string]string{"warning": "a run stopped", secret: "a run with " + secret + " stopped"}[f.name]
}

func (f fixed) Recover(context.Context) (runtypes.RunReport, error) {
	switch f.name {
	case "recovered":
		return runtypes.RunReport{TakenBack: 1, Finished: 2, Kept: []string{"recovered.txt"}}, nil
	case "unrecovered":
		return runtypes.RunReport{}, failed("unrecovered.txt")
	default:
		return runtypes.RunReport{}, nil
	}
}

func (fixed) Release() {}

func (fixed) Ask(context.Context, desktypes.Question) (desktypes.Answer, error) {
	return desktypes.Answer{Text: "shown"}, nil
}

func (f fixed) Check(context.Context, desktypes.Draft) (changescontroller.Checked, error) {
	return f, nil
}

func (f fixed) Show() []runtypes.ShownChange {
	announcement := runtypes.Announcement{Text: "line 14 gets lost: a\tb\x1b[31m"}.Shown()
	change := runtypes.ShownChange{Action: "change", Target: "a.txt", Before: f.before, After: f.after, FromHistory: f.fromHistory}

	switch f.name {
	case "only an announcement":
		return []runtypes.ShownChange{announcement}
	case "announcement":
		return []runtypes.ShownChange{announcement, change}
	case "only the record", "only a failure":
		return nil
	default:
		return []runtypes.ShownChange{change}
	}
}

func (f fixed) Failures() []string {
	switch f.name {
	case "failure", "only a failure", "failed":
		return []string{"cannot fetch\n\x1b[31mthe disk", "cannot push"}
	default:
		return nil
	}
}

func (f fixed) Perform(context.Context) (runtypes.RunReport, error) {
	if f.name == "failed" {
		return runtypes.RunReport{}, failed("failed.txt")
	}

	kept := map[string]string{"kept": "done.txt", "only the record": "record", secret: secret + ".txt"}[f.name]
	if kept == "" {
		return runtypes.RunReport{}, nil
	}

	return runtypes.RunReport{Kept: []string{kept}}, nil
}

func contentOf(words []string, at int) *runtypes.FileContent {
	if at >= len(words) {
		return nil
	}

	content, err := os.ReadFile(words[at])
	if err != nil {
		return nil
	}

	return &runtypes.FileContent{Mode: 0o600, Content: content}
}

func screenOf(name string) *clidriver.Screen {
	switch name {
	case "no secret entry":
		return clidriver.NewScreen(true)
	case secret:
		return clidriver.NewScreen(true, secret)
	default:
		return clidriver.NewScreen(false)
	}
}

func driverOf(f fixed) *clidriver.DriverOfChanges[desktypes.Draft] {
	buildAgain := func() (*clidriver.DriverOfChanges[desktypes.Draft], desktypes.Draft, error) {
		repaired := f
		repaired.name = "repaired"

		return driverOf(repaired), desktypes.Draft{}, nil
	}

	return clidriver.NewDriverOfChanges[desktypes.Draft](f, f, screenOf(f.name), buildAgain)
}

func run(words []string) error {
	ctx := context.Background()
	f := fixed{name: words[1], before: contentOf(words, 2), after: contentOf(words, 3), fromHistory: len(words) > 4 && words[4] == "history"}
	changes := driverOf(f)

	switch words[0] {
	case "show":
		_, err := clidriver.NewAskDriver(f, f, screenOf(f.name)).Run(ctx, desktypes.Question{})

		return err
	case "preview":
		return changes.Preview(ctx, desktypes.Draft{})
	default:
		return changes.Perform(ctx, desktypes.Draft{}, words[0] != "ask")
	}
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
