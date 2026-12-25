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
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"example.org/parking/internal/adapter/boardadapter"
	"example.org/parking/internal/controller/reconcilercontroller"
	"example.org/parking/internal/driver/linesdriver"
	"example.org/parking/internal/types/parkingtypes"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	sensor, closure := make(chan parkingtypes.Reading), make(chan parkingtypes.Closure)
	failed := make(chan error, 1)

	go func() {
		if err := linesdriver.Read(os.Stdin, sensor, closure); err != nil {
			failed <- err

			stop()
		}
	}()

	reconciler := &reconcilercontroller.ParkingReconciler{
		Parking: reconcilercontroller.NewParking(boardadapter.Text{Out: os.Stdout}),
		Sensor:  sensor,
		Closure: closure,
		Log:     slog.New(slog.NewTextHandler(os.Stderr, nil)),
	}
	reconciler.Start(ctx)

	var err error

	select {
	case err = <-failed:
	default:
	}

	return errors.Join(err, reconcilercontroller.WriteMetrics(os.Stderr))
}
