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

package reconcilercontroller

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

	reconciler *ParkingReconciler
	cancel     func()
	stopped    chan struct{}
}

func startWith(b *slowBoard) running {
	r := running{sensor: make(chan parkingtypes.Reading), closure: make(chan parkingtypes.Closure), log: &strings.Builder{}}
	r.reconciler = &ParkingReconciler{Parking: NewParking(b), Sensor: r.sensor, Closure: r.closure, Log: slog.New(slog.NewTextHandler(r.log, nil))}
	r.stopped = make(chan struct{})
	b.start = time.Now()

	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel

	go func() {
		r.reconciler.Start(ctx)
		close(r.stopped)
	}()

	r.stop = func() {
		cancel()
		<-r.stopped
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

		if len(b.started) > 0 || !strings.Contains(r.log.String(), `state=Waiting reason="no sensor has reported yet"`) {
			t.Errorf("%d writes\n%s", len(b.started), r.log)
		}

		if text := metrics(t); !strings.Contains(text, `reconciler_states_total{manages="Display",object="Parking",state="Waiting"}`) {
			t.Error(text)
		}
	})
}

func TestTheTimeOfWaitDecidesTheNextRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := startWith(&slowBoard{})

		time.Sleep(10*time.Minute + 30*time.Second)
		r.stop()

		if got := strings.Count(r.log.String(), "state=Waiting"); got != 11 {
			t.Errorf("got %d runs in ten minutes with a wait of one minute, want 11", got)
		}
	})
}

func TestASuccessSetsTheWaitAfterAnErrorBackToFiveMilliseconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &slowBoard{refusals: 3}
		r := startWith(b)

		r.sensor <- parkingtypes.Reading{Level: "north", Place: "1"}

		time.Sleep(time.Minute)
		synctest.Wait()

		b.refusals = 1
		r.sensor <- parkingtypes.Reading{Level: "north", Place: "1", Taken: true}

		time.Sleep(time.Minute)
		r.stop()

		if len(b.started) != 6 {
			t.Fatalf("the board got %d writes, want 6", len(b.started))
		}

		if got := b.started[5] - b.started[4]; got != 5*time.Millisecond {
			t.Errorf("the wait is %s, want 5ms", got)
		}
	})
}

func metrics(t *testing.T) string {
	t.Helper()

	text := &strings.Builder{}
	if err := WriteMetrics(text); err != nil {
		t.Fatal(err)
	}

	return text.String()
}

func TestAStopWaitsForAnInputThatStillRuns(t *testing.T) {
	before := metrics(t)
	r := startWith(&slowBoard{})

	for metrics(t) == before {
		time.Sleep(time.Millisecond)
	}

	r.reconciler.mu.Lock()
	r.sensor <- parkingtypes.Reading{Level: "north", Place: "1"}
	r.cancel()

	select {
	case <-r.stopped:
		t.Error("Start returned while an input still ran")
	case <-time.After(200 * time.Millisecond):
	}

	r.reconciler.mu.Unlock()
	<-r.stopped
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
