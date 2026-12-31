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

package crateports

import (
	"fmt"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layoutports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
)

const (
	ticketVerifierKind    = "verifyToken"
	ticketVerifierSubject = "subject"
	ticketVerifierMethod  = "verify"
	ticketVerifierError   = TicketVerifierPort + "Error"
)

func TicketVerifier(language string, adapters []string) (portkinds.Port, error) {
	kinds, err := portkinds.Embedded()
	if err != nil {
		return portkinds.Port{}, fmt.Errorf("reading the port kinds: %w", err)
	}

	subject := portkinds.Schema{Name: SubjectType, NamesAUser: true}
	for _, field := range SubjectFields() {
		subject.Properties = append(subject.Properties, portkinds.Property{Name: field.Name, Field: field.Name, Type: "string"})
	}

	spec := layoutports.Spec{
		Name:     TicketVerifierPort,
		Kind:     ticketVerifierKind,
		Adapters: &adapters,
		Settings: map[string]interface{}{ticketVerifierSubject: SubjectType},
	}

	resolve := kinds.Resolve
	if len(adapters) == 0 {
		resolve = kinds.ResolvePort
	}

	return resolve(language, spec, nil, map[string]portkinds.Schema{SubjectType: subject})
}

type LoginServerErrors struct {
	Unavailable       string
	NotAboutTheTicket []string
}

func TicketVerifierClientShape(call ClientCall, declared ClientDecl, subject []Assign, errors LoginServerErrors) ClientShape {
	place := "the field " + declared.Reply[IDOfTheUser] + " in the answer of " + declared.Rpc + " of " + declared.Port
	checked := fmt.Sprintf(`%s
                .with_a_uuid(%q)
                .map_err(|source| %s::Call {
                    method: "%s".to_string(),
                    source: Box::new(source),
                })`, StructLiteral(SubjectType, AssignFields(subject), "            "), place, ticketVerifierError, ticketVerifierMethod)

	return ClientShape{
		Implements: TicketVerifierPort,
		Struct:     TicketVerifierPort + "Client",
		Config:     TicketVerifierPort + "ClientConfig",
		Uses: []string{
			ClientUse(SubjectModule, SubjectType),
			ClientUse(TicketVerifierModule, TicketVerifierPort),
			ClientUse(TicketVerifierModule, ticketVerifierError),
		},
		Signature: "fn " + ticketVerifierMethod + "(&self, token: &str) -> Result<" + SubjectType + ", " + ticketVerifierError + "> {",
		Call:      call,
		OkBinding: "reply",
		Success:   checked,
		FailureOf: failureOf(call.Port.Trait+"Error", errors),
	}
}

func failureOf(portError string, errors LoginServerErrors) string {
	notAboutTheTicket := make([]string, 0, len(errors.NotAboutTheTicket))
	for _, errorType := range errors.NotAboutTheTicket {
		notAboutTheTicket = append(notAboutTheTicket, fmt.Sprintf("    %q,\n", errorType))
	}

	return fmt.Sprintf(`const NOT_ABOUT_THE_TICKET: &[&str] = &[
%[1]s];

fn failure_of(error: %[2]s) -> %[3]s {
    let method = "%[4]s".to_string();

    match &error {
        %[2]s::Refused { error_type, .. } if error_type == %[5]q => %[3]s::Unavailable {
            method,
            reason: "the login server is not available, try again",
            source: Box::new(error),
        },
        %[2]s::Refused { error_type, message, .. } if !NOT_ABOUT_THE_TICKET.contains(&error_type.as_str()) => {
            %[3]s::Refused {
                method,
                reason: message.clone(),
            }
        }
        _ => %[3]s::Call {
            method,
            source: Box::new(error),
        },
    }
}
`, strings.Join(notAboutTheTicket, ""), portError, ticketVerifierError, ticketVerifierMethod, errors.Unavailable)
}

func TicketVerifierSources() []Source {
	return []Source{{Name: "token", Type: "String", Expr: "token.to_string()"}}
}
