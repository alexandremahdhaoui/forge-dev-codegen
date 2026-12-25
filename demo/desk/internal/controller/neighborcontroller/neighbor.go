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

package neighborcontroller

import (
	"context"
	"errors"
	"fmt"

	"example.org/desk/internal/adapter/otherdeskadapter"
	"example.org/desk/internal/types/desktypes"
)

func (c *controller) Borrow(ctx context.Context, ports Ports, input desktypes.Title) ([]desktypes.Line, error) {
	answer, err := ports.OtherDesk.Lines(ctx, input.Title)

	var failed *otherdeskadapter.OtherDeskError
	if errors.As(err, &failed) && failed.Failure == otherdeskadapter.OtherDeskNoTool {
		return nil, fmt.Errorf("the other desk is too old: %w", failed.Cause)
	}

	if err != nil {
		return nil, fmt.Errorf("asking the other desk: %w", err)
	}

	return answer.Items, nil
}
