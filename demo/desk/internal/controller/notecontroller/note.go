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

package notecontroller

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"example.org/desk/internal/types/desktypes"
	"example.org/desk/internal/types/runtypes"
)

const mode = 0o644

func fileOf(title string) string { return title + ".txt" }

func (c *controller) Write(ctx context.Context, ports Ports, input desktypes.Draft, changes *runtypes.NoteChanges) error {
	if input.Text == "" {
		return desktypes.NewNoteIsEmpty(input.Title)
	}

	now, err := ports.Clock.Now(ctx)
	if err != nil {
		return fmt.Errorf("dating the note: %w", err)
	}

	known, err := ports.Reads.ReadFileInNoteDir(ctx, runtypes.ReadFile{Path: fileOf(input.Title)})
	if err != nil {
		return fmt.Errorf("reading the old note: %w", err)
	}

	lines := []string{
		"written: " + now,
		"mood: " + string(input.Mood),
		"importance: " + strconv.FormatInt(input.Importance, 10),
		"remind: " + strconv.FormatInt(input.RemindAfter, 10),
		"pin: " + input.Pin,
		"tags: " + strings.Join(input.Tags, " "),
	}
	for _, name := range slices.Sorted(maps.Keys(input.Labels)) {
		lines = append(lines, name+"="+input.Labels[name])
	}

	lines = append(lines, input.Text, "")
	changes.WriteFileInNoteDir(runtypes.WriteFile{
		Path: fileOf(input.Title), Mode: mode, Content: []byte(strings.Join(lines, "\n")), Known: known,
	})

	return nil
}

func (c *controller) Open(ctx context.Context, ports Ports, input desktypes.Title, changes *runtypes.NoteChanges) error {
	if _, err := linesOf(ctx, ports.ReadOnly(), input.Title); err != nil {
		return err
	}

	changes.RunProgramEditorProgram(runtypes.RunProgram{
		Arguments:   []string{"-n", "notes/" + fileOf(input.Title)},
		Environment: []runtypes.Variable{{Name: "DESK_NOTE", Value: input.Title}},
	})

	return nil
}

func (c *controller) Lines(ctx context.Context, ports ReadOnlyPorts, input desktypes.Title) ([]desktypes.Line, error) {
	texts, err := linesOf(ctx, ports, input.Title)
	if err != nil {
		return nil, err
	}

	lines := []desktypes.Line{}
	for i, text := range texts {
		lines = append(lines, desktypes.Line{Line: int64(i + 1), Text: text})
	}

	return lines, nil
}

func (c *controller) Show(ctx context.Context, ports ReadOnlyPorts, input desktypes.Title) (desktypes.Note, error) {
	lines, err := linesOf(ctx, ports, input.Title)
	if err != nil {
		return desktypes.Note{}, err
	}

	facts := map[string]string{}

	for _, line := range lines {
		if name, value, isFact := strings.Cut(line, ": "); isFact {
			facts[name] = value
		}
	}

	importance, err := strconv.ParseInt(facts["importance"], 10, 64)
	if err != nil {
		return desktypes.Note{}, fmt.Errorf("reading the importance of the note: %w", err)
	}

	mood, hint := desktypes.Mood(facts["mood"]), lines[len(lines)-1]

	return desktypes.Note{
		ByMood:     map[string]desktypes.Mood{"now": mood},
		Hint:       &hint,
		Importance: importance,
		Mood:       mood,
		Pin:        facts["pin"],
		Related:    []desktypes.Title{{Title: "other"}},
		Tags:       strings.Fields(facts["tags"]),
		Title:      input.Title,
		WrittenAt:  facts["written"],
	}, nil
}

func linesOf(ctx context.Context, ports ReadOnlyPorts, title string) ([]string, error) {
	file, err := ports.Reads.ReadFileInNoteDir(ctx, runtypes.ReadFile{Path: fileOf(title)})
	if err != nil {
		return nil, fmt.Errorf("reading the note: %w", err)
	}

	if file == nil {
		return nil, desktypes.NewNoteIsUnknown(title)
	}

	lines := []string{}
	for line := range strings.Lines(string(file.Content)) {
		lines = append(lines, strings.TrimSuffix(line, "\n"))
	}

	return lines, nil
}
