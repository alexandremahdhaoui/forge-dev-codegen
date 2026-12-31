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

package main

import (
	"context"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
)

const (
	head = "name: collector\nkind: collector\nlayout:\n"

	validExporter = `  exporters:
    - name: store
      url: http://store:4000
      signals:
        - metrics
        - traces
`
	validHead = head + "  addr: :4318\n  directory: /data\n"
)

func TestEachMistakeInTheLayoutIsRefusedOnItsLineAndTheBuildSaysTheSame(t *testing.T) {
	for name, test := range map[string]struct {
		config string
		want   []string
	}{
		"nothing is set": {head + "  retention: 30d\n", []string{
			`config:4: unknown key "retention", the keys are addr, directory, exporters`,
			`config:3: addr is missing, write the address on which the collector listens, for example 0.0.0.0:4318`,
			`config:3: directory is missing, write the place of the event files and the queues, for example /var/lib/observability`,
			`config:3: exporters is missing, name at least one place that gets the metrics and the traces`,
		}},
		"an address without a port and a relative directory": {head + "  addr: 0.0.0.0\n  directory: data\n" + validExporter, []string{
			`config:4: addr "0.0.0.0" is no address with a port, write for example 0.0.0.0:4318`,
			`config:5: directory "data" is no complete path, write for example /var/lib/observability`,
		}},
		"a port that nobody knows and a directory with a way back": {head + "  addr: :0\n  directory: /data/../etc\n" + validExporter, []string{
			`config:4: addr ":0" needs a port from 1 to 65535, because the servers must know it`,
			`config:5: directory "/data/../etc" is no complete path, write for example /var/lib/observability`,
		}},
		"a number and a variable": {head + "  addr: 4318\n  directory: /data/${env:HOME}\n" + validExporter, []string{
			`config:4: addr needs a text, put a number into quotes`,
			`config:5: directory holds a $ or a line break, the collector would replace the text after a $`,
		}},
		"an empty list": {validHead + "  exporters: []\n", []string{
			`config:6: exporters needs a list with at least one entry of name, url and signals`,
		}},
		"an entry that is a text": {validHead + "  exporters:\n    - store\n", []string{
			`config:7: an exporter needs the keys name, url and signals`,
		}},
		"an entry without its keys": {validHead + "  exporters:\n    - endpoint: http://store\n", []string{
			`config:7: unknown key "endpoint", the keys are headers, name, signals, url`,
			`config:7: name is missing, write the name of the place, for example fast-store`,
			`config:7: url is missing, write the address of the place, for example http://fast-store:4000/v1/otlp`,
			`config:7: signals is missing, list which of events, metrics, traces this place gets`,
		}},
		"nobody takes the traces": {validHead + "  exporters:\n    - name: store\n      url: http://store\n      signals:\n        - metrics\n", []string{
			`config:6: no exporter takes the traces, the collector would answer 404 and the servers would lose them, so add traces to the signals of an exporter`,
		}},
		"wrong signals": {validHead + "  exporters:\n    - name: store\n      url: http://store\n      signals:\n        - logs\n        - traces\n        - traces\n", []string{
			`config:10: unknown signal logs, the signals are events, metrics, traces`,
			`config:12: the signal traces stands twice in this list`,
		}},
		"no signals": {validHead + "  exporters:\n    - name: store\n      url: http://store\n      signals: []\n", []string{
			`config:9: signals needs a list with at least one of events, metrics, traces`,
		}},
		"one name for two stores": {validHead + validExporter + "    - name: store\n      url: http://other\n      signals:\n        - events\n", []string{
			`config:12: two exporters have the name "store", each queue on the disk needs its own name`,
		}},
		"names that the engine cannot use": {validHead + "  exporters:\n    - name: Fast Store\n      url: ftp://store\n      signals:\n        - metrics\n    - name: store-events\n      url: store:4000\n      signals:\n        - traces\n", []string{
			`config:7: name "Fast Store" may hold only lower case letters, digits and dashes, and it starts with a letter`,
			`config:8: url needs http:// or https:// and a host, for example http://fast-store:4000/v1/otlp`,
			`config:11: name "store-events" ends with -events, and the engine uses this end for the queue of the events`,
			`config:12: url needs http:// or https:// and a host, for example http://fast-store:4000/v1/otlp`,
		}},
		"an address with a password and one with the added part": {validHead + "  exporters:\n    - name: one\n      url: http://a:b@store\n      signals:\n        - metrics\n    - name: two\n      url: http://store/v1/traces\n      signals:\n        - traces\n", []string{
			`config:8: url may hold no user, no password, no ? and no #, because git holds no secret`,
			`config:12: url ends with /v1/traces, and the collector adds this part itself, so leave it out`,
		}},
		"wrong headers": {validHead + validExporter + "      headers:\n        Authorization: Bearer abc\n        X-Name: a\n        X_Name: b\n        x-name: c\n        X-Size: 4\n", []string{
			`config:13: the header Authorization carries a secret, and git holds no secret`,
			`config:17: X-Size needs a text, put a number into quotes`,
			`config:15: the header "X_Name" may hold only letters, digits and dashes`,
			`config:16: the headers X-Name and x-name are the same header`,
		}},
		"no header": {validHead + validExporter + "      headers: {}\n", []string{
			`config:12: headers needs at least one header with its value, or leave the key out`,
		}},
		"another kind": {"name: collector\nkind: chart\n", []string{
			`config:2: emitting "chart": collector-gen fills the collector cell only`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			refusaltest.CheckInput(t, GenerateInput{}, map[string]string{refusal.Config: test.config}, generate, NewHandlers().Generate,
				func(output *GenerateOutput) []Refusal { return output.Refusals }, test.want...)
		})
	}
}

func TestTheAnswerHoldsBothFilesAndNoReadFile(t *testing.T) {
	out, err := NewHandlers().Generate(context.Background(), GenerateInput{Name: "collector", Kind: "collector", Layout: map[string]any{
		"addr": ":4318", "directory": "/data",
		"exporters": []any{map[string]any{"name": "store", "url": "http://store", "signals": []any{"events", "metrics", "traces"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}

	if len(out.Files) != 2 || out.Reads == nil || len(out.Reads) != 0 || len(out.Refusals) != 0 {
		t.Errorf("got %d files, the list of read files %v and the refusals %v", len(out.Files), out.Reads, out.Refusals)
	}
}
