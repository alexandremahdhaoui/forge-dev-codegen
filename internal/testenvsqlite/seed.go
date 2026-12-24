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

package testenvsqlite

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
)

type Row struct {
	ID   string
	Body string
}

type vector struct {
	Case            string          `json:"case"`
	Operation       string          `json:"operation"`
	ControllerReply json.RawMessage `json:"controllerReply"`
}

type vectorsFile struct {
	Cases []vector `json:"cases"`
}

func Seeds(vectors []byte, stores []Store) (map[string][]Row, error) {
	var file vectorsFile
	if err := json.Unmarshal(vectors, &file); err != nil {
		return nil, fmt.Errorf("reading the vectors file: %w", err)
	}

	rows := map[string][]Row{}

	for _, v := range file.Cases {
		if !strings.HasPrefix(strings.ToLower(v.Operation), "create") || refused(v.ControllerReply) {
			continue
		}

		var reply map[string]json.RawMessage
		if err := json.Unmarshal(v.ControllerReply, &reply); err != nil {
			return nil, fmt.Errorf("reading the controllerReply of case %q: %w", v.Case, err)
		}

		store, ok := storeOf(v.Operation, reply, stores)
		if !ok {
			return nil, fmt.Errorf("seeding from case %q: operation %s answers a row of no declared store, the stores are %s", v.Case, v.Operation, storeNames(stores))
		}

		var id string
		if err := json.Unmarshal(reply[store.Key], &id); err != nil {
			return nil, fmt.Errorf("reading the %s of case %q: %w", store.Key, v.Case, err)
		}

		row, err := digested(v, reply, store.Secrets)
		if err != nil {
			return nil, err
		}

		var body bytes.Buffer
		if err := json.Compact(&body, row); err != nil {
			return nil, fmt.Errorf("compacting the controllerReply of case %q: %w", v.Case, err)
		}

		rows[store.Snake] = append(rows[store.Snake], Row{ID: id, Body: body.String()})
	}

	return rows, nil
}

func digested(v vector, reply map[string]json.RawMessage, secrets []string) (json.RawMessage, error) {
	if len(secrets) == 0 {
		return v.ControllerReply, nil
	}

	for _, property := range secrets {
		var plain *string
		if json.Unmarshal(reply[property], &plain) != nil || plain == nil {
			return nil, fmt.Errorf("digesting property %q of case %q: a secret is a string", property, v.Case)
		}

		reply[property] = json.RawMessage(fmt.Sprintf(`"sha256:%x"`, sha256.Sum256([]byte(*plain))))
	}

	return json.Marshal(reply)
}

func refused(reply json.RawMessage) bool {
	return len(reply) == 0 || string(bytes.TrimSpace(reply)) == "null"
}

func storeNames(stores []Store) string {
	names := make([]string, 0, len(stores))

	for _, s := range stores {
		names = append(names, s.Name)
	}

	return strings.Join(names, ", ")
}

func storeOf(operation string, reply map[string]json.RawMessage, stores []Store) (Store, bool) {
	named := strings.ToLower(strings.TrimPrefix(operation, "create"))

	for _, s := range stores {
		if strings.ToLower(strings.TrimSuffix(s.Name, controllers.StoreSuffix)) == named && keyed(reply, s) {
			return s, true
		}
	}

	for _, s := range stores {
		if keyed(reply, s) {
			return s, true
		}
	}

	return Store{}, false
}

func keyed(reply map[string]json.RawMessage, s Store) bool {
	if _, ok := reply[s.Key]; !ok {
		return false
	}

	return covers(reply, s.Required)
}

func covers(reply map[string]json.RawMessage, required []string) bool {
	for _, key := range required {
		if _, ok := reply[key]; !ok {
			return false
		}
	}

	return true
}
