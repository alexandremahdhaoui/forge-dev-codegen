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
	"example.org/parking/internal/controller/parkingcontroller"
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

	reconciler := &parkingcontroller.ParkingReconciler{
		Parking: parkingcontroller.NewParking(boardadapter.Text{Out: os.Stdout}),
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

	return errors.Join(err, parkingcontroller.WriteMetrics(os.Stderr))
}
