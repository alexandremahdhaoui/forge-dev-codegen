package crateports

import (
	"fmt"
	"sort"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/grpcrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/taxonomy"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const ClientAdapterKind = "client"

const structLiteralWidth = 18

var clientBlockKeys = []string{"port", "rpc", "request", "reply"}

type RootPort struct {
	Adapters []string
	Client   *ClientDecl
}

type ClientDecl struct {
	Port    string
	Rpc     string
	Request map[string]string
	Reply   map[string]string
}

type Source struct {
	Name string
	Type string
	Expr string
}

type Assign struct {
	Field string
	Expr  string
}

type ClientCall struct {
	Port    cellmanifest.Port
	Rpc     cellmanifest.Rpc
	Request []Assign
}

type ClientShape struct {
	Implements string
	Struct     string
	Config     string
	Uses       []string
	Signature  string
	Call       ClientCall
	OkBinding  string
	Success    string
	Refused    string
	Failed     string
}

func clientRefusal(owner, format string, args ...any) error {
	return fmt.Errorf("declaring the client adapter of %s: "+format, append([]any{owner}, args...)...)
}

func ReadClientBlock(owner string, raw any) (*ClientDecl, error) {
	fields, ok := raw.(map[string]interface{})
	if !ok {
		return nil, clientRefusal(owner, "the client block is an object naming %s, not %v", strings.Join(clientBlockKeys, ", "), raw)
	}

	for _, key := range sortedKeys(fields) {
		if !contains(clientBlockKeys, key) {
			return nil, clientRefusal(owner, "the client block carries key %q, a client block carries %s", key, strings.Join(clientBlockKeys, ", "))
		}
	}

	decl := &ClientDecl{}

	var err error

	if decl.Port, err = blockString(owner, fields, "port"); err != nil {
		return nil, err
	}

	if decl.Rpc, err = blockString(owner, fields, "rpc"); err != nil {
		return nil, err
	}

	if decl.Request, err = blockMapping(owner, fields, "request"); err != nil {
		return nil, err
	}

	if decl.Reply, err = blockMapping(owner, fields, "reply"); err != nil {
		return nil, err
	}

	return decl, nil
}

func blockString(owner string, fields map[string]interface{}, key string) (string, error) {
	raw, spelled := fields[key]
	if !spelled {
		return "", nil
	}

	value, ok := raw.(string)
	if !ok {
		return "", clientRefusal(owner, "%s is a name, not %v", key, raw)
	}

	return value, nil
}

func blockMapping(owner string, fields map[string]interface{}, key string) (map[string]string, error) {
	raw, spelled := fields[key]
	if !spelled {
		return nil, nil
	}

	entries, ok := raw.(map[string]interface{})
	if !ok {
		return nil, clientRefusal(owner, "%s maps a field to a field, not %v", key, raw)
	}

	out := map[string]string{}

	for name, value := range entries {
		text, ok := value.(string)
		if !ok {
			return nil, clientRefusal(owner, "%s maps %q to a field name, not %v", key, name, value)
		}

		out[name] = text
	}

	return out, nil
}

func CheckClientKinds(owner string, kinds []string, decl *ClientDecl) error {
	named := contains(kinds, ClientAdapterKind)

	if named && decl == nil {
		return clientRefusal(owner, "adapters names client and no client block is declared, client names the port, the rpc and the request mapping")
	}

	if !named && decl != nil {
		return clientRefusal(owner, "it declares a client block and adapters names no client")
	}

	return nil
}

func ResolveClient(owner string, decl ClientDecl, provided []cellmanifest.Port, sources []Source) (ClientCall, error) {
	port, found := portNamed(provided, decl.Port)
	if !found {
		return ClientCall{}, clientRefusal(owner, "port %q is provided by no cell, the cells provide %s", decl.Port, list(portTraits(provided)))
	}

	rpc, served := port.Rpc(decl.Rpc)
	if !served {
		return ClientCall{}, clientRefusal(owner, "port %q serves no rpc %q, it serves %s", decl.Port, decl.Rpc, list(port.RpcNames()))
	}

	request, err := mapRequest(owner, decl, rpc.Request, sources)
	if err != nil {
		return ClientCall{}, err
	}

	return ClientCall{Port: port, Rpc: rpc, Request: request}, nil
}

func mapRequest(owner string, decl ClientDecl, message cellmanifest.Message, sources []Source) ([]Assign, error) {
	declared := fieldNames(message)

	for _, field := range sortedKeys(decl.Request) {
		if !contains(declared, field) {
			return nil, clientRefusal(owner, "request field %q is not a field of %s, which declares %s", field, message.Type, list(declared))
		}
	}

	assigns := make([]Assign, 0, len(message.Fields))

	for _, field := range message.Fields {
		sourceName, mapped := decl.Request[field.Name]
		if !mapped {
			return nil, clientRefusal(owner, "request field %q of %s is not mapped, every request field names its source", field.Name, message.Type)
		}

		source, known := sourceNamed(sources, sourceName)
		if !known {
			return nil, clientRefusal(owner, "request field %q maps source %q, the sources are %s", field.Name, sourceName, list(sourceNames(sources)))
		}

		fieldType := FieldType(field, message.Module)
		if fieldType != source.Type {
			return nil, clientRefusal(owner, "request field %q is a %s and its source %q is a %s", field.Name, fieldType, sourceName, source.Type)
		}

		assigns = append(assigns, Assign{Field: rustname.RustIdent(field.Name), Expr: source.Expr})
	}

	return assigns, nil
}

func ResolveSubject(owner string, decl ClientDecl, reply cellmanifest.Message) ([]Assign, error) {
	subjectFields := SubjectFields()
	subjectNames := sourceNames(subjectFields)

	for _, field := range sortedKeys(decl.Reply) {
		if !contains(subjectNames, field) {
			return nil, clientRefusal(owner, "reply maps Subject field %q, which Subject does not declare, Subject declares %s", field, list(subjectNames))
		}
	}

	assigns := make([]Assign, 0, len(subjectFields))

	for _, subjectField := range subjectFields {
		replyName, mapped := decl.Reply[subjectField.Name]
		if !mapped {
			return nil, clientRefusal(owner, "Subject field %q is not mapped from the reply, every Subject field names a reply field", subjectField.Name)
		}

		replyField, found := fieldNamed(reply, replyName)
		if !found {
			return nil, clientRefusal(owner, "reply field %q is not a field of %s, which declares %s", replyName, reply.Type, list(fieldNames(reply)))
		}

		replyType := FieldType(replyField, reply.Module)
		if replyType != subjectField.Type {
			return nil, clientRefusal(owner, "Subject field %q is a %s and its reply field %q is a %s", subjectField.Name, subjectField.Type, replyName, replyType)
		}

		assigns = append(assigns, Assign{Field: subjectField.Name, Expr: "reply." + rustname.RustIdent(replyName)})
	}

	return assigns, nil
}

func RefuseGateReply(owner string, decl ClientDecl) error {
	if decl.Reply == nil {
		return nil
	}

	return clientRefusal(owner, "it declares a reply mapping, the gate hands the whole reply to the controller as its grant")
}

func SubjectFields() []Source {
	return []Source{{Name: "id", Type: "String"}}
}

func FieldType(field cellmanifest.Field, module string) string {
	element := grpcrust.ScalarRustType(field.Scalar)

	if field.Kind == cellmanifest.FieldKindMessage {
		element = module + "::" + rustname.Pascal(field.Message)

		if !field.Repeated {
			return "Option<" + element + ">"
		}
	}

	if field.Repeated {
		return "Vec<" + element + ">"
	}

	return element
}

func OwnedExpr(rustType, expr string) string {
	if rustType == "String" || rustType == "Vec<u8>" {
		return expr + ".clone()"
	}

	return expr
}

func ClientUse(module, item string) string {
	return "crate::" + module + "::" + item
}

func StructLiteral(name string, fields []string, indent string) string {
	if len(fields) == 0 {
		return name + " {}"
	}

	body := strings.Join(fields, ", ")
	if len(body) <= structLiteralWidth {
		return name + " { " + body + " }"
	}

	inner := indent + "    "

	return name + " {\n" + inner + strings.Join(fields, ",\n"+inner) + ",\n" + indent + "}"
}

func AssignFields(assigns []Assign) []string {
	out := make([]string, 0, len(assigns))

	for _, assign := range assigns {
		if assign.Field == assign.Expr {
			out = append(out, assign.Field)

			continue
		}

		out = append(out, assign.Field+": "+assign.Expr)
	}

	return out
}

func TicketVerifierClientShape(shape Secret, call ClientCall, subject []Assign) ClientShape {
	return ClientShape{
		Implements: shape.Trait,
		Struct:     shape.Trait + "Client",
		Config:     shape.Trait + "ClientConfig",
		Uses: []string{
			ClientUse(shape.SuccessModule, shape.Success),
			ClientUse("port::"+shape.Snake, shape.Trait),
			ClientUse("port::"+shape.Snake, shape.Error),
		},
		Signature: "fn " + shape.Method + "(&self, token: &str) -> Result<" + shape.Success + ", " + shape.Error + "> {",
		Call:      call,
		OkBinding: "reply",
		Success:   "Ok(" + StructLiteral(shape.Success, AssignFields(subject), "            ") + ")",
		Refused:   "Err(" + shape.Error + "::Refused { reason })",
		Failed:    "Err(" + StructLiteral(shape.Error+"::Verify", []string{"source: Box::new(error)"}, "            ") + ")",
	}
}

func TicketVerifierSources() []Source {
	return []Source{{Name: "token", Type: "String", Expr: "token.to_string()"}}
}

func ClientModule(trait string) string {
	return rustname.Snake(trait) + "_client"
}

func ClientFile(trait string) string {
	return "zz_generated_" + ClientModule(trait) + ".rs"
}

func ClientSource(shape ClientShape, header string) string {
	call := shape.Call
	portField := rustname.Snake(call.Port.Trait)
	portError := call.Port.Trait + "Error"

	uses := append([]string{}, shape.Uses...)
	uses = append(uses,
		ClientUse(call.Port.Module, call.Port.Trait),
		ClientUse(call.Port.Module, portError),
		ClientUse(call.Rpc.Request.Module, call.Rpc.Request.Type),
	)
	sort.Strings(uses)

	var b strings.Builder

	b.WriteString(header + "\n\nuse std::sync::Arc;\n\n")

	for _, use := range uses {
		b.WriteString("use " + use + ";\n")
	}

	portType := "Arc<dyn " + call.Port.Trait + " + Send + Sync>"

	b.WriteString("\npub struct " + shape.Config + " {}\n\n")
	b.WriteString("pub struct " + shape.Struct + " {\n    " + portField + ": " + portType + ",\n}\n\n")
	b.WriteString("impl " + shape.Struct + " {\n")
	b.WriteString("    pub fn new(\n        config: " + shape.Config + ",\n        " + portField + ": " + portType + ",\n    ) -> Self {\n")
	b.WriteString("        let " + shape.Config + " {} = config;\n\n")
	b.WriteString("        " + StructLiteral("Self", []string{portField}, "        ") + "\n    }\n}\n\n")
	b.WriteString("impl " + shape.Implements + " for " + shape.Struct + " {\n")
	b.WriteString("    " + shape.Signature + "\n")
	b.WriteString("        let request = " + StructLiteral(call.Rpc.Request.Type, AssignFields(call.Request), "        ") + ";\n\n")
	b.WriteString("        let answer = self." + portField + "." + rustname.Snake(call.Rpc.Name) + "(request);\n\n")
	b.WriteString("        match answer.map_err(reason_of) {\n")
	b.WriteString("            Ok(" + shape.OkBinding + ") => " + shape.Success + ",\n")
	b.WriteString("            Err(Ok(reason)) => " + shape.Refused + ",\n")
	b.WriteString("            Err(Err(error)) => " + shape.Failed + ",\n")
	b.WriteString("        }\n    }\n}\n\n")
	b.WriteString("fn reason_of(error: " + portError + ") -> Result<String, " + portError + "> {\n")
	b.WriteString("    match error {\n")
	b.WriteString("        " + portError + "::" + taxonomy.Runtime("").Variant + " { .. } => Err(error),\n")

	for i, member := range taxonomy.Detailed("") {
		prefix := "        | "
		if i == 0 {
			prefix = "        "
		}

		b.WriteString(prefix + portError + "::" + member.Variant + " { message, .. }")

		if i < len(taxonomy.Detailed(""))-1 {
			b.WriteString("\n")
		}
	}

	b.WriteString(" => Ok(message),\n    }\n}\n")

	return b.String()
}

func portNamed(ports []cellmanifest.Port, trait string) (cellmanifest.Port, bool) {
	for _, port := range ports {
		if port.Trait == trait {
			return port, true
		}
	}

	return cellmanifest.Port{}, false
}

func portTraits(ports []cellmanifest.Port) []string {
	out := make([]string, 0, len(ports))
	for _, port := range ports {
		out = append(out, port.Trait)
	}

	sort.Strings(out)

	return out
}

func fieldNames(message cellmanifest.Message) []string {
	out := make([]string, 0, len(message.Fields))
	for _, f := range message.Fields {
		out = append(out, f.Name)
	}

	return out
}

func fieldNamed(message cellmanifest.Message, name string) (cellmanifest.Field, bool) {
	for _, f := range message.Fields {
		if f.Name == name {
			return f, true
		}
	}

	return cellmanifest.Field{}, false
}

func sourceNamed(sources []Source, name string) (Source, bool) {
	for _, s := range sources {
		if s.Name == name {
			return s, true
		}
	}

	return Source{}, false
}

func sourceNames(sources []Source) []string {
	out := make([]string, 0, len(sources))
	for _, s := range sources {
		out = append(out, s.Name)
	}

	return out
}

func contains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}

	return false
}

func list(values []string) string {
	if len(values) == 0 {
		return "none"
	}

	return strings.Join(values, ", ")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}

	sort.Strings(keys)

	return keys
}
