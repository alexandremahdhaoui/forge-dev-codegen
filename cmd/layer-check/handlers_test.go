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
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge/pkg/mcptypes"
)

func TestRunFailsAndNamesTheMissingFeatureForACrateWithoutLayers(t *testing.T) {
	report, err := Run(context.Background(), mcptypes.RunInput{Stage: "layers"}, &Spec{
		RootDir: "../../internal/forgelint/testdata/rust-clean",
	})
	if err != nil {
		t.Fatalf("running: %v", err)
	}

	if report.Status != "failed" || !strings.Contains(report.ErrorMessage, "names no feature layer-port") {
		t.Fatalf("got %q: %s", report.Status, report.ErrorMessage)
	}
}
