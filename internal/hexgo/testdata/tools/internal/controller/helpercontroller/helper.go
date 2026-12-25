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

package helpercontroller

import (
	"context"
	"errors"
	"fmt"

	"example.org/tools/internal/adapter/helperprogramadapter"
	"example.org/tools/internal/types/toolstypes"
)

func (c *controller) Findings(ctx context.Context, ports Ports, input toolstypes.File) ([]toolstypes.Finding, error) {
	answer, err := ports.HelperProgram.Lint(ctx, input.Path, nil)

	var failed *helperprogramadapter.HelperProgramError
	if errors.As(err, &failed) && failed.Failure == helperprogramadapter.HelperProgramNoTool {
		return []toolstypes.Finding{{Level: toolstypes.LevelHigh, Message: failed.Cause.Error()}}, nil
	}

	if err != nil {
		return nil, fmt.Errorf("asking for the mistakes: %w", err)
	}

	return answer.Findings, nil
}
