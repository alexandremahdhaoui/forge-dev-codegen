package notecontroller

import (
	"context"

	"example.org/players/internal/types/playerstypes"
)

func (c *controller) Remove(ctx context.Context, subject playerstypes.Subject, input playerstypes.FindNote) error {
	note, err := c.Find(ctx, input)
	if err != nil {
		return err
	}

	if note.Author != subject.Id {
		return playerstypes.NewNoteIsOfAnother()
	}

	return c.noteStore.Delete(ctx, input.Id)
}

func (c *controller) Find(ctx context.Context, input playerstypes.FindNote) (playerstypes.Note, error) {
	note, err := c.noteStore.Get(ctx, input.Id)
	if err != nil {
		return playerstypes.Note{}, err
	}

	if note == nil {
		return playerstypes.Note{}, playerstypes.NewNoteIsUnknown(input.Id)
	}

	return *note, nil
}

func (c *controller) List(ctx context.Context, input playerstypes.ListNotes) ([]playerstypes.Note, error) {
	return c.noteStore.PageByAuthor(ctx, input.Author, input.After, input.Limit)
}

func (c *controller) Refuse(_ context.Context, input playerstypes.Refusal) error {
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

func (c *controller) Watch(ctx context.Context, _ playerstypes.Subject, input playerstypes.WatchNotes) (<-chan playerstypes.NoteEvent, error) {
	return c.noteEventSubscribe.Subscribe(ctx, input.Author)
}

func (c *controller) Write(ctx context.Context, subject playerstypes.Subject, input playerstypes.WriteNote) (playerstypes.Note, error) {
	note := playerstypes.Note{Id: subject.Id + "-" + input.Text, Author: subject.Id, Links: input.Links, Text: input.Text, Pages: 1, Tone: input.Tone}
	if input.Pages != nil {
		note.Pages = *input.Pages
	}

	return note, c.noteStore.Put(ctx, note)
}
