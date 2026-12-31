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

package chartgen_test

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/chartgen"
)

const handWrittenSpec = `openapi: 3.0.3
info:
  title: arena
  version: 1.4.0
components:
  schemas:
    Spec:
      type: object
      required:
        - apiKey
        - region
      properties:
        adminAddr:
          type: string
          x-listen-protocol: TCP
        apiKey:
          type: string
          x-secret: true
        backupKey:
          type: string
          x-secret: true
        capacity:
          type: integer
          default: 1000000
        gameAddr:
          type: string
          default: ":7777"
          x-listen-protocol: UDP
        healthAddr:
          type: string
          default: 0.0.0.0:8081
          x-listen-protocol: TCP
        homeDir:
          type: string
          x-env: HOME
        labels:
          type: object
          additionalProperties:
            type: string
          default:
            team: core
            stage: test
        mode:
          type: string
          enum:
            - fast
            - safe
          default: fast
        region:
          type: string
        safePath:
          type: string
          x-required-when:
            key: mode
            equals: safe
        stateDir:
          type: string
          default: "{homeDir}/state"
        tags:
          type: array
          items:
            type: string
          default:
            - a
            - b
        timeout:
          type: string
          format: duration
          default: 1500ms
        verbose:
          type: boolean
          default: false
`

type port struct {
	Name          string `json:"name"`
	Protocol      string `json:"protocol"`
	ContainerPort int    `json:"containerPort"`
	Port          int    `json:"port"`
	TargetPort    int    `json:"targetPort"`
}

type object struct {
	Kind string `json:"kind"`
	Spec struct {
		Ports    []port `json:"ports"`
		Template struct {
			Spec struct {
				Containers []struct {
					Name  string `json:"name"`
					Image string `json:"image"`
					Ports []port `json:"ports"`
					Env   []struct {
						Name      string `json:"name"`
						Value     string `json:"value"`
						ValueFrom struct {
							SecretKeyRef struct {
								Name     string `json:"name"`
								Key      string `json:"key"`
								Optional bool   `json:"optional"`
							} `json:"secretKeyRef"`
						} `json:"valueFrom"`
					} `json:"env"`
				} `json:"containers"`
			} `json:"spec"`
		} `json:"template"`
	} `json:"spec"`
}

func rendered(t *testing.T, document, values string) (object, object) {
	t.Helper()

	files := generate(t, "arena", document)

	if out, err := helm(t, files, values, "lint", "--strict"); err != nil {
		t.Fatalf("helm lint: %v\n%s", err, out)
	}

	out, err := helm(t, files, values, "template", "arena")
	if err != nil {
		t.Fatalf("helm template: %v\n%s", err, out)
	}

	var deployment, service object

	for _, text := range strings.Split(out, "\n---\n") {
		var o object
		if err := yaml.Unmarshal([]byte(strings.TrimPrefix(text, "---\n")), &o); err != nil {
			t.Fatalf("reading the rendered object: %v\n%s", err, text)
		}

		switch o.Kind {
		case "Deployment":
			deployment = o
		case "Service":
			service = o
		}
	}

	if len(deployment.Spec.Template.Spec.Containers) != 1 {
		t.Fatalf("the chart holds no deployment with one container\n%s", out)
	}

	return deployment, service
}

func envOf(deployment object) map[string]string {
	env := map[string]string{}

	for _, entry := range deployment.Spec.Template.Spec.Containers[0].Env {
		env[entry.Name] = strings.ReplaceAll(entry.Value, "$$", "$")

		if ref := entry.ValueFrom.SecretKeyRef; ref.Key != "" {
			env[entry.Name] = "secret " + ref.Name + " " + ref.Key
		}
	}

	return env
}

func portsOf(ports []port) string {
	texts := make([]string, 0, len(ports))
	for _, p := range ports {
		texts = append(texts, yamlOf(p))
	}

	return strings.Join(texts, "")
}

func yamlOf(value any) string {
	text, err := yaml.Marshal(value)
	if err != nil {
		panic(err)
	}

	return string(text)
}

const neededValues = "region: north\nsecret_name: arena-secrets\n"

func TestADocumentWrittenByHandGivesAChartWithEveryParameterInTheFormThatTheLoaderReads(t *testing.T) {
	deployment, service := rendered(t, handWrittenSpec, neededValues)

	want := map[string]string{
		"ARENA_API_KEY":     "secret arena-secrets apiKey",
		"ARENA_BACKUP_KEY":  "secret arena-secrets backupKey",
		"ARENA_CAPACITY":    "1000000",
		"ARENA_GAME_ADDR":   ":7777",
		"ARENA_HEALTH_ADDR": "0.0.0.0:8081",
		"ARENA_LABELS":      "stage=test,team=core",
		"ARENA_MODE":        "fast",
		"ARENA_REGION":      "north",
		"ARENA_TAGS":        "a,b",
		"ARENA_TIMEOUT":     "1500ms",
		"ARENA_VERBOSE":     "false",
	}
	if got := envOf(deployment); !maps.Equal(got, want) {
		t.Errorf("got the variables\n%s\nwant\n%s", yamlOf(got), yamlOf(want))
	}

	container := deployment.Spec.Template.Spec.Containers[0]
	if container.Name != "arena" || container.Image != "arena:1.4.0" {
		t.Errorf("got the container %q with the image %q", container.Name, container.Image)
	}

	if got, want := portsOf(container.Ports), yamlOf(port{Name: "game", Protocol: "UDP", ContainerPort: 7777})+yamlOf(port{Name: "health", Protocol: "TCP", ContainerPort: 8081}); got != want {
		t.Errorf("got the container ports\n%s\nwant\n%s", got, want)
	}

	if got, want := portsOf(service.Spec.Ports), yamlOf(port{Name: "game", Protocol: "UDP", Port: 7777, TargetPort: 7777}); got != want {
		t.Errorf("got the service ports\n%s\nwant\n%s", got, want)
	}

	for _, entry := range container.Env {
		if ref := entry.ValueFrom.SecretKeyRef; ref.Optional != (ref.Key == "backupKey") {
			t.Errorf("the secret %s has optional %t", ref.Key, ref.Optional)
		}
	}
}

func TestAParameterWithoutADefaultGetsNoVariableAndNoPortUntilAPersonSetsIt(t *testing.T) {
	values := neededValues + "adminAddr: 0.0.0.0:9090\nhomeDir: /data\nstateDir: /data/state\n"
	deployment, service := rendered(t, handWrittenSpec, values)

	env := envOf(deployment)
	for name, want := range map[string]string{"ARENA_ADMIN_ADDR": "0.0.0.0:9090", "HOME": "/data", "ARENA_STATE_DIR": "/data/state"} {
		if env[name] != want {
			t.Errorf("the variable %s holds %q, want %q", name, env[name], want)
		}
	}

	if got := portsOf(service.Spec.Ports); !strings.Contains(got, "name: admin\nport: 9090\nprotocol: TCP\n") {
		t.Errorf("the service has no port for the address that a person set\n%s", got)
	}

	var written map[string]any
	if err := yaml.Unmarshal([]byte(generate(t, "arena", handWrittenSpec)[chartgen.ValuesFile]), &written); err != nil {
		t.Fatal(err)
	}

	for _, key := range []string{"adminAddr", "homeDir", "region", "stateDir"} {
		if value, listed := written[key]; !listed || value != nil {
			t.Errorf("values.yaml holds %v for %s, want the key with no value", value, key)
		}
	}
}

func TestAnAddressWithADriverFlagIsAPortOnlyWhileTheAddressIsSetAndTheFlagIsOn(t *testing.T) {
	document := strings.Replace(handWrittenSpec, "        gameAddr:\n", "        driver_admin:\n          type: boolean\n          default: true\n        gameAddr:\n", 1)

	for values, open := range map[string]bool{
		"":                          false,
		"adminAddr: 0.0.0.0:9090\n": true,
		"adminAddr: \"\"\n":         false,
		"adminAddr: 0.0.0.0:9090\ndriver_admin: false\n": false,
	} {
		_, service := rendered(t, document, neededValues+values)
		if got := strings.Contains(portsOf(service.Spec.Ports), "name: admin\n"); got != open {
			t.Errorf("with the values %q the service has the admin port: %t, want %t", values, got, open)
		}
	}
}

func TestATextThatYamlReadsAsANumberOrABooleanIsRefusedByNameAndTheSameTextInQuotesArrives(t *testing.T) {
	for value, key := range map[string]string{
		"0": "stateDir", "0010": "region", "1.10": "region", "1234567": "mode", "123456789012345678": "timeout", "no": "region", "false": "stateDir",
	} {
		values := map[string]string{"region": "north", "secret_name": "arena-secrets"}
		values[key] = value

		text := ""
		for name, held := range values {
			text += name + ": " + held + "\n"
		}

		out, err := helm(t, generate(t, "arena", handWrittenSpec), text, "template", "arena")
		if want := key + " holds no text, a number and a boolean need quotes"; err == nil || !strings.Contains(out, want) {
			t.Errorf("%s: %s gives %v, want the refusal %q\n%s", key, value, err, want, out)
		}

		deployment, _ := rendered(t, handWrittenSpec, "secret_name: arena-secrets\nregion: \""+value+"\"\n")
		if got := envOf(deployment)["ARENA_REGION"]; got != value {
			t.Errorf("the text %q in quotes arrives as %q", value, got)
		}
	}
}

func TestAValueOfAnotherKindAndADefaultThatAPersonRemovesAreRefusedByName(t *testing.T) {
	const (
		aList = "\n  - a\n  - b\n"
		aMap  = "\n  a: b\n"
	)

	for _, test := range []struct{ key, value, want string }{
		{"timeout", aList, "timeout holds no text"},
		{"timeout", aMap, "timeout holds no text"},
		{"timeout", " null\n", "timeout holds no text"},
		{"capacity", aList, "capacity holds no whole number"},
		{"capacity", aMap, "capacity holds no whole number"},
		{"capacity", " null\n", "capacity holds no whole number"},
		{"capacity", " true\n", "capacity holds no whole number"},
		{"capacity", " 1.5\n", "capacity holds no whole number"},
		{"capacity", " many\n", "capacity holds no whole number"},
		{"verbose", " \"false\"\n", "verbose holds no boolean"},
		{"verbose", " null\n", "verbose holds no boolean"},
		{"gameAddr", aList, "gameAddr holds no text"},
		{"gameAddr", " null\n", "gameAddr holds no text"},
		{"gameAddr", " 7777\n", "gameAddr holds no text"},
		{"tags", aMap, "tags holds no list"},
		{"tags", " a\n", "tags holds no list"},
		{"tags", " null\n", "tags holds no list"},
		{"labels", aList, "labels holds no map"},
		{"labels", " null\n", "labels holds no map"},
	} {
		out, err := helm(t, generate(t, "arena", handWrittenSpec), neededValues+test.key+":"+test.value, "template", "arena")
		if err == nil || !strings.Contains(out, test.want) {
			t.Errorf("%s:%s gives %v, want the refusal %q\n%s", test.key, test.value, err, test.want, out)
		}
	}
}

func TestAWholeNumberFromTheCommandLineOfHelmReachesATextSetting(t *testing.T) {
	out, err := helm(t, generate(t, "arena", handWrittenSpec), neededValues, "template", "arena", "--set", "region=1234567")
	if err != nil || !strings.Contains(out, "- name: ARENA_REGION\n              value: \"1234567\"\n") {
		t.Errorf("the number did not arrive: %v\n%s", err, out)
	}
}

func TestADollarSignSurvivesTheExpansionOfKubernetes(t *testing.T) {
	const text = "a$$b $(HOME) $c"

	values := "secret_name: arena-secrets\nregion: " + text + "\ntags:\n  - " + text + "\nlabels:\n  zone: " + text + "\n"

	out, err := helm(t, generate(t, "arena", handWrittenSpec), values, "template", "arena")
	if err != nil {
		t.Fatalf("helm template: %v\n%s", err, out)
	}

	for _, want := range []string{
		"- name: ARENA_REGION\n              value: \"a$$$$b $$(HOME) $$c\"\n",
		"- name: ARENA_TAGS\n              value: \"a$$$$b $$(HOME) $$c\"\n",
		"- name: ARENA_LABELS\n              value: \"stage=test,team=core,zone=a$$$$b $$(HOME) $$c\"\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the chart lacks\n%s\n%s", want, out)
		}
	}

	deployment, _ := rendered(t, handWrittenSpec, values)
	if got := envOf(deployment)["ARENA_REGION"]; got != text {
		t.Errorf("the program reads %q, want %q", got, text)
	}
}

func TestThePortIsTheDecimalNumberThatTheProgramReads(t *testing.T) {
	_, service := rendered(t, handWrittenSpec, neededValues+"gameAddr: 0.0.0.0:07777\n")
	if got := service.Spec.Ports[0].Port; got != 7777 {
		t.Errorf("the port is %d, want 7777", got)
	}

	for _, port := range []string{"0x1F", "1_000", "7777.0", "http", "-1"} {
		out, err := helm(t, generate(t, "arena", handWrittenSpec), neededValues+"gameAddr: 0.0.0.0:"+port+"\n", "template", "arena")
		if err == nil || !strings.Contains(out, "gameAddr does not end in an integer port above zero") {
			t.Errorf("the port %s was accepted\n%s", port, out)
		}
	}
}

func TestANameThatYamlReadsAsANumberOrABooleanStaysAText(t *testing.T) {
	const document = `openapi: 3.0.3
info:
  title: "123"
  version: 1.0.0
components:
  schemas:
    Spec:
      required:
        - "off"
      properties:
        healthAddr:
          type: string
          default: 0.0.0.0:8081
          x-listen-protocol: TCP
        "off":
          type: string
          x-secret: true
        onAddr:
          type: string
          default: ":80"
          x-listen-protocol: TCP
        region:
          type: string
          default: north
          x-env: "NO"
`

	out, err := helm(t, generate(t, "yes", document), "secret_name: \"1\"\n", "template", "arena")
	if err != nil {
		t.Fatalf("helm template: %v\n%s", err, out)
	}

	names := []any{}

	var collect func(value any)

	collect = func(value any) {
		switch held := value.(type) {
		case map[string]any:
			for key, entry := range held {
				if key == "name" || key == "key" || key == "app.kubernetes.io/name" {
					names = append(names, entry)
				}

				collect(entry)
			}
		case []any:
			for _, entry := range held {
				collect(entry)
			}
		}
	}

	for _, text := range strings.Split(out, "\n---\n") {
		var object any
		if err := yaml.Unmarshal([]byte(strings.TrimPrefix(text, "---\n")), &object); err != nil {
			t.Fatal(err)
		}

		collect(object)
	}

	for _, want := range []any{"123", "on", "off", "yes", "NO", "1"} {
		if !slices.Contains(names, want) {
			t.Errorf("no object has the name %v, the names are %#v", want, names)
		}
	}

	for _, name := range names {
		if _, isText := name.(string); !isText {
			t.Errorf("the name %v is no text", name)
		}
	}
}

func TestAChoiceOfAnEnumIgnoresTheLetterCaseAsTheLoaderDoes(t *testing.T) {
	deployment, _ := rendered(t, handWrittenSpec, neededValues+"mode: SAFE\nsafePath: /safe\n")
	if got := envOf(deployment)["ARENA_SAFE_PATH"]; got != "/safe" {
		t.Errorf("the waiting variable holds %q", got)
	}

	out, err := helm(t, generate(t, "arena", handWrittenSpec), neededValues+"mode: Safe\n", "template", "arena")
	if err == nil || !strings.Contains(out, "safePath has no default, set it in values") {
		t.Errorf("a waiting key without a value was accepted\n%s", out)
	}
}

func TestAnOptionalSecretNeedsNoSecretName(t *testing.T) {
	document := strings.Replace(handWrittenSpec, "        - apiKey\n", "", 1)

	deployment, _ := rendered(t, document, "region: north\n")
	for name, value := range envOf(deployment) {
		if strings.HasPrefix(value, "secret ") {
			t.Errorf("the variable %s reads a secret while nobody named one", name)
		}
	}
}

func TestAListAndAMapReachTheProgramOrTheChartNamesTheWrongEntry(t *testing.T) {
	const textsOnly = "holds an entry that is no text, is empty or has a comma, put a number in quotes"

	for name, test := range map[string]struct{ values, variable, want, refusal string }{
		"an empty list":          {values: "tags: []\n", variable: "ARENA_TAGS", want: ""},
		"a quoted number":        {values: "tags:\n  - \"8000000\"\n", variable: "ARENA_TAGS", want: "8000000"},
		"a number":               {values: "tags:\n  - 8000000\n", refusal: "tags " + textsOnly},
		"a comma":                {values: "tags:\n  - a,b\n", refusal: "tags " + textsOnly},
		"an empty entry":         {values: "tags:\n  - a\n  - \"\"\n", refusal: "tags " + textsOnly},
		"one more map entry":     {values: "labels:\n  zone: a=b\n", variable: "ARENA_LABELS", want: "stage=test,team=core,zone=a=b"},
		"a comma in a map entry": {values: "labels:\n  zone: a,b\n", refusal: "labels holds a name with a comma or an equals sign, or a value that is no text or has a comma, put a number in quotes"},
		"an equals sign in the name of a map entry": {values: "labels:\n  a=b: c\n", refusal: "labels holds a name with a comma or an equals sign"},
	} {
		t.Run(name, func(t *testing.T) {
			if test.refusal != "" {
				out, err := helm(t, generate(t, "arena", handWrittenSpec), neededValues+test.values, "template", "arena")
				if err == nil || !strings.Contains(out, test.refusal) {
					t.Fatalf("wanted the refusal %q\n%s", test.refusal, out)
				}

				return
			}

			deployment, _ := rendered(t, handWrittenSpec, neededValues+test.values)
			if got := envOf(deployment)[test.variable]; got != test.want {
				t.Errorf("the variable holds %q, want %q", got, test.want)
			}
		})
	}
}

func TestAnIntegerReachesTheProgramWithAllItsDigits(t *testing.T) {
	for value, want := range map[string]string{"30000000": "30000000", `"9007199254740993"`: "9007199254740993", "-5": "-5", "9007199254740991": "9007199254740991"} {
		deployment, _ := rendered(t, handWrittenSpec, neededValues+"capacity: "+value+"\n")
		if got := envOf(deployment)["ARENA_CAPACITY"]; got != want {
			t.Errorf("the variable holds %q, want %q", got, want)
		}
	}

	for _, value := range []string{"9007199254740993", "-9007199254740993"} {
		out, err := helm(t, generate(t, "arena", handWrittenSpec), neededValues+"capacity: "+value+"\n", "template", "arena")
		if err == nil || !strings.Contains(out, "capacity holds no whole number, or one from 2^53 on, which needs quotes") {
			t.Errorf("the number %s without quotes was accepted: %v\n%s", value, err, out)
		}
	}

	document := strings.Replace(handWrittenSpec, "default: 1000000\n", "default: \"9007199254740993\"\n", 1)

	deployment, _ := rendered(t, document, neededValues)
	if got := envOf(deployment)["ARENA_CAPACITY"]; got != "9007199254740993" {
		t.Errorf("a default above 2 to the 53 became %q", got)
	}
}

func TestAnAddressThatGivesNoUsablePortIsRefusedByName(t *testing.T) {
	for name, test := range map[string]struct{ old, replacement, want string }{
		"a default that names another key": {
			`default: ":7777"`, `default: "{homeDir}:7777"`,
			`config key "gameAddr" is an address on which the program listens and its default names another key, the chart cannot read the port, so write the complete address`,
		},
		"a long name": {
			"gameAddr:", "gameServerAddress:",
			`config key "gameServerAddress" gives the port the name "game-server-address", Kubernetes takes at most 15 lower case letters, digits and single dashes with one letter, so rename the key`,
		},
		"two addresses with one name": {
			"adminAddr:", "game:",
			`config key "gameAddr" gives the port the name "game", which another address uses, rename one of them`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := refusalOf(t, strings.Replace(handWrittenSpec, test.old, test.replacement, 1)); !strings.Contains(got, test.want) {
				t.Errorf("got %q, want it to contain %q", got, test.want)
			}
		})
	}
}

func TestAChoiceWhoseDefaultNamesAnotherKeyIsRefusedByName(t *testing.T) {
	document := strings.Replace(handWrittenSpec, "            key: mode\n            equals: safe\n", "            key: stateDir\n            equals: safe\n", 1)

	want := `config key "safePath" waits on "stateDir", whose default names another key, the chart cannot read the choice`
	if got := refusalOf(t, document); !strings.Contains(got, want) {
		t.Errorf("got %q, want it to contain %q", got, want)
	}
}

func TestASettingWithTheNameOfAVariableOfTheTemplateKeepsItsValue(t *testing.T) {
	for _, name := range []string{"entries", "entry_list", "entry_name", "entry_value", "entryList", "entryName", "entryValue"} {
		document := strings.Replace(handWrittenSpec, "        labels:\n", "        "+name+":\n", 1)

		deployment, _ := rendered(t, document, neededValues+name+":\n  zone: a\n")
		if env := envOf(deployment); !slices.Contains(slices.Collect(maps.Values(env)), "stage=test,team=core,zone=a") {
			t.Errorf("the map %s lost its entries\n%s", name, yamlOf(env))
		}
	}
}

func TestAnOwnSettingWithTheNameObservabilityKeepsItsDefault(t *testing.T) {
	document := strings.Replace(handWrittenSpec, "        region:\n", "        observability:\n          type: boolean\n          default: true\n        region:\n", 1)

	deployment, _ := rendered(t, document, neededValues)
	if got := envOf(deployment)["ARENA_OBSERVABILITY"]; got != "true" {
		t.Errorf("the variable holds %q, want true", got)
	}
}

func TestAKeyWithADashReachesTheTemplate(t *testing.T) {
	document := strings.Replace(handWrittenSpec, "        gameAddr:\n", "        game-addr:\n", 1)

	deployment, service := rendered(t, document, neededValues)
	if got := envOf(deployment)["ARENA_GAME_ADDR"]; got != ":7777" || len(service.Spec.Ports) != 1 {
		t.Errorf("the variable holds %q and the service has the ports\n%s", got, portsOf(service.Spec.Ports))
	}
}

func TestTheChartOfAToolHoldsOnlyTheParametersOfTheCommandThatStartsTheServers(t *testing.T) {
	document, err := os.ReadFile("../../demo/memo/zz_generated_config_spec.yaml")
	if err != nil {
		t.Fatal(err)
	}

	deployment, service := rendered(t, string(document), "rest_addr: 0.0.0.0:8080\nmemos_storage_sqlite_path: /data/memo.db\nobservability_collector_url: http://collector:4318\n")

	want := map[string]string{
		"MEMO_DRIVER_REST":                                          "true",
		"MEMO_HEALTH_ADDR":                                          "0.0.0.0:8081",
		"MEMO_INJECT_ERRORS":                                        "false",
		"MEMO_MEMOS_STORAGE":                                        "sqlite",
		"MEMO_MEMOS_STORAGE_MEMORY_CAPACITY":                        "100",
		"MEMO_MEMOS_STORAGE_SQLITE_CREATE_MISSING_TABLES":           "false",
		"MEMO_MEMOS_STORAGE_SQLITE_PATH":                            "/data/memo.db",
		"MEMO_OBSERVABILITY":                                        "observability_collector",
		"MEMO_OBSERVABILITY_COLLECTOR_DEFAULT_OPERATION_TIME_LIMIT": "5s",
		"MEMO_OBSERVABILITY_COLLECTOR_URL":                          "http://collector:4318",
		"MEMO_OBSERVABILITY_DIRECTORY_PATH":                         "observability",
		"MEMO_REST_ADDR":                                            "0.0.0.0:8080",
		"MEMO_REST_OPEN_REQUESTS":                                   "256",
		"MEMO_REST_REQUEST_TIME_LIMIT":                              "30s",
	}
	if got := envOf(deployment); !maps.Equal(got, want) {
		t.Errorf("got the variables\n%s\nwant\n%s", yamlOf(got), yamlOf(want))
	}

	if got, want := portsOf(service.Spec.Ports), yamlOf(port{Name: "rest", Protocol: "TCP", Port: 8080, TargetPort: 8080}); got != want {
		t.Errorf("got the service ports\n%s\nwant\n%s", got, want)
	}
}
