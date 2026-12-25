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

package grpcrust

import (
	"fmt"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
)

type FieldKind string

const (
	FieldScalar  FieldKind = "scalar"
	FieldMessage FieldKind = "message"
)

type Field struct {
	Name     string
	Number   int
	Kind     FieldKind
	Repeated bool
	Scalar   string
	Message  string
	Line     int
}

type Message struct {
	Name   string
	Fields []Field
	Line   int
}

type Rpc struct {
	Name      string
	Request   string
	Response  string
	OnlyReads bool
	Line      int
}

type Service struct {
	Name string
	Rpcs []Rpc
	Line int
}

type Spec struct {
	Package     string
	PackageLine int
	Messages    []Message
	Services    []Service
}

func (s *Spec) CheckOneService() error {
	line := 0

	switch len(s.Services) {
	case 0:
	case 1:
		return nil
	default:
		line = s.Services[1].Line
	}

	return refusal.At(fmt.Errorf("the proto document declares %d services, one cell holds one service", len(s.Services)), line)
}

type Options struct {
	SrcDir string
	Layout map[string]any
}

type File struct {
	Path    string
	Content string
}

func messageByName(messages []Message, name string) (Message, bool) {
	for _, m := range messages {
		if m.Name == name {
			return m, true
		}
	}

	return Message{}, false
}
