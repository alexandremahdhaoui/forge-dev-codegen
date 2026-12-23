// Copyright 2024 Alexandre Mahdhaoui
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

package vectorsrust

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/grpcrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/udprust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const datagramOperationPrefix = "udp_"

const sessionIDField = "sessionId"

const sessionIDLength = 16

const droppedTimeoutMs = 300

const pushTimeoutMs = 2000

const tickIntervalMs = 10

const (
	gateAdmit  = "admit"
	gateRefuse = "refuse"
)

const (
	sessionRegistered = "registered"
	sessionUnknown    = "unknown"
)

const (
	kindReply       = "reply"
	kindDropped     = "dropped"
	kindReconnect   = "reconnect"
	kindPush        = "push"
	kindRequestPush = "request_push"
)

const drawIdent = "drawn"

type datagramRpc struct {
	Name    string
	Ident   string
	Pascal  string
	Request grpcrust.Message
	Reply   grpcrust.Message
	Silent  bool
	Hello   bool
	Push    bool
}

type datagramService struct {
	Pascal      string
	Snake       string
	Cell        string
	ClientTrait string
	Session     bool
	Hello       datagramRpc
	Rpcs        map[string]datagramRpc
	Messages    map[string]grpcrust.Message
	Grant       *grantView
}

func (s *datagramService) scope() scope {
	return scope{messages: s.Messages, reserved: []string{sessionIDField}}
}

type datagramMockOp struct {
	Ident   string
	Request string
	Reply   string
	Grant   string
}

type datagramServiceView struct {
	Pascal          string
	Snake           string
	Cell            string
	ClientTrait     string
	ClientStruct    string
	DriverStruct    string
	ControllerVar   string
	Ops             []datagramMockOp
	TypeImports     []string
	Session         bool
	HelloIdent      string
	HelloRequest    string
	HelloReply      string
	HelloSilent     bool
	GateTrait       string
	GateError       string
	SessionImpl     string
	SessionPorts    string
	BroadcastStruct string
	BroadcastConfig string
	PeerTableTrait  string
	PeerTableStruct string
	PeerTableConfig string
	TickStruct      string
	TickConfig      string
	PushEnum        string
	PushModule      string
	ControllerError string
}

type datagramTestView struct {
	Name                string
	Kind                string
	Session             bool
	ServicePascal       string
	ServiceSnake        string
	ControllerVar       string
	ControllerError     string
	ExpectMethod        string
	RpcPascal           string
	RequestLiteral      string
	ReplyLiteral        string
	ExpectedLiteral     string
	SessionLiteral      string
	SessionLiterals     []string
	HelloLiteral        string
	HelloIdent          string
	HelloReply          string
	GateAdmits          bool
	GateAdmission       string
	HelloArgs           string
	ExpectArgs          string
	GrantAssert         bool
	GrantLiteral        string
	Registered          bool
	IsHello             bool
	Silent              bool
	Seeded              bool
	SeedLiteral         string
	AskingIndex         int
	PushVariant         string
	PushLiteral         string
	ExpectedPushLiteral string
	PushEnum            string
	ClientStruct        string
	ClientConfig        string
	DriverStruct        string
	DriverConfig        string
	TimeoutMs           int
	TickIntervalMs      int
	ClientMethod        string
	Cell                string
}

func readDatagramService(proto []byte, cell, hello string, push []string) (*datagramService, error) {
	if len(proto) == 0 {
		return nil, nil
	}

	spec, err := grpcrust.Parse(proto)
	if err != nil {
		return nil, err
	}

	if err := udprust.RefuseRepeatedFields(spec); err != nil {
		return nil, fmt.Errorf("reading the datagram proto: %w", err)
	}

	if len(spec.Services) != 1 {
		return nil, fmt.Errorf("reading the datagram proto: it must declare exactly one service, got %d", len(spec.Services))
	}

	if _, err := udprust.SchemaVersion(spec.Package); err != nil {
		return nil, err
	}

	svc := spec.Services[0]

	if err := checkSessionNames(svc, hello, push); err != nil {
		return nil, err
	}

	byHash := map[uint8]string{}
	rpcs := map[string]datagramRpc{}

	out := &datagramService{
		Pascal:      rustname.Pascal(svc.Name),
		Snake:       rustname.Snake(svc.Name),
		Cell:        cell,
		ClientTrait: rustname.Pascal(svc.Name) + "Client",
		Session:     hello != "",
		Rpcs:        rpcs,
		Messages:    messagesByName(spec),
	}

	for _, r := range svc.Rpcs {
		fullMethod := spec.Package + "." + svc.Name + "/" + r.Name
		hash := udprust.FunctionHash(fullMethod)

		if other, taken := byHash[hash]; taken {
			return nil, fmt.Errorf("hashing the methods of service %q: %s and %s both fold to the function hash %d, rename one of them", svc.Name, other, fullMethod, hash)
		}

		byHash[hash] = fullMethod

		request, err := messageNamed(spec, r.Request)
		if err != nil {
			return nil, err
		}

		reply, err := messageNamed(spec, r.Response)
		if err != nil {
			return nil, err
		}

		rpc := datagramRpc{
			Name:    r.Name,
			Ident:   rustname.RustIdent(r.Name),
			Pascal:  rustname.Pascal(r.Name),
			Request: request,
			Reply:   reply,
			Silent:  rustname.Pascal(r.Response) == udprust.NothingMessage,
			Hello:   hello != "" && r.Name == hello,
			Push:    contains(push, r.Name),
		}

		if rpc.Hello {
			out.Hello = rpc
		}

		rpcs[datagramOperationPrefix+rustname.Snake(r.Name)] = rpc
	}

	return out, nil
}

func checkSessionNames(svc grpcrust.Service, hello string, push []string) error {
	names := map[string]bool{}
	for _, r := range svc.Rpcs {
		names[r.Name] = true
	}

	if hello != "" && !names[hello] {
		return fmt.Errorf("naming the hello rpc: %q is not an rpc of service %q", hello, svc.Name)
	}

	for _, name := range push {
		if !names[name] {
			return fmt.Errorf("naming the push rpcs: %q is not an rpc of service %q", name, svc.Name)
		}

		if name == hello {
			return fmt.Errorf("naming the push rpcs: %q is the hello rpc", name)
		}
	}

	if len(push) > 0 && hello == "" {
		return fmt.Errorf("naming the push rpcs: %s pushed and no layout.hello named", strings.Join(push, ", "))
	}

	return nil
}

func contains(names []string, name string) bool {
	for _, n := range names {
		if n == name {
			return true
		}
	}

	return false
}

func messagesByName(spec *grpcrust.Spec) map[string]grpcrust.Message {
	out := map[string]grpcrust.Message{}
	for _, m := range spec.Messages {
		out[m.Name] = m
	}

	return out
}

func messageNamed(spec *grpcrust.Spec, name string) (grpcrust.Message, error) {
	for _, m := range spec.Messages {
		if m.Name == name {
			return m, nil
		}
	}

	return grpcrust.Message{}, fmt.Errorf("reading the datagram proto: message %q is not defined", name)
}

func buildDatagramServiceView(svc *datagramService) datagramServiceView {
	view := datagramServiceView{
		Pascal:          svc.Pascal,
		Snake:           svc.Snake,
		Cell:            svc.Cell,
		ClientTrait:     svc.ClientTrait,
		ClientStruct:    svc.Pascal + "UdpClient",
		DriverStruct:    svc.Pascal + "UdpDriver",
		ControllerVar:   svc.Snake + "_controller",
		ControllerError: svc.Pascal + "ControllerError",
		Session:         svc.Session,
		GateTrait:       svc.Pascal + "SessionGate",
		GateError:       svc.Pascal + "SessionGateError",
		SessionImpl:     svc.Pascal + "SessionControllerImpl",
		SessionPorts:    svc.Pascal + "SessionControllerPorts",
		BroadcastStruct: svc.Pascal + "UdpBroadcast",
		BroadcastConfig: svc.Pascal + "UdpBroadcastConfig",
		PeerTableTrait:  svc.Pascal + "PeerTable",
		PeerTableStruct: svc.Pascal + "UdpPeerTable",
		PeerTableConfig: svc.Pascal + "UdpPeerTableConfig",
		TickStruct:      svc.Pascal + "TickDriver",
		TickConfig:      svc.Pascal + "TickDriverConfig",
		PushEnum:        svc.Pascal + "Push",
		PushModule:      svc.Snake + "_push",
	}

	if svc.Session {
		view.HelloIdent = svc.Hello.Ident
		view.HelloRequest = rustname.Pascal(svc.Hello.Request.Name)
		view.HelloReply = rustname.Pascal(svc.Hello.Reply.Name)
		view.HelloSilent = svc.Hello.Silent
	}

	types := map[string]bool{}

	for _, operation := range sortedKeys(svc.Rpcs) {
		rpc := svc.Rpcs[operation]

		if rpc.Push {
			types[rustname.Pascal(rpc.Request.Name)] = true

			continue
		}

		op := datagramMockOp{
			Ident:   rpc.Ident,
			Request: rustname.Pascal(rpc.Request.Name),
			Reply:   rustname.Pascal(rpc.Reply.Name),
		}

		if rpc.Hello && svc.Grant != nil {
			op.Grant = svc.Grant.Path
		}

		view.Ops = append(view.Ops, op)

		types[rustname.Pascal(rpc.Request.Name)] = true
		types[rustname.Pascal(rpc.Reply.Name)] = true
	}

	view.TypeImports = sortedStrings(types)

	return view
}

func buildDatagramTest(c VectorCase, svc *datagramService) (datagramTestView, error) {
	rpc, ok := svc.Rpcs[c.Operation]
	if !ok {
		return datagramTestView{}, fmt.Errorf("reading vector %q: operation %q names no rpc of %s", c.Case, c.Operation, svc.Pascal)
	}

	tv := datagramTestView{
		Name:            c.Case,
		Kind:            kindReply,
		Session:         svc.Session,
		ServicePascal:   svc.Pascal,
		ServiceSnake:    svc.Snake,
		ControllerVar:   svc.Snake + "_controller",
		ControllerError: svc.Pascal + "ControllerError",
		ExpectMethod:    "expect_" + rpc.Ident,
		RpcPascal:       rpc.Pascal,
		ClientStruct:    svc.Pascal + "UdpClient",
		ClientConfig:    svc.Pascal + "UdpClientConfig",
		DriverStruct:    svc.Pascal + "UdpDriver",
		DriverConfig:    svc.Pascal + "UdpDriverConfig",
		TimeoutMs:       udprust.DefaultTimeoutMs,
		TickIntervalMs:  tickIntervalMs,
		ClientMethod:    rpc.Ident,
		Cell:            svc.Cell,
		IsHello:         rpc.Hello,
		PushEnum:        svc.Pascal + "Push",
		GateAdmits:      true,
		HelloArgs:       "_request, _context",
		ExpectArgs:      "request, _context",
		Registered:      true,
	}

	if err := readSessionFlags(c, svc, &tv); err != nil {
		return datagramTestView{}, err
	}

	if c.IsPush() {
		return buildPushTest(c, svc, rpc, tv)
	}

	if rpc.Push {
		return datagramTestView{}, fmt.Errorf("reading vector %q: %s is a push rpc, a push case carries expectPush and no input", c.Case, rpc.Pascal)
	}

	session, err := sessionLiteral(c)
	if err != nil {
		return datagramTestView{}, err
	}

	tv.SessionLiteral = session

	request, err := messageLiteral(svc.scope(), rpc.Request, c.Input)
	if err != nil {
		return datagramTestView{}, fmt.Errorf("reading vector %q: reading input: %w", c.Case, err)
	}

	tv.RequestLiteral = request

	if c.ExpectDropped {
		tv.Kind = kindDropped
		tv.TimeoutMs = droppedTimeoutMs

		if len(c.ControllerReply) > 0 || len(c.ExpectedBody) > 0 {
			return datagramTestView{}, fmt.Errorf("reading vector %q: a dropped case expects no reply, drop controllerReply and expectedBody", c.Case)
		}

		return tv, nil
	}

	reply, err := messageLiteral(svc.scope(), rpc.Reply, c.ControllerReply)
	if err != nil {
		return datagramTestView{}, fmt.Errorf("reading vector %q: reading controllerReply: %w", c.Case, err)
	}

	expected, err := messageLiteral(svc.scope(), rpc.Reply, c.ExpectedBody)
	if err != nil {
		return datagramTestView{}, fmt.Errorf("reading vector %q: reading expectedBody: %w", c.Case, err)
	}

	tv.ReplyLiteral = reply
	tv.ExpectedLiteral = expected

	if c.Reconnect {
		if !rpc.Hello {
			return datagramTestView{}, fmt.Errorf("reading vector %q: reconnect is a hello sent again from a new address, and %s is not the hello rpc", c.Case, rpc.Pascal)
		}

		tv.Kind = kindReconnect
	}

	return tv, nil
}

func readSessionFlags(c VectorCase, svc *datagramService, tv *datagramTestView) error {
	sessionFields := c.Gate != "" || c.Session != "" || len(c.Hello) > 0 || c.Reconnect || c.ExpectDropped || c.IsPush() || len(c.Grant) > 0

	if sessionFields && !svc.Session {
		return fmt.Errorf("reading vector %q: it uses a session field and the cell names no layout.hello", c.Case)
	}

	switch c.Gate {
	case "", gateAdmit:
		tv.GateAdmits = true
	case gateRefuse:
		tv.GateAdmits = false
	default:
		return fmt.Errorf("reading vector %q: gate %q is neither %s nor %s", c.Case, c.Gate, gateAdmit, gateRefuse)
	}

	switch c.Session {
	case "", sessionRegistered:
		tv.Registered = true
	case sessionUnknown:
		tv.Registered = false
	default:
		return fmt.Errorf("reading vector %q: session %q is neither %s nor %s", c.Case, c.Session, sessionRegistered, sessionUnknown)
	}

	if !svc.Session {
		return nil
	}

	hello, err := messageLiteral(svc.scope(), svc.Hello.Request, c.Hello)
	if err != nil {
		return fmt.Errorf("reading vector %q: reading hello: %w", c.Case, err)
	}

	tv.HelloLiteral = hello
	tv.HelloIdent = svc.Hello.Ident
	tv.HelloReply = rustname.Pascal(svc.Hello.Reply.Name)

	return readGrant(c, svc, tv)
}

const refusedAdmission = `Admission::Refused { reason: "refused by vectors-rust".to_string() }`

func readGrant(c VectorCase, svc *datagramService, tv *datagramTestView) error {
	granted := len(c.Grant) > 0 && string(c.Grant) != "null"

	if granted && svc.Grant == nil {
		return fmt.Errorf("reading vector %q: grant is set and the cell gate declares no client adapter", c.Case)
	}

	if granted && !tv.GateAdmits {
		return fmt.Errorf("reading vector %q: grant is set and gate is refuse, a refused hello reaches no controller", c.Case)
	}

	if !tv.GateAdmits {
		tv.GateAdmission = refusedAdmission

		return nil
	}

	if svc.Grant == nil {
		tv.GateAdmission = "Admission::Admitted"

		return nil
	}

	if !granted {
		return fmt.Errorf("reading vector %q: the gate admits through a client adapter and the case names no grant, grant is the %s the gate hands the controller", c.Case, svc.Grant.Type)
	}

	literal, err := messageLiteral(scope{prefix: svc.Grant.Prefix}, svc.Grant.Message, c.Grant)
	if err != nil {
		return fmt.Errorf("reading vector %q: reading grant: %w", c.Case, err)
	}

	tv.GateAdmission = "Admission::Admitted { grant: " + literal + " }"
	tv.GrantLiteral = literal
	tv.HelloArgs = "_request, _context, _grant"

	if tv.IsHello {
		tv.GrantAssert = true
		tv.ExpectArgs = "request, _context, grant"
	}

	return nil
}

func pushedRpc(c VectorCase, svc *datagramService, operated datagramRpc) (datagramRpc, error) {
	if operated.Push {
		if c.ExpectPush.Rpc != "" && rustname.Pascal(c.ExpectPush.Rpc) != operated.Pascal {
			return datagramRpc{}, fmt.Errorf("reading vector %q: expectPush names rpc %q and the operation names %s", c.Case, c.ExpectPush.Rpc, operated.Pascal)
		}

		return operated, nil
	}

	if c.ExpectPush.Rpc == "" {
		return datagramRpc{}, fmt.Errorf("reading vector %q: operation %q names the inbound rpc, so expectPush needs an rpc, the server to client kind the controller answers with", c.Case, c.Operation)
	}

	for _, name := range sortedKeys(svc.Rpcs) {
		rpc := svc.Rpcs[name]
		if rpc.Push && rpc.Pascal == rustname.Pascal(c.ExpectPush.Rpc) {
			return rpc, nil
		}
	}

	return datagramRpc{}, fmt.Errorf("reading vector %q: expectPush names rpc %q and the cell does not list it under layout.push", c.Case, c.ExpectPush.Rpc)
}

func readPushSessions(c VectorCase, tv *datagramTestView) error {
	if len(c.ExpectPush.SessionIds) == 0 {
		return fmt.Errorf("reading vector %q: expectPush needs sessionIds, the registered peers the push must reach", c.Case)
	}

	for _, id := range c.ExpectPush.SessionIds {
		if len(id) != sessionIDLength {
			return fmt.Errorf("reading vector %q: expectPush sessionId %q must be %d bytes, got %d", c.Case, id, sessionIDLength, len(id))
		}

		tv.SessionLiterals = append(tv.SessionLiterals, strconv.Quote(id))
	}

	return nil
}

func readPushPayload(c VectorCase, svc *datagramService, pushed datagramRpc, tv *datagramTestView) error {
	seedExpression := ""
	seedLiteral := ""

	if c.Seed != nil {
		seedExpression = drawIdent
		seedLiteral = strconv.FormatInt(*c.Seed, 10)
	}

	sent, drawn, err := seededMessageLiteral(svc.scope(), pushed.Request, c.ExpectPush.Payload, seedExpression)
	if err != nil {
		return fmt.Errorf("reading vector %q: reading expectPush.payload: %w", c.Case, err)
	}

	expected, _, err := seededMessageLiteral(svc.scope(), pushed.Request, c.ExpectPush.Payload, seedLiteral)
	if err != nil {
		return fmt.Errorf("reading vector %q: reading expectPush.payload: %w", c.Case, err)
	}

	if c.Seed != nil && !drawn {
		return fmt.Errorf("reading vector %q: it carries a seed and no field of expectPush.payload reads %s, so the draw would reach nothing", c.Case, seedPlaceholder)
	}

	tv.PushVariant = pushed.Pascal
	tv.PushLiteral = sent
	tv.ExpectedPushLiteral = expected
	tv.Seeded = c.Seed != nil
	tv.SeedLiteral = seedLiteral

	return nil
}

func buildPushTest(c VectorCase, svc *datagramService, rpc datagramRpc, tv datagramTestView) (datagramTestView, error) {
	pushed, err := pushedRpc(c, svc, rpc)
	if err != nil {
		return datagramTestView{}, err
	}

	if err := readPushSessions(c, &tv); err != nil {
		return datagramTestView{}, err
	}

	if err := readPushPayload(c, svc, pushed, &tv); err != nil {
		return datagramTestView{}, err
	}

	tv.TimeoutMs = pushTimeoutMs

	if rpc.Push {
		if len(c.Input) > 0 && string(c.Input) != "null" {
			return datagramTestView{}, fmt.Errorf("reading vector %q: a push case on a push rpc carries no input, the server sends it on a tick", c.Case)
		}

		tv.Kind = kindPush

		return tv, nil
	}

	return buildRequestPushTest(c, svc, rpc, tv)
}

func buildRequestPushTest(c VectorCase, svc *datagramService, rpc datagramRpc, tv datagramTestView) (datagramTestView, error) {
	if rpc.Hello {
		return datagramTestView{}, fmt.Errorf("reading vector %q: the hello rpc opens the session, name an rpc a registered peer sends and let the push answer it", c.Case)
	}

	session, err := sessionLiteral(c)
	if err != nil {
		return datagramTestView{}, err
	}

	tv.SessionLiteral = session
	tv.Kind = kindRequestPush
	tv.Silent = rpc.Silent
	tv.AskingIndex = indexOf(tv.SessionLiterals, session)

	request, err := messageLiteral(svc.scope(), rpc.Request, c.Input)
	if err != nil {
		return datagramTestView{}, fmt.Errorf("reading vector %q: reading input: %w", c.Case, err)
	}

	tv.RequestLiteral = request

	if rpc.Silent {
		if len(c.ControllerReply) > 0 || len(c.ExpectedBody) > 0 {
			return datagramTestView{}, fmt.Errorf("reading vector %q: %s answers Nothing, so the push is the whole answer, drop controllerReply and expectedBody", c.Case, rpc.Pascal)
		}

		tv.ReplyLiteral = rustname.Pascal(rpc.Reply.Name) + " {}"

		return tv, nil
	}

	if len(c.ControllerReply) == 0 {
		return datagramTestView{}, fmt.Errorf("reading vector %q: %s answers %s, so the case needs controllerReply, what the mocked controller answers the caller", c.Case, rpc.Pascal, rustname.Pascal(rpc.Reply.Name))
	}

	reply, err := messageLiteral(svc.scope(), rpc.Reply, c.ControllerReply)
	if err != nil {
		return datagramTestView{}, fmt.Errorf("reading vector %q: reading controllerReply: %w", c.Case, err)
	}

	expected := reply

	if len(c.ExpectedBody) > 0 {
		expected, err = messageLiteral(svc.scope(), rpc.Reply, c.ExpectedBody)
		if err != nil {
			return datagramTestView{}, fmt.Errorf("reading vector %q: reading expectedBody: %w", c.Case, err)
		}
	}

	tv.ReplyLiteral = reply
	tv.ExpectedLiteral = expected

	return tv, nil
}

func indexOf(literals []string, wanted string) int {
	for i, literal := range literals {
		if literal == wanted {
			return i
		}
	}

	return -1
}

func sessionLiteral(c VectorCase) (string, error) {
	fields, err := parseInput(c.Input)
	if err != nil {
		return "", fmt.Errorf("reading vector %q: %w", c.Case, err)
	}

	raw, ok := fields[sessionIDField]
	if !ok {
		return "", fmt.Errorf("reading vector %q: input needs a %s, the session id the client stamps on every datagram", c.Case, sessionIDField)
	}

	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", fmt.Errorf("reading vector %q: %s must be a JSON string: %w", c.Case, sessionIDField, err)
	}

	if len(value) != sessionIDLength {
		return "", fmt.Errorf("reading vector %q: %s must be %d bytes, got %d", c.Case, sessionIDField, sessionIDLength, len(value))
	}

	return strconv.Quote(value), nil
}

type scope struct {
	messages map[string]grpcrust.Message
	prefix   string
	reserved []string
}

func (s scope) typeName(name string) string {
	pascal := rustname.Pascal(name)

	if s.prefix == "" {
		return pascal
	}

	return s.prefix + "::" + pascal
}

func (s scope) message(name string) (grpcrust.Message, bool) {
	m, ok := s.messages[name]

	return m, ok
}

func messageLiteral(sc scope, m grpcrust.Message, raw json.RawMessage) (string, error) {
	literal, _, err := seededMessageLiteral(sc, m, raw, "")

	return literal, err
}

func seededMessageLiteral(sc scope, m grpcrust.Message, raw json.RawMessage, seedExpression string) (string, bool, error) {
	return buildMessageLiteral(sc, m, raw, seedSource{expression: seedExpression, refusal: noSeedInCase}, sc.reserved)
}

type seedSource struct {
	expression string
	refusal    string
}

func (s seedSource) literal(field string) (string, error) {
	if s.expression != "" {
		return s.expression, nil
	}

	return "", fmt.Errorf("field %q reads %s and %s", field, seedPlaceholder, s.refusal)
}

func buildMessageLiteral(
	sc scope,
	m grpcrust.Message,
	raw json.RawMessage,
	seed seedSource,
	reserved []string,
) (string, bool, error) {
	if string(raw) == "null" {
		raw = nil
	}

	fields, err := parseInput(raw)
	if err != nil {
		return "", false, err
	}

	if err := checkKnownKeys(m, fields, reserved); err != nil {
		return "", false, err
	}

	parts := make([]string, 0, len(m.Fields))
	drawn := false

	for _, f := range m.Fields {
		literal, fieldDrawn, err := fieldLiteral(sc, f, fields[f.Name], seed)
		if err != nil {
			return "", false, err
		}

		drawn = drawn || fieldDrawn

		parts = append(parts, rustname.RustIdent(f.Name)+": "+literal)
	}

	name := sc.typeName(m.Name)

	if len(parts) == 0 {
		return name + " {}", drawn, nil
	}

	return name + " { " + strings.Join(parts, ", ") + " }", drawn, nil
}

func fieldLiteral(sc scope, f grpcrust.Field, raw json.RawMessage, seed seedSource) (string, bool, error) {
	if f.Repeated {
		literal, err := repeatedLiteral(sc, f, raw)

		return literal, false, err
	}

	if isSeedPlaceholder(raw) {
		literal, err := seed.literal(f.Name)

		return literal, err == nil, err
	}

	if f.Kind == grpcrust.FieldMessage {
		return nestedLiteral(sc, f, raw, seed)
	}

	literal, err := scalarLiteral(f, raw)
	if err != nil {
		return "", false, err
	}

	return literal, false, nil
}

func repeatedLiteral(sc scope, f grpcrust.Field, raw json.RawMessage) (string, error) {
	if isSeedPlaceholder(raw) {
		return "", fmt.Errorf("field %q is repeated and reads %s, %s", f.Name, seedPlaceholder, seedNotInList)
	}

	if len(raw) == 0 || string(raw) == "null" {
		return "Vec::new()", nil
	}

	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return "", fmt.Errorf("field %q is repeated and must be a JSON array: %w", f.Name, err)
	}

	if len(items) == 0 {
		return "Vec::new()", nil
	}

	parts := make([]string, 0, len(items))

	for i, item := range items {
		literal, err := itemLiteral(sc, f, item)
		if err != nil {
			return "", fmt.Errorf("reading item %d of field %q: %w", i, f.Name, err)
		}

		parts = append(parts, literal)
	}

	return "vec![" + strings.Join(parts, ", ") + "]", nil
}

func itemLiteral(sc scope, f grpcrust.Field, item json.RawMessage) (string, error) {
	if isSeedPlaceholder(item) {
		return "", fmt.Errorf("the item reads %s, %s", seedPlaceholder, seedNotInList)
	}

	if string(item) == "null" {
		return "", fmt.Errorf("the item is null, a list carries values and proto3 JSON declares no null item")
	}

	if f.Kind != grpcrust.FieldMessage {
		return scalarLiteral(f, item)
	}

	nested, ok := sc.message(f.Message)
	if !ok {
		return "", fmt.Errorf("field %q holds message %q and the proto declares no such message", f.Name, f.Message)
	}

	literal, _, err := buildMessageLiteral(sc, nested, item, seedSource{refusal: seedNotInList}, nil)

	return literal, err
}

func nestedLiteral(sc scope, f grpcrust.Field, raw json.RawMessage, seed seedSource) (string, bool, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "None", false, nil
	}

	nested, ok := sc.message(f.Message)
	if !ok {
		return "", false, fmt.Errorf("field %q holds message %q and the proto declares no such message", f.Name, f.Message)
	}

	literal, drawn, err := buildMessageLiteral(sc, nested, raw, seed, nil)
	if err != nil {
		return "", false, fmt.Errorf("reading field %q: %w", f.Name, err)
	}

	return "Some(" + literal + ")", drawn, nil
}

func checkKnownKeys(m grpcrust.Message, fields map[string]json.RawMessage, reserved []string) error {
	declared := make([]string, 0, len(m.Fields))
	known := map[string]bool{}

	for _, f := range m.Fields {
		declared = append(declared, f.Name)
		known[f.Name] = true
	}

	for _, name := range reserved {
		known[name] = true
	}

	unknown := make([]string, 0, len(fields))

	for name := range fields {
		if !known[name] {
			unknown = append(unknown, name)
		}
	}

	if len(unknown) == 0 {
		return nil
	}

	sort.Strings(unknown)

	if len(declared) == 0 {
		return fmt.Errorf("message %q declares no field and the case names %s", m.Name, strings.Join(unknown, ", "))
	}

	return fmt.Errorf(
		"message %q declares no field named %s, it declares %s, a case spells a field the way the proto spells it",
		m.Name, strings.Join(unknown, ", "), strings.Join(declared, ", "),
	)
}

const (
	seedPlaceholder = "<seed>"
	seedNotInList   = "a seed fills one value and no rule places it in a list"
	noSeedInCase    = "the case carries no seed"
)

func isSeedPlaceholder(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}

	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return false
	}

	return value == seedPlaceholder
}

func scalarLiteral(f grpcrust.Field, raw json.RawMessage) (string, error) {
	if f.Scalar == "bytes" {
		return "", fmt.Errorf("field %q holds bytes, a datagram vector reads strings, numbers and booleans only", f.Name)
	}

	if f.Scalar == "string" {
		if len(raw) == 0 {
			return "String::new()", nil
		}

		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return "", fmt.Errorf("field %q must be a JSON string: %w", f.Name, err)
		}

		return strconv.Quote(value) + ".to_string()", nil
	}

	if f.Scalar == "bool" {
		if len(raw) == 0 {
			return "false", nil
		}

		var value bool
		if err := json.Unmarshal(raw, &value); err != nil {
			return "", fmt.Errorf("field %q must be a JSON boolean: %w", f.Name, err)
		}

		return strconv.FormatBool(value), nil
	}

	if len(raw) == 0 {
		return "0", nil
	}

	var value json.Number
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", fmt.Errorf("field %q must be a JSON number: %w", f.Name, err)
	}

	return value.String(), nil
}

func sortedKeys(m map[string]datagramRpc) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}

	sort.Strings(out)

	return out
}
