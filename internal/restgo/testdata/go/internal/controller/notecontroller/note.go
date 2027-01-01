package notecontroller

import (
	"context"
	"strings"

	"example.org/players/internal/types/playerstypes"
	"example.org/players/internal/util/eventstream"
)

func (c *controller) Remove(ctx context.Context, ports Ports, subject playerstypes.Subject, input playerstypes.FindNote) error {
	note, err := c.Find(ctx, ports, input)
	if err != nil {
		return err
	}

	if note.Author != subject.Id {
		return playerstypes.NewNoteIsOfAnother()
	}

	return ports.NoteStore.Delete(ctx, input.Id)
}

func (c *controller) Find(ctx context.Context, ports Ports, input playerstypes.FindNote) (playerstypes.Note, error) {
	note, err := ports.NoteStore.Get(ctx, input.Id)
	if err != nil {
		return playerstypes.Note{}, err
	}

	if note == nil {
		return playerstypes.Note{}, playerstypes.NewNoteIsUnknown(input.Id)
	}

	return *note, nil
}

func (c *controller) List(ctx context.Context, ports Ports, input playerstypes.ListNotes) ([]playerstypes.Note, error) {
	return ports.NoteStore.PageByAuthor(ctx, input.Author, input.After, input.Limit)
}

func (c *controller) Refuse(_ context.Context, _ Ports, input playerstypes.Refusal) error {
	if strings.HasPrefix(input.Reason, "crash") {
		panic("the first line\nthe second line: " + input.Reason)
	}

	switch input.Reason {
	case "invalid":
		return playerstypes.NewReasonIsInvalid()
	case "stale":
		return playerstypes.NewReasonIsStale()
	case "many":
		return playerstypes.NewReasonsAreTooMany()
	case "other":
		return playerstypes.NewNoteIsOfAnother()
	default:
		return playerstypes.NewReasonIsMissing()
	}
}

func (c *controller) Watch(ctx context.Context, ports Ports, _ playerstypes.Subject, input playerstypes.WatchNotes) (eventstream.Events[playerstypes.NoteEvent], error) {
	return ports.NoteEventSubscribe.Subscribe(ctx, input.Author)
}

func (c *controller) Write(ctx context.Context, ports Ports, subject playerstypes.Subject, input playerstypes.WriteNote) (playerstypes.Note, error) {
	note := playerstypes.Note{Id: subject.Id + "-" + input.Text, Author: subject.Id, Links: input.Links, Text: input.Text, Pages: 1, Tone: input.Tone}
	if input.Pages != nil {
		note.Pages = *input.Pages
	}

	return note, ports.NoteStore.Put(ctx, note)
}
