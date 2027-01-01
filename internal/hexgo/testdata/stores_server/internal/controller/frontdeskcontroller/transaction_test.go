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

package frontdeskcontroller_test

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"example.org/stores/internal/adapter/staysubscribeadapter"
	"example.org/stores/internal/adapter/storeadapter"
	"example.org/stores/internal/controller/frontdeskcontroller"
	"example.org/stores/internal/types/storestypes"
	"example.org/stores/internal/util/eventstream"
)

const undone = "sqlite undid the whole transaction after an earlier error"

type hotel struct {
	frontDesk frontdeskcontroller.Controller
	guests    storeadapter.TransactionalGuestStore
	stays     storeadapter.TransactionalStayStore
	feed      staysubscribeadapter.StaySubscribe
}

func must[T any](t *testing.T) func(value T, err error) T {
	t.Helper()

	return func(value T, err error) T {
		t.Helper()
		done(t, err)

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

func fails(t *testing.T, err error, want string) {
	t.Helper()

	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("got  %v\nwant %s", err, want)
	}
}

func freePath(t *testing.T) string {
	t.Helper()

	return filepath.Join(t.TempDir(), "hotel.db")
}

type feedWithPauses struct {
	staysubscribeadapter.StaySubscribe
}

func (f feedWithPauses) Publish(ctx context.Context, key string, event storestypes.Stay) error {
	if rand.N(50) == 0 {
		time.Sleep(40 * time.Millisecond)
	}

	return f.StaySubscribe.Publish(ctx, key, event)
}

func newFeed(t *testing.T) staysubscribeadapter.StaySubscribe {
	t.Helper()

	return feedWithPauses{must[staysubscribeadapter.StaySubscribe](t)(staysubscribeadapter.NewMemory(t.Context(), staysubscribeadapter.MemoryConfig{KeptEvents: "8MB"}))}
}

func hotelWith(guests storeadapter.TransactionalGuestStore, stays storeadapter.TransactionalStayStore, feed staysubscribeadapter.StaySubscribe) hotel {
	ports := frontdeskcontroller.ControllerPorts{GuestStore: guests, StayStore: stays, StaySubscribe: feed}

	return hotel{frontDesk: frontdeskcontroller.New(ports), guests: guests, stays: stays, feed: feed}
}

func guestsAt(t *testing.T, path string, databases *storeadapter.SqliteDatabases) storeadapter.TransactionalGuestStore {
	t.Helper()

	return must[storeadapter.TransactionalGuestStore](t)(storeadapter.NewGuestStoreSqlite(t.Context(), storeadapter.GuestStoreSqliteConfig{Path: path}, databases))
}

func hotelInSqlite(t *testing.T, path string) hotel {
	t.Helper()

	databases, feed := storeadapter.NewSqliteDatabases(), newFeed(t)
	stays := must[storeadapter.TransactionalStayStore](t)(storeadapter.NewStayStoreSqlite(t.Context(), storeadapter.StayStoreSqliteConfig{Path: path}, databases, feed.Publish))

	return hotelWith(guestsAt(t, path, databases), stays, feed)
}

func guestsInMemory(t *testing.T, database *storeadapter.MemoryDatabase) storeadapter.TransactionalGuestStore {
	t.Helper()

	return must[storeadapter.TransactionalGuestStore](t)(storeadapter.NewGuestStoreMemory(t.Context(), storeadapter.GuestStoreMemoryConfig{Capacity: 1000}, database))
}

func hotelInMemory(t *testing.T) hotel {
	t.Helper()

	database, feed := storeadapter.NewMemoryDatabase(), newFeed(t)
	stays := must[storeadapter.TransactionalStayStore](t)(storeadapter.NewStayStoreMemory(t.Context(), storeadapter.StayStoreMemoryConfig{Capacity: 1000}, database, feed.Publish))

	return hotelWith(guestsInMemory(t, database), stays, feed)
}

func inBothHotels(t *testing.T, play func(t *testing.T, hotel hotel)) {
	t.Helper()

	t.Run("sqlite", func(t *testing.T) { play(t, hotelInSqlite(t, freePath(t))) })
	t.Run("memory", func(t *testing.T) { play(t, hotelInMemory(t)) })
}

func booking(guest, room string) storestypes.Booking {
	return storestypes.Booking{GuestId: guest, GuestName: "guest " + guest, Room: room, StayId: guest + " in " + room}
}

func staysIn(t *testing.T, hotel hotel, room string) []storestypes.Stay {
	t.Helper()

	return must[[]storestypes.Stay](t)(hotel.stays.PageByRoom(t.Context(), room, nil, nil))
}

func noEvent(t *testing.T, events eventstream.Events[storestypes.Stay]) {
	t.Helper()

	ctx, end := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer end()

	if event, err := events.Next(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("an event arrives: %+v and the error %v", event, err)
	}
}

func inTransaction(work func(transaction *storeadapter.Transaction) error) error {
	_, err := storeadapter.InTransaction(storeadapter.Origin{}, func(transaction *storeadapter.Transaction) (struct{}, error) {
		return struct{}{}, work(transaction)
	})

	return err
}

func TestAnErrorAfterTwoWritesLeavesBothStoresUnchangedAndSendsNoEvent(t *testing.T) {
	inBothHotels(t, func(t *testing.T, hotel hotel) {
		ada := must[storestypes.Stay](t)(hotel.frontDesk.Book(t.Context(), booking("ada", "101")))
		events := must[eventstream.Events[storestypes.Stay]](t)(hotel.feed.Subscribe(t.Context(), "101"))

		_, err := hotel.frontDesk.Book(t.Context(), booking("bob", "101"))

		fails(t, err, `the room "101" is taken`)
		same(t, must[*storestypes.Guest](t)(hotel.guests.Get(t.Context(), "bob")), (*storestypes.Guest)(nil))
		same(t, staysIn(t, hotel, "101"), []storestypes.Stay{ada})
		noEvent(t, events)
	})
}

func TestAPreviewReadsItsOwnRowAndSavesNothingAndSendsNoEvent(t *testing.T) {
	inBothHotels(t, func(t *testing.T, hotel hotel) {
		events := must[eventstream.Events[storestypes.Stay]](t)(hotel.feed.Subscribe(t.Context(), "101"))
		ada := storestypes.Stay{Id: "ada-101", GuestId: "ada", Room: "101"}

		seen, err := storeadapter.Run(storeadapter.NewPreview(), func(transaction *storeadapter.Transaction) ([]storestypes.Stay, error) {
			stays := hotel.stays.InTransaction(transaction)
			if err := stays.Put(t.Context(), ada); err != nil {
				return nil, err
			}

			return stays.PageByRoom(t.Context(), "101", nil, nil)
		})

		done(t, err)
		same(t, seen, []storestypes.Stay{ada})
		same(t, len(staysIn(t, hotel, "101")), 0)
		noEvent(t, events)
		must[storestypes.Stay](t)(hotel.frontDesk.Book(t.Context(), booking("bob", "101")))
	})
}

func TestAMethodThatSucceedsSavesBothRowsAndThenSendsItsEvent(t *testing.T) {
	inBothHotels(t, func(t *testing.T, hotel hotel) {
		events := must[eventstream.Events[storestypes.Stay]](t)(hotel.feed.Subscribe(t.Context(), "101"))
		ada := must[storestypes.Stay](t)(hotel.frontDesk.Book(t.Context(), booking("ada", "101")))

		same(t, must[*storestypes.Guest](t)(hotel.guests.Get(t.Context(), "ada")).Name, "guest ada")
		same(t, staysIn(t, hotel, "101"), []storestypes.Stay{ada})
		same(t, must[storestypes.Stay](t)(events.Next(t.Context())), ada)
		noEvent(t, events)
	})
}

func putAgainWhileLocked(ctx context.Context, stays storeadapter.TransactionalStayStore, stay storestypes.Stay) error {
	const (
		tries  = 20
		locked = `putting stay "stay": starting the transaction: database is locked`
	)

	err := stays.Put(ctx, stay)
	for try := 1; try < tries && err != nil && err.Error() == locked; try++ {
		err = stays.Put(ctx, stay)
	}

	return err
}

func TestTheLastEventIsTheSavedRowWhenManyMethodsWriteTheRowAtOnce(t *testing.T) {
	const writers = 8

	inBothHotels(t, func(t *testing.T, hotel hotel) {
		events := must[eventstream.Events[storestypes.Stay]](t)(hotel.feed.Subscribe(t.Context(), "101"))

		for round := range 300 {
			var running sync.WaitGroup

			for writer := range writers {
				running.Go(func() {
					if err := putAgainWhileLocked(t.Context(), hotel.stays, storestypes.Stay{Id: "stay", GuestId: strconv.Itoa(writer), Room: "101"}); err != nil {
						t.Error(err)
					}
				})
			}

			running.Wait()

			if t.Failed() {
				return
			}

			last := storestypes.Stay{}
			for range writers {
				last = must[storestypes.Stay](t)(events.Next(t.Context()))
			}

			if saved := staysIn(t, hotel, "101"); !reflect.DeepEqual(saved, []storestypes.Stay{last}) {
				t.Fatalf("round %d: the last event is %+v, and the saved row is %+v", round, last, saved)
			}
		}
	})
}

func TestAListenerThatNeverReadsStopsNoWriteAndNoOtherListener(t *testing.T) {
	inBothHotels(t, func(t *testing.T, hotel hotel) {
		_ = must[eventstream.Events[storestypes.Stay]](t)(hotel.feed.Subscribe(t.Context(), "101"))
		events := must[eventstream.Events[storestypes.Stay]](t)(hotel.feed.Subscribe(t.Context(), "101"))
		written := make(chan error, 500)

		go func() {
			for count := range 500 {
				written <- hotel.stays.Put(t.Context(), storestypes.Stay{Id: "stay", GuestId: strconv.Itoa(count), Room: "101"})
			}
		}()

		for count := range 500 {
			select {
			case err := <-written:
				done(t, err)
			case <-time.After(time.Minute):
				t.Fatalf("the write %d waits for the listener that never reads", count)
			}
		}

		for count := range 500 {
			same(t, must[storestypes.Stay](t)(events.Next(t.Context())).GuestId, strconv.Itoa(count))
		}
	})
}

func TestNoEventLeavesBeforeTheEndOfTheMethod(t *testing.T) {
	inBothHotels(t, func(t *testing.T, hotel hotel) {
		events := must[eventstream.Events[storestypes.Stay]](t)(hotel.feed.Subscribe(t.Context(), "101"))
		stay := storestypes.Stay{Id: "stay", GuestId: "ada", Room: "101"}

		done(t, inTransaction(func(transaction *storeadapter.Transaction) error {
			err := hotel.stays.InTransaction(transaction).Put(t.Context(), stay)
			noEvent(t, events)

			return err
		}))
		same(t, must[storestypes.Stay](t)(events.Next(t.Context())), stay)
	})
}

func TestAMethodThatPanicsChangesNothingAndTheNextMethodCanWrite(t *testing.T) {
	inBothHotels(t, func(t *testing.T, hotel hotel) {
		const reason = "the method panics after a write"

		func() {
			defer func() { same(t, recover(), reason) }()

			_ = inTransaction(func(transaction *storeadapter.Transaction) error {
				stay := storestypes.Stay{Id: "stay", GuestId: "ada", Room: "101"}
				done(t, hotel.stays.InTransaction(transaction).Put(t.Context(), stay))

				panic(reason)
			})
		}()

		same(t, staysIn(t, hotel, "101"), []storestypes.Stay{})

		bob := must[storestypes.Stay](t)(hotel.frontDesk.Book(t.Context(), booking("bob", "101")))
		same(t, staysIn(t, hotel, "101"), []storestypes.Stay{bob})
	})
}

func TestAClientThatLeavesDoesNotUndoTheMethod(t *testing.T) {
	inBothHotels(t, func(t *testing.T, hotel hotel) {
		events := must[eventstream.Events[storestypes.Stay]](t)(hotel.feed.Subscribe(t.Context(), "101"))
		left, leave := context.WithCancel(t.Context())
		leave()

		ada := must[storestypes.Stay](t)(hotel.frontDesk.Book(left, booking("ada", "101")))

		same(t, staysIn(t, hotel, "101"), []storestypes.Stay{ada})
		same(t, must[storestypes.Stay](t)(events.Next(t.Context())), ada)
	})
}

func TestAnEventStillLeavesWhenTheClientIsGone(t *testing.T) {
	left, leave := context.WithCancel(t.Context())
	leave()

	send := func(ctx context.Context, _ string, _ storestypes.Stay) error { return ctx.Err() }
	config := storeadapter.StayStoreMemoryConfig{Capacity: 1}
	stays := must[storeadapter.StayStore](t)(storeadapter.NewStayStoreMemory(t.Context(), config, storeadapter.NewMemoryDatabase(), send))

	done(t, stays.Put(left, storestypes.Stay{Id: "stay", GuestId: "ada", Room: "101"}))
}

func TestAWriteThatFailsHalfwayLeavesNoRowWhenTheMethodIgnoresTheError(t *testing.T) {
	path, databases := freePath(t), storeadapter.NewSqliteDatabases()
	guests := guestsAt(t, path, databases)
	database := must[*storeadapter.SqliteDatabase](t)(databases.Open(t.Context(), path, storeadapter.DomainOfHotel, false))
	done(t, database.Create(t.Context(), "DROP TABLE outbox"))

	done(t, inTransaction(func(transaction *storeadapter.Transaction) error {
		err := guests.InTransaction(transaction).Put(t.Context(), storestypes.Guest{Id: "ada", Name: "Ada"})
		fails(t, err, "no such table: outbox")

		return nil
	}))

	same(t, must[*storestypes.Guest](t)(guests.Get(t.Context(), "ada")), (*storestypes.Guest)(nil))
}

func TestAStoreRefusesACallAfterTheEndOfTheMethod(t *testing.T) {
	inBothHotels(t, func(t *testing.T, hotel hotel) {
		var kept storeadapter.GuestStore

		done(t, inTransaction(func(transaction *storeadapter.Transaction) error {
			kept = hotel.guests.InTransaction(transaction)

			return nil
		}))
		fails(t, kept.Put(t.Context(), storestypes.Guest{Id: "ada"}), "transaction already ended")
	})
}

func TestARefusedWriteThatTheMethodIgnoresLeavesNoTraceBesideTheSavedWrite(t *testing.T) {
	config := storeadapter.ProfileStoreSqliteConfig{Path: freePath(t)}
	profiles := must[storeadapter.TransactionalProfileStore](t)(storeadapter.NewProfileStoreSqlite(t.Context(), config, storeadapter.NewSqliteDatabases()))
	ada := storestypes.Profile{AccountId: "ada", Alias: "kay", Tag: "0001"}

	done(t, inTransaction(func(transaction *storeadapter.Transaction) error {
		open := profiles.InTransaction(transaction)
		done(t, open.Put(t.Context(), ada))
		fails(t, open.Put(t.Context(), storestypes.Profile{AccountId: "bob", Alias: "kay", Tag: "0001"}), "already holds")

		return nil
	}))

	found := must[*storestypes.Profile](t)
	same(t, found(profiles.Get(t.Context(), "ada")), &ada)
	same(t, found(profiles.Get(t.Context(), "bob")), (*storestypes.Profile)(nil))
}

func guestsInAFullFile(t *testing.T) storeadapter.TransactionalGuestStore {
	t.Helper()

	path, databases := freePath(t), storeadapter.NewSqliteDatabases()
	guests := guestsAt(t, path, databases)
	database := must[*storeadapter.SqliteDatabase](t)(databases.Open(t.Context(), path, storeadapter.DomainOfHotel, false))
	done(t, database.Create(t.Context(), "PRAGMA max_page_count = 1"))

	return guests
}

func tooLong() storestypes.Guest {
	return storestypes.Guest{Id: "bob", Name: strings.Repeat("b", 1<<20)}
}

func TestAMethodThatIgnoresAFullDiskSavesNothingThatItWritesBeforeOrAfter(t *testing.T) {
	guests := guestsInAFullFile(t)

	err := inTransaction(func(transaction *storeadapter.Transaction) error {
		open := guests.InTransaction(transaction)

		done(t, open.Put(t.Context(), storestypes.Guest{Id: "ada", Name: "Ada"}))
		fails(t, open.Put(t.Context(), tooLong()), "full")
		fails(t, open.Put(t.Context(), storestypes.Guest{Id: "cy", Name: "Cy"}), undone)

		_, err := open.Get(t.Context(), "ada")
		fails(t, err, undone)

		return nil
	})
	fails(t, err, undone)

	found := must[*storestypes.Guest](t)
	for _, id := range []string{"ada", "bob", "cy"} {
		same(t, found(guests.Get(t.Context(), id)), (*storestypes.Guest)(nil))
	}

	dee := storestypes.Guest{Id: "dee", Name: "Dee"}
	done(t, guests.Put(t.Context(), dee))
	same(t, found(guests.Get(t.Context(), "dee")), &dee)
}

func TestAFailedCommitInSqliteUndoesTheWritesInMemoryToo(t *testing.T) {
	inSqlite, inMemory := guestsInAFullFile(t), guestsInMemory(t, storeadapter.NewMemoryDatabase())

	fails(t, inTransaction(func(transaction *storeadapter.Transaction) error {
		done(t, inMemory.InTransaction(transaction).Put(t.Context(), storestypes.Guest{Id: "ada", Name: "Ada"}))
		fails(t, inSqlite.InTransaction(transaction).Put(t.Context(), tooLong()), "full")

		return nil
	}), "committing the transaction")

	same(t, must[*storestypes.Guest](t)(inMemory.Get(t.Context(), "ada")), (*storestypes.Guest)(nil))
}

func otherProgram(t *testing.T, path string, statements ...string) *sql.Conn {
	t.Helper()

	database := must[*sql.DB](t)(sql.Open("sqlite", path))
	t.Cleanup(func() { _ = database.Close() })

	connection := must[*sql.Conn](t)(database.Conn(t.Context()))
	for _, statement := range statements {
		must[sql.Result](t)(connection.ExecContext(t.Context(), statement))
	}

	return connection
}

func isBusy(t *testing.T, err error) {
	t.Helper()

	same(t, storestypes.ErrorOf(err), &storestypes.Error{
		Type: "serviceUnavailable", Title: "Service Unavailable", IsStandard: true, HTTPStatus: 503, Message: "the database is busy, try again",
	})
}

func isBusyAndUnchanged(t *testing.T, hotel hotel, release func()) {
	t.Helper()

	_, err := hotel.frontDesk.Book(t.Context(), booking("ada", "101"))

	release()
	isBusy(t, err)
	fails(t, err, "database is locked")
	same(t, must[*storestypes.Guest](t)(hotel.guests.Get(t.Context(), "ada")), (*storestypes.Guest)(nil))
	must[storestypes.Stay](t)(hotel.frontDesk.Book(t.Context(), booking("ada", "101")))
}

func TestAMethodEndsWithABusyDatabaseWhileAnotherProgramWritesForALongTime(t *testing.T) {
	t.Parallel()

	path := freePath(t)
	hotel := hotelInSqlite(t, path)
	other := otherProgram(t, path, "BEGIN IMMEDIATE")

	isBusyAndUnchanged(t, hotel, func() { must[sql.Result](t)(other.ExecContext(t.Context(), "ROLLBACK")) })
}

func TestACommitEndsWithABusyDatabaseWhileAnotherProgramReadsForALongTime(t *testing.T) {
	t.Parallel()

	path := freePath(t)
	hotel := hotelInSqlite(t, path)
	must[storestypes.Stay](t)(hotel.frontDesk.Book(t.Context(), booking("bob", "102")))
	other := otherProgram(t, path, "BEGIN")
	rows := must[*sql.Rows](t)(other.QueryContext(t.Context(), "SELECT * FROM guest"))
	same(t, rows.Next(), true)

	isBusyAndUnchanged(t, hotel, func() { done(t, rows.Close()); must[sql.Result](t)(other.ExecContext(t.Context(), "ROLLBACK")) })
}

func staysOfAReader(t *testing.T, hotel hotel) ([]storestypes.Stay, error) {
	t.Helper()

	return storeadapter.Run(storeadapter.NewReadOnlyTransaction(), func(transaction *storeadapter.Transaction) ([]storestypes.Stay, error) {
		return hotel.stays.InTransaction(transaction).PageByRoom(t.Context(), "101", nil, nil)
	})
}

func TestAMethodThatOnlyReadsNeverWaitsForAnotherProgramThatWrites(t *testing.T) {
	t.Parallel()

	path := freePath(t)
	hotel := hotelInSqlite(t, path)
	ada := must[storestypes.Stay](t)(hotel.frontDesk.Book(t.Context(), booking("ada", "101")))
	other := otherProgram(t, path, "BEGIN IMMEDIATE", "DELETE FROM stay")

	same(t, must[[]storestypes.Stay](t)(staysOfAReader(t, hotel)), []storestypes.Stay{ada})

	must[sql.Result](t)(other.ExecContext(t.Context(), "COMMIT"))
	same(t, must[[]storestypes.Stay](t)(staysOfAReader(t, hotel)), []storestypes.Stay{})
}

func TestAMethodThatOnlyReadsEndsWithABusyDatabaseDuringALongCommitOfAnotherProgram(t *testing.T) {
	t.Parallel()

	path := freePath(t)
	hotel := hotelInSqlite(t, path)
	otherProgram(t, path, "BEGIN EXCLUSIVE")

	_, err := staysOfAReader(t, hotel)

	isBusy(t, err)
}

func TestAMethodEndsWithABusyDatabaseWhileAnotherMethodWorksForALongTime(t *testing.T) {
	t.Parallel()

	for name, hotel := range map[string]hotel{"sqlite": hotelInSqlite(t, freePath(t)), "memory": hotelInMemory(t)} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			isHeld, release, ended := make(chan struct{}), make(chan struct{}), make(chan struct{})

			go func() {
				defer close(ended)

				_ = inTransaction(func(transaction *storeadapter.Transaction) error {
					_, err := hotel.stays.InTransaction(transaction).PageByRoom(t.Context(), "101", nil, nil)

					close(isHeld)
					<-release

					return err
				})
			}()

			<-isHeld
			isBusyAndUnchanged(t, hotel, func() { close(release); <-ended })
		})
	}
}

func twoPeopleWantTheLastRoom(t *testing.T, first, second hotel) {
	t.Helper()

	type answer struct {
		stay storestypes.Stay
		err  error
	}

	for round := range 200 {
		room, start, answers := strconv.Itoa(round), make(chan struct{}), make(chan answer, 2)
		book := func(hotel hotel, guest string) {
			<-start

			stay, err := hotel.frontDesk.Book(t.Context(), booking(guest, room))
			answers <- answer{stay, err}
		}

		go book(first, "ada")
		go book(second, "bob")

		close(start)

		one, other := <-answers, <-answers
		if (one.err == nil) == (other.err == nil) {
			t.Fatalf("round %d: the errors are %v and %v", round, one.err, other.err)
		}

		fails(t, cmp.Or(one.err, other.err), "is taken")

		booked := one.stay
		if one.err != nil {
			booked = other.stay
		}

		same(t, staysIn(t, first, room), []storestypes.Stay{booked})
	}
}

func TestTwoRequestsOfOneProgramNeverBothGetTheLastRoom(t *testing.T) {
	inBothHotels(t, func(t *testing.T, hotel hotel) { twoPeopleWantTheLastRoom(t, hotel, hotel) })
}

func TestTwoProgramsWithOneSqliteFileNeverBothGiveAwayTheLastRoom(t *testing.T) {
	path := freePath(t)
	twoPeopleWantTheLastRoom(t, hotelInSqlite(t, path), hotelInSqlite(t, path))
}

func TestTheHotelWorksAfterAPersonDeletedTheRowsOfEveryGuest(t *testing.T) {
	path := freePath(t)
	before := hotelInSqlite(t, path)
	booked := must[storestypes.Stay](t)

	stay := booked(before.frontDesk.Book(t.Context(), booking("ada", "101")))
	booked(before.frontDesk.Book(t.Context(), booking("bob", "102")))

	otherProgram(t, path, "PRAGMA secure_delete = ON", "DELETE FROM guest", "VACUUM")

	bytes := must[[]byte](t)(os.ReadFile(path))
	for _, name := range []string{"guest ada", "guest bob"} {
		if strings.Contains(string(bytes), name) {
			t.Errorf("the file still holds %q", name)
		}
	}

	hotel, found := hotelInSqlite(t, path), must[*storestypes.Guest](t)
	same(t, found(hotel.guests.Get(t.Context(), "ada")), (*storestypes.Guest)(nil))
	same(t, staysIn(t, hotel, "101"), []storestypes.Stay{stay})

	_, err := hotel.frontDesk.Book(t.Context(), booking("eve", "101"))
	fails(t, err, `the room "101" is taken`)

	booked(hotel.frontDesk.Book(t.Context(), booking("ada", "103")))
	same(t, found(hotel.guests.Get(t.Context(), "ada")), &storestypes.Guest{Id: "ada", Name: "guest ada"})
}

func TestThePositionOfAnEventGivesTheOrderAndNoPositionComesTwice(t *testing.T) {
	path := freePath(t)
	hotel, other := hotelInSqlite(t, path), otherProgram(t, path)
	stay := storestypes.Stay{Id: "ada in 101", GuestId: "ada", Room: "101"}

	positions := func(want string) {
		t.Helper()

		var got string

		done(t, other.QueryRowContext(t.Context(), "SELECT group_concat(position || ' ' || (event ->> 'change'), ', ' ORDER BY position) FROM outbox").Scan(&got))
		same(t, got, want)
	}

	done(t, inTransaction(func(transaction *storeadapter.Transaction) error {
		stays := hotel.stays.InTransaction(transaction)
		done(t, stays.Put(t.Context(), stay))
		done(t, stays.Delete(t.Context(), stay.Id))

		return stays.Put(t.Context(), stay)
	}))
	positions("1 created, 2 deleted, 3 created")

	must[sql.Result](t)(other.ExecContext(t.Context(), "DELETE FROM outbox WHERE position > 1"))
	must[sql.Result](t)(other.ExecContext(t.Context(), "VACUUM"))
	done(t, hotel.stays.Delete(t.Context(), stay.Id))
	positions("1 created, 4 deleted")
}

func waitingEvents(t *testing.T, path string) []string {
	t.Helper()

	database := must[*sql.DB](t)(sql.Open("sqlite", path))

	defer func() { _ = database.Close() }()

	var events string

	done(t, database.QueryRowContext(t.Context(), "SELECT group_concat(json_remove(event, '$.time', '$.changedFields'), char(10) ORDER BY position) FROM outbox").Scan(&events))

	return strings.Split(events, "\n")
}

func TestAnEventInTheOutboxNamesTheMethodAndTheUserOfTheChange(t *testing.T) {
	path := freePath(t)
	hotel := hotelInSqlite(t, path)

	_, err := hotel.frontDesk.Book(t.Context(), booking("ada", "101"))
	done(t, err)

	_, err = storeadapter.InTransaction(storeadapter.Origin{Action: "FrontDesk.move", UserID: "user-7"}, func(transaction *storeadapter.Transaction) (struct{}, error) {
		stays := hotel.stays.InTransaction(transaction)
		done(t, stays.Put(t.Context(), storestypes.Stay{Id: "bob in 102", GuestId: "bob", Room: "102"}))

		return struct{}{}, stays.Delete(t.Context(), "ada in 101")
	})
	done(t, err)
	done(t, hotel.stays.Put(t.Context(), storestypes.Stay{Id: "eve in 103", GuestId: "eve", Room: "103"}))

	same(t, waitingEvents(t, path), []string{
		`{"object":"Guest","objectId":"ada","change":"created","action":"FrontDesk.book"}`,
		`{"object":"Stay","objectId":"ada in 101","change":"created","action":"FrontDesk.book"}`,
		`{"object":"Stay","objectId":"bob in 102","change":"created","action":"FrontDesk.move","userId":"user-7"}`,
		`{"object":"Stay","objectId":"ada in 101","change":"deleted","action":"FrontDesk.move","userId":"user-7"}`,
		`{"object":"Stay","objectId":"eve in 103","change":"created"}`,
	})
}
