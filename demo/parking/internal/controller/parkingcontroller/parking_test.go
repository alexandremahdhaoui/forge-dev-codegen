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

package parkingcontroller

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"example.org/parking/internal/types/parkingtypes"
)

type slowBoard struct {
	refusals int
	takes    time.Duration
	start    time.Time
	started  []time.Duration
	finished int
	last     map[string]int
}

func (b *slowBoard) Show(_ context.Context, display parkingtypes.Display) error {
	b.started = append(b.started, time.Since(b.start))
	time.Sleep(b.takes)

	b.finished++

	if b.refusals > 0 {
		b.refusals--

		return errors.New("the board refuses")
	}

	b.last = display.FreePlaces

	return nil
}

type running struct {
	sensor  chan parkingtypes.Reading
	closure chan parkingtypes.Closure
	log     *strings.Builder
	stop    func()
}

func startWith(b *slowBoard) running {
	r := running{sensor: make(chan parkingtypes.Reading), closure: make(chan parkingtypes.Closure), log: &strings.Builder{}}
	reconciler := &ParkingReconciler{Parking: NewParking(b), Sensor: r.sensor, Closure: r.closure, Log: slog.New(slog.NewTextHandler(r.log, nil))}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	b.start = time.Now()

	go func() {
		reconciler.Start(ctx)
		close(stopped)
	}()

	r.stop = func() {
		cancel()
		<-stopped
	}

	return r
}

func TestTheBoardShowsTheFreePlacesOfEachOpenLevel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &slowBoard{}
		r := startWith(b)

		r.sensor <- parkingtypes.Reading{Level: "north", Place: "1"}
		r.sensor <- parkingtypes.Reading{Level: "north", Place: "2"}
		r.sensor <- parkingtypes.Reading{Level: "south", Place: "1", Taken: true}
		synctest.Wait()

		if want := map[string]int{"north": 2, "south": 0}; !maps.Equal(b.last, want) {
			t.Errorf("got %v, want %v", b.last, want)
		}

		r.closure <- parkingtypes.Closure{Level: "north", Closed: true}
		synctest.Wait()

		if want := map[string]int{"south": 0}; !maps.Equal(b.last, want) {
			t.Errorf("got %v, want %v", b.last, want)
		}

		r.stop()
	})
}

func TestAnInputWithoutAChangeStartsNoRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &slowBoard{}
		r := startWith(b)

		for range 5 {
			r.sensor <- parkingtypes.Reading{Level: "north", Place: "1"}
			synctest.Wait()
		}

		r.stop()

		if len(b.started) != 1 {
			t.Errorf("the board got %d writes, want 1", len(b.started))
		}
	})
}

func TestTheProgramWaitsForTheFirstReading(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &slowBoard{}
		r := startWith(b)

		time.Sleep(time.Hour)
		r.stop()

		metrics := &strings.Builder{}
		if err := WriteMetrics(metrics); err != nil {
			t.Fatal(err)
		}

		if len(b.started) > 0 || !strings.Contains(r.log.String(), `state=Waiting reason="no sensor has reported yet"`) {
			t.Errorf("%d writes\n%s", len(b.started), r.log)
		}

		if !strings.Contains(metrics.String(), `reconciler_states_total{manages="Display",object="Parking",state="Waiting"}`) {
			t.Error(metrics)
		}
	})
}

func TestTheWaitDoublesFromFiveMillisecondsToThousandSeconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &slowBoard{refusals: 20}
		r := startWith(b)

		r.sensor <- parkingtypes.Reading{Level: "north", Place: "1"}

		time.Sleep(3 * time.Hour)
		r.stop()

		if len(b.started) != 21 {
			t.Fatalf("the board got %d writes, want 21", len(b.started))
		}

		want := 5 * time.Millisecond

		for i := 1; i < len(b.started); i++ {
			if got := b.started[i] - b.started[i-1]; got != want {
				t.Errorf("wait %d is %s, want %s", i, got, want)
			}

			want = min(2*want, 1000*time.Second)
		}
	})
}

func TestAChangeStartsARunDuringALongWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &slowBoard{refusals: 15}
		r := startWith(b)

		r.sensor <- parkingtypes.Reading{Level: "north", Place: "1"}

		time.Sleep(120 * time.Second)
		synctest.Wait()

		before := len(b.started)
		r.sensor <- parkingtypes.Reading{Level: "north", Place: "1", Taken: true}
		synctest.Wait()

		if len(b.started) != before+1 {
			t.Errorf("the board got %d writes, want %d", len(b.started), before+1)
		}

		r.stop()
	})
}

func TestManyChangesDuringARunStartExactlyOneMoreRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &slowBoard{takes: time.Second}
		r := startWith(b)

		r.sensor <- parkingtypes.Reading{Level: "north", Place: "1"}

		time.Sleep(500 * time.Millisecond)

		for i := range 10 {
			r.sensor <- parkingtypes.Reading{Level: "north", Place: "1", Taken: i%2 == 0}
		}

		time.Sleep(time.Minute)
		r.stop()

		if len(b.started) != 2 {
			t.Errorf("the board got %d writes, want 2", len(b.started))
		}
	})
}

func TestAStopDuringARunWaitsForTheWriteAndStartsNoOtherRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &slowBoard{takes: 3 * time.Second}
		r := startWith(b)

		r.sensor <- parkingtypes.Reading{Level: "north", Place: "1"}

		time.Sleep(time.Second)
		r.sensor <- parkingtypes.Reading{Level: "north", Place: "1", Taken: true}
		r.stop()

		if b.finished != 1 || len(b.started) != 1 || time.Since(b.start) != 3*time.Second {
			t.Errorf("%d writes started, %d finished after %s", len(b.started), b.finished, time.Since(b.start))
		}
	})
}
