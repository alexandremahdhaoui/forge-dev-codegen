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

package notecontroller_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"example.org/desk/internal/controller/notecontroller"
	"example.org/desk/internal/mocks/clockadaptermock"
	"example.org/desk/internal/mocks/runadaptermock"
	"example.org/desk/internal/types/desktypes"
	"example.org/desk/internal/types/runtypes"
)

var mail = desktypes.Title{Title: "mail"}

func controllerWith(t *testing.T) (notecontroller.Controller, *runadaptermock.MockNoteReads, *clockadaptermock.MockClock) {
	t.Helper()

	reads, clock := runadaptermock.NewMockNoteReads(t), clockadaptermock.NewMockClock(t)

	return notecontroller.New(notecontroller.ControllerPorts{Reads: reads, Clock: clock}), reads, clock
}

func TestANoteWithoutATextIsRefusedBeforeAnyRead(t *testing.T) {
	controller, _, _ := controllerWith(t)
	changes := runtypes.NewNoteChanges(runtypes.NoteSettings{})

	err := controller.Write(t.Context(), desktypes.Draft{Title: "mail"}, changes)

	require.EqualError(t, err, desktypes.NewNoteIsEmpty("mail").Error())
	assert.Empty(t, changes.List())
}

func TestANewVersionOfANoteNamesTheOldContentThatItReplaces(t *testing.T) {
	controller, reads, clock := controllerWith(t)
	old := &runtypes.FileContent{Mode: 0o644, Content: []byte("old\n")}

	clock.EXPECT().Now(t.Context()).Return("today", nil)
	reads.EXPECT().ReadFileInNoteDir(t.Context(), runtypes.ReadFile{Path: "mail.txt"}).Return(old, nil)

	changes := runtypes.NewNoteChanges(runtypes.NoteSettings{NoteDir: "/notes"})
	require.NoError(t, controller.Write(t.Context(), desktypes.Draft{Title: "mail", Text: "hello", Mood: "calm"}, changes))

	require.Len(t, changes.List(), 1)
	change, isWrite := changes.List()[0].(runtypes.WriteFileChange)
	require.True(t, isWrite)
	assert.Equal(t, old, change.Request.Known)
	assert.Equal(t, "written: today\nmood: calm\nimportance: 0\nremind: 0\npin: \ntags: \nhello\n", string(change.Request.Content))
}

func TestAClockThatFailsStopsTheCommandWithItsReason(t *testing.T) {
	controller, _, clock := controllerWith(t)
	broken := errors.New("the clock is broken")
	clock.EXPECT().Now(t.Context()).Return("", broken)

	err := controller.Write(t.Context(), desktypes.Draft{Title: "mail", Text: "hello"}, runtypes.NewNoteChanges(runtypes.NoteSettings{}))

	require.ErrorIs(t, err, broken)
	assert.ErrorContains(t, err, "dating the note")
}

func TestAnUnknownNoteIsRefusedByEachCommandThatReadsIt(t *testing.T) {
	controller, reads, _ := controllerWith(t)
	reads.EXPECT().ReadFileInNoteDir(t.Context(), runtypes.ReadFile{Path: "mail.txt"}).Return(nil, nil).Times(3)

	changes := runtypes.NewNoteChanges(runtypes.NoteSettings{})
	_, lines := controller.Lines(t.Context(), mail)
	_, show := controller.Show(t.Context(), mail)
	open := controller.Open(t.Context(), mail, changes)

	for _, err := range []error{lines, show, open} {
		assert.EqualError(t, err, desktypes.NewNoteIsUnknown("mail").Error())
	}

	assert.Empty(t, changes.List())
}

func TestEachLineOfANoteHasItsNumber(t *testing.T) {
	controller, reads, _ := controllerWith(t)
	reads.EXPECT().ReadFileInNoteDir(t.Context(), runtypes.ReadFile{Path: "mail.txt"}).Return(&runtypes.FileContent{Content: []byte("a\nb\n")}, nil)

	lines, err := controller.Lines(t.Context(), mail)

	require.NoError(t, err)
	assert.Equal(t, []desktypes.Line{{Line: 1, Text: "a"}, {Line: 2, Text: "b"}}, lines)
}
