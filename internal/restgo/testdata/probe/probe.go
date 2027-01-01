package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"example.org/players/internal/adapter/notesclientadapter"
	"example.org/players/internal/adapter/placesclientadapter"
	"example.org/players/internal/types/notesclienttypes"
	"example.org/players/internal/types/placesclienttypes"
	"example.org/players/internal/util/eventstream"
	"example.org/players/internal/util/injection"
	"example.org/players/internal/util/logs"
)

func note(note notesclienttypes.Note) string {
	links := []string{}
	for name, link := range note.Links {
		links = append(links, strconv.Quote(name)+": "+strconv.Quote(link))
	}

	slices.Sort(links)

	return fmt.Sprintf("%s, %s, {%s}, %s, %d, %s", note.Id, note.Author, strings.Join(links, ", "), note.Text, note.Pages, note.Tone)
}

func place(found placesclienttypes.Place) string {
	id, inside := "none", "none"
	if found.Id != nil {
		id = *found.Id
	}

	if found.Inside != nil {
		places := []string{}
		for _, other := range *found.Inside {
			places = append(places, place(other))
		}

		inside = strings.Join(places, ", ")
	}

	return fmt.Sprintf("%s with the id %s inside [%s]", found.Name, id, inside)
}

func shown(kind string, err, cause error) string {
	text := err.Error()
	if cause != nil {
		text = strings.TrimSuffix(text, ": "+cause.Error())
	}

	return fmt.Sprintf("%s: %s, with a cause: %t", kind, text, cause != nil)
}

func print(text string, err error) {
	var (
		ofNotes  *notesclientadapter.NotesClientError
		ofPlaces *placesclientadapter.PlacesClientError
	)

	switch {
	case errors.As(err, &ofNotes):
		text = shown(string(ofNotes.Failure), ofNotes, ofNotes.Cause)
	case errors.As(err, &ofPlaces):
		text = shown(string(ofPlaces.Failure), ofPlaces, ofPlaces.Cause)
	case err != nil:
		text = "an unknown error: " + err.Error()
	}

	fmt.Println(text)
}

func eventsIn[T any](stream eventstream.Events[T], show func(T) string) string {
	seen := []string{}
	longest := time.Minute

	for {
		ctx, end := context.WithTimeout(context.Background(), longest)
		event, err := stream.Next(ctx)
		reset, isReset := errors.AsType[*eventstream.ResetError](err)

		end()

		switch {
		case isReset:
			seen = append(seen, reset.Error())
		case errors.Is(err, eventstream.ErrEnded):
			return strings.Join(seen, ", ") + ", the end"
		case err != nil:
			return strings.Join(seen, ", ") + ", and still open"
		default:
			seen = append(seen, show(event))
			longest = 2 * time.Second
		}
	}
}

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}

	return value
}

func number(text string) int64 { return must(strconv.ParseInt(text, 10, 64)) }

func main() {
	ctx, words := context.Background(), os.Args[1:]
	baseURL, limit, token := words[0], time.Duration(number(words[1]))*time.Millisecond, words[2]

	tokenOf := func(context.Context) (string, error) {
		if reason, isRefused := strings.CutPrefix(token, "!"); isRefused {
			return "", errors.New("reading the current token: " + reason)
		}

		return token, nil
	}
	notes := must(notesclientadapter.NewRest(ctx, notesclientadapter.RestConfig{BaseUrl: baseURL, TimeLimit: limit}, tokenOf))
	places := must(placesclientadapter.NewRest(ctx, placesclientadapter.RestConfig{BaseUrl: baseURL, TimeLimit: limit, MaxConcurrentCalls: new(int64(1))}))

	if wish := must(injection.ReadVariable()); wish != nil {
		injected := injection.New(wish)
		notes, places = notesclientadapter.NewNotesClientInjected(notes, injected), placesclientadapter.NewPlacesClientInjected(places, injected)
	}

	for calls, isLast := words[3:], false; !isLast; {
		end := slices.Index(calls, "then")
		if isLast = end == -1; isLast {
			end = len(calls)
		}

		play(ctx, notes, places, calls[0], calls[1:end])

		calls = calls[min(end+1, len(calls)):]
	}
}

func play(ctx context.Context, notes notesclientadapter.NotesClient, places placesclientadapter.PlacesClient, operation string, input []string) {
	quoted := []string{}
	for _, word := range input {
		quoted = append(quoted, strconv.Quote(word))
	}

	fmt.Println(operation + " [" + strings.Join(quoted, ", ") + "]")

	text := func(at int) string {
		if at < len(input) {
			return input[at]
		}

		return ""
	}
	write := func(text string) notesclienttypes.WriteNoteRequest {
		return notesclienttypes.WriteNoteRequest{Links: map[string]string{"a": "1", "ü b": ""}, Text: text, Tone: "calm"}
	}

	switch operation {
	case "writeNote":
		request := write(text(0))
		if len(input) > 1 {
			request.Pages = new(number(input[1]))
		}

		written, err := notes.WriteNote(ctx, request)
		print(note(written), err)
	case "findNote":
		found, err := notes.FindNote(ctx, notesclienttypes.FindNoteRequest{NoteId: text(0)})
		print(found.NoteId+", "+found.Text, err)
	case "dropNote":
		_, err := notes.DropNote(ctx, notesclienttypes.DropNoteRequest{NoteId: text(0)})
		print("nothing", err)
	case "listNotes":
		request := notesclienttypes.ListNotesRequest{Author: text(0)}
		if len(input) > 1 && input[1] != "none" {
			request.After = &input[1]
		}

		if len(input) > 2 {
			request.Limit = new(number(input[2]))
		}

		page, err := notes.ListNotes(ctx, request)
		listed := []string{}

		for _, listedNote := range page.Notes {
			listed = append(listed, note(listedNote))
		}

		print(strings.Join(listed, "\n"), err)
	case "refuse":
		_, err := notes.Refuse(ctx, notesclienttypes.RefuseRequest{Reason: text(0)})
		print("nothing", err)
	case "watchNotes":
		stream, err := notes.WatchNotes(ctx, notesclienttypes.WatchNotesRequest{Author: text(0)})
		if err != nil {
			print("", err)

			return
		}

		if len(input) > 1 {
			must(notes.WriteNote(ctx, write(input[1])))
		}

		print(eventsIn(stream, func(event notesclienttypes.NoteEvent) string { return event.Id + " " + event.Tone }), nil)
	case "getPlace":
		found, err := places.GetPlace(ctx, placesclienttypes.GetPlaceRequest{Name: text(0)})
		print(place(found), err)
	case "getPlaceBesideAStream":
		stream := must(places.WatchPlaces(ctx, placesclienttypes.WatchPlacesRequest{}))
		found, err := places.GetPlace(ctx, placesclienttypes.GetPlaceRequest{Name: text(0)})
		print(place(found)+", "+eventsIn(stream, place), err)
	case "watchPlaces":
		stream, err := places.WatchPlaces(ctx, placesclienttypes.WatchPlacesRequest{})
		if err != nil {
			print("", err)

			return
		}

		print(eventsIn(stream, place), nil)
	case "log":
		logs.WriteJSON("probe", "0.1.0")
		logs.Errorf(ctx, "%s", strings.Repeat(text(0), int(number(text(1)))))
	default:
		panic("no operation has the name " + operation)
	}
}
