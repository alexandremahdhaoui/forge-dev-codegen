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

package hexgo

import (
	"bytes"
	"fmt"
	"path"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/gomodule"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/reconcilergo"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
)

const operatorPlace = "internal/driver/operatordriver"

var librariesOfAnOperator = []string{
	"github.com/go-logr/logr", "k8s.io/apimachinery", "k8s.io/client-go", "sigs.k8s.io/controller-runtime",
}

type operatorView struct {
	Header        string
	Binary        string
	EnvPrefix     string
	Loader        string
	Lock          string
	Reconcilers   string
	Imports       []string
	TypesPackages []string
	Kinds         []reconcilergo.OwnKind
}

func refuseWhatNoOperatorReads(spec controllers.Spec, wiring program.Wiring) error {
	for _, block := range []struct {
		name    string
		isThere bool
	}{
		{"controllers", len(spec.Controllers) > 0},
		{"errors", len(spec.Errors) > 0},
		{"settings", len(spec.Settings.Properties) > 0},
		{"types", len(spec.Types) > 0},
	} {
		if block.isThere {
			return refusal.In(refusal.Controllers, fmt.Errorf("%s: a reconciler declares no port yet, so nothing in a program with reconcilers uses this block, remove it", block.name), block.name)
		}
	}

	if len(spec.Reconcilers) == 0 {
		return refusal.In(refusal.Controllers, fmt.Errorf("reconcilers is missing, and layout.cells names %s", reconcilerCell))
	}

	if name := spec.Reconcilers[0].Name; name != "" {
		return refusal.In(refusal.Controllers, fmt.Errorf("the reconciler %s belongs to a program without Kubernetes, and no generator writes the driver of such a program yet", name), "reconcilers", 0, "name")
	}

	if wiring.HasAHandwrittenMain() {
		return errNoCommandForAHandwrittenMain("a reconciler")
	}

	if len(wiring.Ports)+len(wiring.Drivers) > 0 {
		return fmt.Errorf("the wiring of a program with reconcilers holds only the keys binary and envPrefix")
	}

	return nil
}

func (w *writer) addOperator(wiring program.Wiring) error {
	if err := refuseWhatNoOperatorReads(w.spec, wiring); err != nil {
		return err
	}

	if err := gomodule.CheckLibraries(w.srcDir, "the operator driver", librariesOfAnOperator...); err != nil {
		return err
	}

	kinds, err := reconcilergo.OwnKinds(w.srcDir, w.spec.Reconcilers)
	if err != nil {
		return refusal.In(refusal.Controllers, err)
	}

	view := operatorView{
		Header: header, Binary: w.binary, EnvPrefix: wiring.PrefixOfVariables(), Loader: "Load" + goname.Exported(w.binary) + "Config", Lock: w.binary + "-leader",
		Reconcilers: w.packageOf(reconcilergo.Place), Kinds: kinds,
		Imports: []string{w.packageOf(reconcilergo.Place), w.packageOf(operatorPlace)},
	}

	for _, kind := range kinds {
		if name := kind.TypesPackage(); !slices.Contains(view.TypesPackages, name) {
			view.TypesPackages = append(view.TypesPackages, name)
			view.Imports = append(view.Imports, w.packageOf("internal/types/"+name))
		}
	}

	var config bytes.Buffer
	if err := templates.ExecuteTemplate(&config, "operator_config.yaml.tmpl", view); err != nil {
		return fmt.Errorf("writing %s: %w", configgen.SpecFile, err)
	}

	w.files = append(w.files, File{Path: configgen.SpecFile, Content: config.String()})

	if err := w.render(path.Join(operatorPlace, filePrefix+"operator.go"), "operator.go.tmpl", view); err != nil {
		return err
	}

	return w.render(path.Join("cmd", w.binary, filePrefix+"main.go"), "operator_main.go.tmpl", view)
}
