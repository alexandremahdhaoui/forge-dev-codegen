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
	"errors"
	"path"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/crateports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/surface"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	injectionPlace  = "internal/util/injection"
	injectionDriver = "internal/driver/injectiondriver"
	injectedText    = `"a test injects this error"`
	injectedCause   = "cause"
)

type mainInjection struct {
	Binary       string
	Variable     string
	IsOfACommand bool
}

const (
	orderOfStores = iota
	orderOfKinds
	orderOfConcretePorts
	orderOfClients
	orderOfTheLogin
)

type injectedPort struct {
	Header  string
	Port    string
	Var     string
	Package string
	Place   string
	Imports []string
	Methods []injectedMethod
	IsStore bool

	order int
}

type injectedMethod struct {
	readingMethod

	Failure string
	Refusal string
	Others  []injectedError
}

type injectedError struct {
	Name string
	Go   string
}

func (m injectedMethod) Name() string {
	name, _, _ := strings.Cut(m.Signature, "(")

	return surface.Camel(rustname.Snake(name))
}

func (m injectedMethod) Answers() string {
	_, answers, _ := strings.Cut(m.Signature, ") ")

	return answers
}

func (m injectedMethod) HasAnswer() bool { return m.Answers() != "error" }

func (p injectedPort) JoinsTexts() bool {
	return slices.ContainsFunc(p.Methods, func(m injectedMethod) bool {
		return strings.Contains(m.Failure, "strings.") || slices.ContainsFunc(m.Others, func(e injectedError) bool { return strings.Contains(e.Go, "strings.") })
	})
}

func (w *writer) injectInto(port injectedPort) {
	port.Header, port.Var = header, goname.Unexported(port.Port)

	if len(port.Imports) == 0 && slices.ContainsFunc(port.Methods, func(m injectedMethod) bool { return strings.Contains(m.Signature, w.typesPackage()+".") }) {
		port.Imports = append(port.Imports, w.packageOf(w.typesPlace()))
	}

	if slices.ContainsFunc(port.Methods, func(m injectedMethod) bool { return strings.Contains(m.Signature, typeOfEvents) }) {
		port.Imports = append(port.Imports, w.packageOf(eventStreamPlace))
	}

	port.Imports = append(port.Imports, w.packageOf(injectionPlace))
	w.injected = append(w.injected, port)
}

func (w *writer) addInjection(wiring program.Wiring) error {
	if wiring.InjectErrors == nil {
		w.injected = nil

		return nil
	}

	if len(w.injected) == 0 {
		return refusal.In(refusal.Wiring, errors.New("the wiring holds injectErrors, and no port of this program can fail on request, remove the key"), "injectErrors")
	}

	slices.SortStableFunc(w.injected, func(a, b injectedPort) int { return a.order - b.order })

	for _, port := range w.injected {
		if err := w.render(path.Join(port.Place, filePrefix+rustname.Snake(port.Port)+"_injected.go"), "injected_port.go.tmpl", port); err != nil {
			return err
		}
	}

	notValid := controllers.RequestNotValid.Name
	view := map[string]any{
		"Header": header, "Ports": w.injected, "Injection": w.packageOf(injectionPlace),
		"TypeOfNotValid": controllers.PlaceOfOwnTypes + notValid, "TitleOfNotValid": controllers.TitleOf(notValid), "ContentTypeOfAnError": controllers.ContentTypeOfAnError,
	}
	if err := w.render(path.Join(injectionPlace, filePrefix+"injection.go"), "injection.go.tmpl", view); err != nil {
		return err
	}

	if !slices.ContainsFunc(w.drivers, func(driver cellmanifest.Driver) bool { return driver.Wraps }) {
		return nil
	}

	return w.render(path.Join(injectionDriver, filePrefix+"injection.go"), "injection_driver.go.tmpl", view)
}

func (w *writer) namesOfInjectedPorts() []string {
	names := make([]string, 0, len(w.injected))
	for _, port := range w.injected {
		names = append(names, port.Port)
	}

	return names
}

func (w *writer) injectionOf(keys []configgen.Key, isOfACommand bool, imports map[string]bool) *mainInjection {
	at := slices.IndexFunc(keys, func(key configgen.Key) bool { return goname.Exported(key.Name) == "InjectErrors" })
	if at == -1 || len(w.injected) == 0 {
		return nil
	}

	imports[w.packageOf(injectionPlace)] = true

	return &mainInjection{Binary: w.binary, Variable: keys[at].Env, IsOfACommand: isOfACommand}
}

func (w *writer) injectIntoStore(v storeView) {
	failed := func(failure, subject string) string {
		return v.Var + "Failed(" + v.Port + failure + ", " + subject + ", " + injectedCause + ")"
	}
	key := v.KeyArgument + " string"
	missing := injectedError{Name: "missing", Go: v.Var + "IsMissing(" + v.KeyArgument + ")"}
	put := injectedMethod{Failure: failed("Put", "row."+v.KeyField)}
	put.Signature = "Put(ctx context.Context, row " + v.Held + ") error"

	if at := slices.IndexFunc(v.Lookups, func(l lookupView) bool { return !l.Page }); at != -1 {
		put.Others = []injectedError{{Name: "duplicate", Go: v.Var + "IsDuplicate(" + configgen.Quote(v.Lookups[at].By) + ", " + v.Lookups[at].Shown("row.") + ")"}}
	}

	port := injectedPort{Port: v.Port, Package: storePackage, Place: storePlace, IsStore: true, order: orderOfStores, Methods: []injectedMethod{put}}

	if v.HasSecret {
		update := put
		update.Signature = "Update(ctx context.Context, row " + v.Row + ") error"
		update.Others = append(slices.Clone(put.Others), injectedError{Name: missing.Name, Go: v.Var + "IsMissing(row." + v.KeyField + ")"})
		port.Methods = append(port.Methods, update)
	}

	port.Methods = append(port.Methods,
		injectedMethod{readingMethod: readingMethod{Signature: "Get(ctx context.Context, " + key + ") (*" + v.Row + ", error)"}, Failure: failed("Get", v.KeyArgument)},
		injectedMethod{readingMethod: readingMethod{Signature: "Delete(ctx context.Context, " + key + ") error"}, Failure: failed("Delete", v.KeyArgument), Others: []injectedError{missing}},
	)

	for _, lookup := range v.Lookups {
		port.Methods = append(port.Methods, injectedMethod{
			readingMethod: readingMethod{Signature: lookup.Signature()}, Failure: lookup.failedBecauseOf(injectedCause, v.Port, v.Var),
		})
	}

	w.injectInto(port)
}

func (w *writer) injectIntoFeed(v feedView) {
	failed := func(failure string) string {
		return "&" + v.Port + "Error{Failure: " + v.Port + failure + ", Subject: key, Cause: " + injectedCause + "}"
	}

	w.injectInto(injectedPort{
		Port: v.Port, Package: v.Package, Place: adapterPlace(v.Port), order: orderOfStores,
		Methods: []injectedMethod{
			{readingMethod: readingMethod{Signature: v.Subscribe()}, Failure: failed("Subscribe")},
			{readingMethod: readingMethod{Signature: "Publish(ctx context.Context, key string, event " + v.Event + ") error"}, Failure: failed("Publish")},
		},
	})
}

func (w *writer) injectIntoKind(declared portkinds.Port) {
	if declared.Error == "" {
		return
	}

	port := injectedPort{Port: declared.Name, Package: adapterPackage(declared.Name), Place: adapterPlace(declared.Name), order: orderOfKinds}
	if declared.Name == crateports.TicketVerifierPort {
		port.order = orderOfTheLogin
	}

	for _, signature := range declared.GoSignatures(w.typesPackage()) {
		method := injectedMethod{readingMethod: readingMethod{Signature: signature}}
		failed := "&" + declared.Error + "{Method: " + configgen.Quote(method.Name()) + ", "
		method.Failure = failed + "Cause: " + injectedCause + "}"
		method.Others = []injectedError{{Name: "refused", Go: failed + "Refusal: " + injectedText + "}"}}
		port.Methods = append(port.Methods, method)
	}

	w.injectInto(port)
}

func (w *writer) injectIntoConcrete(view concreteView) {
	port := injectedPort{Port: view.Port, Package: view.Package, Place: adapterPlace(view.Port), order: orderOfConcretePorts}
	for _, method := range view.Methods {
		port.Methods = append(port.Methods, injectedMethod{readingMethod: readingMethod{Signature: method.Signature()}, Failure: injectedCause})
	}

	w.injectInto(port)
}

func (w *writer) injectIntoClient(declared cellmanifest.Port, messages, imported string) {
	port := injectedPort{
		Port: declared.Trait, Package: adapterPackage(declared.Trait), Place: adapterPlace(declared.Trait), Imports: []string{imported}, order: orderOfClients,
	}

	for _, rpc := range declared.Rpcs {
		failed := func(failure, more string) string {
			return "&" + declared.Trait + "Error{Failure: " + declared.Trait + failure + ", Operation: " + configgen.Quote(rpc.Name) + ", Message: " + injectedText + ", " + more + "}"
		}

		port.Methods = append(port.Methods, injectedMethod{
			readingMethod: methodOfRpc(rpc, messages), Failure: failed("Runtime", "Cause: "+injectedCause), Refusal: failed("Refused", "ErrorType: name"),
		})
	}

	w.injectInto(port)
}
