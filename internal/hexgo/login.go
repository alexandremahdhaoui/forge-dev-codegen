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
	"fmt"
	"path"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/crateports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type loginClientView struct {
	Header            string
	Types             string
	Messages          string
	Subject           string
	Request           string
	Reply             string
	Asked             []assignment
	Answered          []assignment
	Unavailable       string
	NotAboutTheTicket []string
}

func (w *writer) addLogin() error {
	login := w.spec.Login
	if login == nil {
		return nil
	}

	ofTheTable := slices.DeleteFunc(slices.Clone(login.Adapters), func(kind string) bool { return kind == crateports.ClientAdapterKind })

	verifier, err := crateports.TicketVerifier(portkinds.Go, ofTheTable)
	if err != nil {
		return fmt.Errorf("login: %w", err)
	}

	if err := w.addKindPort(verifier); err != nil {
		return fmt.Errorf("login: %w", err)
	}

	if login.Client != nil {
		if err := w.addLoginClient(*login.Client); err != nil {
			return refusal.In(refusal.Controllers, refusal.At(fmt.Errorf("login: %w", err), "login", "spec", "client"))
		}
	}

	return w.render(path.Join(controllerPlace(controllers.Authentication), filePrefix+"controller.go"), "authentication.go.tmpl", map[string]string{
		"Header": header, "Types": w.packageOf(w.typesPlace()), "Subject": w.typesPackage(), "Verifier": w.packageOf(adapterPlace(crateports.TicketVerifierPort)),
		"Unauthorized": w.fieldsOf(controllers.Unauthorized),
	})
}

func (w *writer) addLoginClient(declared crateports.ClientDecl) error {
	const trait = crateports.TicketVerifierPort

	clients := slices.DeleteFunc(slices.Clone(w.ports), func(p cellmanifest.Port) bool { return len(p.Rpcs) == 0 })

	call, err := crateports.ResolveClient(trait, declared, clients, crateports.TicketVerifierSources())
	if err != nil {
		return err
	}

	if _, err := crateports.ResolveSubject(trait, declared, call.Rpc.Reply); err != nil {
		return err
	}

	messages := goname.Word(call.Port.Trait) + "types"
	view := loginClientView{
		Header: header, Types: w.packageOf(w.typesPlace()), Messages: w.packageOf(path.Join("internal/types", messages)), Subject: w.typesPackage(),
		Request: messages + "." + call.Rpc.Request.Type, Reply: messages + "." + call.Rpc.Reply.Type,
		Unavailable: controllers.ServiceUnavailable.Name, NotAboutTheTicket: controllers.ErrorsNotAboutTheTicket(),
	}

	for _, field := range call.Rpc.Request.Fields {
		view.Asked = append(view.Asked, assignment{Name: goname.Exported(field.Name), Value: "offered"})
	}

	for _, field := range crateports.SubjectFields() {
		view.Answered = append(view.Answered, assignment{Name: goname.Exported(field.Name), Value: "reply." + goname.Exported(declared.Reply[field.Name])})
	}

	if err := w.render(path.Join(adapterPlace(trait), filePrefix+crateports.ClientAdapterKind+".go"), "login_client.go.tmpl", view); err != nil {
		return err
	}

	w.provide(adapterPackage(trait), cellmanifest.Adapter{
		Name: rustname.AdapterName(trait, crateports.ClientAdapterKind), Type: goname.Exported(crateports.ClientAdapterKind), Module: "adapter",
		Implements: trait, Ports: []string{call.Port.Trait}, Rpc: call.Rpc.Name, Fallible: true,
	})

	return nil
}
