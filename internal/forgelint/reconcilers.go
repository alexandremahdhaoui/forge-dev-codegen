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

package forgelint

import (
	"fmt"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/reconcilergo"
)

func checkReconcilers(rootDir string, cfg forgeConfig) ([]Finding, error) {
	reconcilers, wrong, err := reconcilergo.CheckProgram(rootDir)
	if err != nil {
		return nil, fmt.Errorf("checking the reconcilers of %q: %w", rootDir, err)
	}

	findings := make([]Finding, 0, len(wrong))
	for _, one := range wrong {
		findings = append(findings, Finding{Rule: "forge-lint-reconcilers", Path: one.Place(), Message: one.Message()})
	}

	if len(reconcilers) == 0 {
		return findings, nil
	}

	return append(findings, checkForgottenCasesAreFound(rootDir, cfg, reconcilers)...), nil
}
