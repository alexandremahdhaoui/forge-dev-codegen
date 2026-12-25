package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"example.org/parking/src/adapter/board"
	"example.org/parking/src/controller"
	"example.org/parking/src/driver/lines"
	"example.org/parking/src/types"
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

	sensor, closure := make(chan types.Reading), make(chan types.Closure)
	failed := make(chan error, 1)

	go func() {
		if err := lines.Read(os.Stdin, sensor, closure); err != nil {
			failed <- err

			stop()
		}
	}()

	reconciler := &controller.ParkingReconciler{
		Parking: controller.NewParking(board.Text{Out: os.Stdout}),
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

	return errors.Join(err, controller.WriteMetrics(os.Stderr))
}
