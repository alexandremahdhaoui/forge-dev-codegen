package crateports

import (
	"fmt"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layoutports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
)

const (
	ticketVerifierKind    = "verifyToken"
	ticketVerifierSubject = "subject"
	ticketVerifierMethod  = "verify"
	ticketVerifierError   = TicketVerifierPort + "Error"
)

func TicketVerifier(adapters []string) (portkinds.Port, error) {
	kinds, err := portkinds.Embedded()
	if err != nil {
		return portkinds.Port{}, fmt.Errorf("reading the port kinds: %w", err)
	}

	subject := portkinds.Schema{Name: SubjectType}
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

	return resolve(portkinds.Rust, spec, nil, map[string]portkinds.Schema{SubjectType: subject})
}

func TicketVerifierClientShape(call ClientCall, subject []Assign) ClientShape {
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
		Success:   "Ok(" + StructLiteral(SubjectType, AssignFields(subject), "            ") + ")",
		Refused:   ticketVerifierFailure("Refused", "reason"),
		Failed:    ticketVerifierFailure("Call", "source: Box::new(error)"),
	}
}

func ticketVerifierFailure(variant, field string) string {
	fields := []string{`method: "` + ticketVerifierMethod + `".to_string()`, field}

	return "Err(" + StructLiteral(ticketVerifierError+"::"+variant, fields, "            ") + ")"
}

func TicketVerifierSources() []Source {
	return []Source{{Name: "token", Type: "String", Expr: "token.to_string()"}}
}
