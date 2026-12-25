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

package controllers_test

import (
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
)

const onlyReconcilers = `reconcilers:
  - object: Website
    manages:
      - kind: object
        apiVersion: v1
        object: ConfigMap
`

func TestAGoProgramMayHoldOnlyReconcilers(t *testing.T) {
	spec, err := controllers.Go.Parse([]byte(onlyReconcilers))
	if err != nil {
		t.Fatal(err)
	}

	if len(spec.Reconcilers) != 1 || spec.Reconcilers[0].Object != "Website" || len(spec.Controllers) != 0 {
		t.Errorf("the reader answers %+v", spec)
	}
}

func TestAMistakeInAReconcilerNamesItsLineAndTheRepair(t *testing.T) {
	_, err := controllers.Go.Parse([]byte(strings.Replace(onlyReconcilers, "manages", "manage", 1)))
	if want := "controllers.yaml:3:5: the key manage is unknown here. Repair: use one of object, name, watches, manages"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("got  %v\nwant %s", err, want)
	}
}
