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
