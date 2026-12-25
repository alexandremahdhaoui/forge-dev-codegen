package boardadapter

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"example.org/parking/internal/types/parkingtypes"
)

type Board interface {
	Show(ctx context.Context, display parkingtypes.Display) error
}

type Text struct {
	Out io.Writer
}

func (t Text) Show(_ context.Context, display parkingtypes.Display) error {
	levels := slices.Sorted(maps.Keys(display.FreePlaces))
	parts := make([]string, 0, len(levels))

	for _, level := range levels {
		parts = append(parts, fmt.Sprintf("%s %d", level, display.FreePlaces[level]))
	}

	if _, err := fmt.Fprintln(t.Out, strings.Join(parts, ", ")); err != nil {
		return fmt.Errorf("writing the board: %w", err)
	}

	return nil
}
