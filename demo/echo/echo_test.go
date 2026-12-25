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

package main_test

import (
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sigs.k8s.io/yaml"
)

const (
	roomKey = "open-the-room"
	pause   = 50 * time.Millisecond
	tries   = 200
)

type container struct {
	Env []struct {
		Name      string `json:"name"`
		Value     string `json:"value"`
		ValueFrom struct {
			SecretKeyRef struct {
				Name string `json:"name"`
				Key  string `json:"key"`
			} `json:"secretKeyRef"`
		} `json:"valueFrom"`
	} `json:"env"`
	Ports []struct {
		Name          string `json:"name"`
		ContainerPort int    `json:"containerPort"`
		Protocol      string `json:"protocol"`
	} `json:"ports"`
	LivenessProbe  probe `json:"livenessProbe"`
	ReadinessProbe probe `json:"readinessProbe"`
}

type probe struct {
	HTTPGet struct {
		Path string `json:"path"`
		Port string `json:"port"`
	} `json:"httpGet"`
}

func helm(t *testing.T, arguments ...string) string {
	t.Helper()

	program, err := exec.LookPath("helm")
	if err != nil {
		t.Skip("helm is not on PATH")
	}

	out, err := exec.Command(program, arguments...).CombinedOutput()
	if err != nil {
		t.Fatalf("helm %s: %v\n%s", strings.Join(arguments, " "), err, out)
	}

	return string(out)
}

func containerOf(t *testing.T, deployment string) container {
	t.Helper()

	var object struct {
		Spec struct {
			Template struct {
				Spec struct {
					Containers []container `json:"containers"`
				} `json:"spec"`
			} `json:"template"`
		} `json:"spec"`
	}

	if err := yaml.Unmarshal([]byte(deployment), &object); err != nil {
		t.Fatalf("reading the deployment: %v\n%s", err, deployment)
	}

	if len(object.Spec.Template.Spec.Containers) != 1 {
		t.Fatalf("the deployment holds no single container\n%s", deployment)
	}

	return object.Spec.Template.Spec.Containers[0]
}

func freePort(t *testing.T) int {
	t.Helper()

	socket, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = socket.Close() }()

	return socket.LocalAddr().(*net.UDPAddr).Port
}

func answerOf(t *testing.T, port int, datagrams ...string) string {
	t.Helper()

	socket, err := net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = socket.Close() }()

	answer := make([]byte, 1024)

	for range tries {
		for _, datagram := range datagrams {
			_, _ = socket.Write([]byte(datagram))
		}

		if err := socket.SetReadDeadline(time.Now().Add(pause)); err != nil {
			t.Fatal(err)
		}

		if size, err := socket.Read(answer); err == nil {
			return string(answer[:size])
		}

		time.Sleep(pause)
	}

	return ""
}

func TestTheProgramRunsWithTheVariablesOfItsChartAndAnswersOnThePortOfTheChart(t *testing.T) {
	values := []string{
		"chart", "--set", "greeting=good $evening", "--set", "secret_name=echo-room",
		"--set", fmt.Sprintf("gameAddr=0.0.0.0:%d", freePort(t)), "--set", fmt.Sprintf("healthAddr=0.0.0.0:%d", freePort(t)),
		"--set", "blocked={Bob,Eve}", "--set", "titles.Ada=Lady", "--set", "voice=LOUD",
	}
	helm(t, append([]string{"lint", "--strict"}, values...)...)

	described := containerOf(t, helm(t, append([]string{"template", "--show-only", "templates/zz_generated_deployment.yaml", "echo"}, values...)...))
	if len(described.Ports) != 2 || described.Ports[0].Protocol != "UDP" || described.Ports[1].Name != "health" {
		t.Fatalf("the container has the ports %+v, want one for UDP and one for the health checks", described.Ports)
	}

	program := filepath.Join(t.TempDir(), "echo")
	if out, err := exec.Command("go", "build", "-o", program, ".").CombinedOutput(); err != nil {
		t.Fatalf("building echo: %v\n%s", err, out)
	}

	server := exec.CommandContext(t.Context(), program, "serve")

	var complaints strings.Builder
	server.Stderr = &complaints
	server.Env = []string{}

	for _, variable := range described.Env {
		value := strings.ReplaceAll(variable.Value, "$$", "$")
		if secret := variable.ValueFrom.SecretKeyRef; secret.Key == "roomKey" && secret.Name == "echo-room" {
			value = roomKey
		}

		server.Env = append(server.Env, variable.Name+"="+value)
	}

	if err := server.Start(); err != nil {
		t.Fatal(err)
	}

	answer := answerOf(t, described.Ports[0].ContainerPort, "Mallory", roomKey+" Eve", roomKey+" Ada")

	for path, asked := range map[string]probe{"/healthz": described.LivenessProbe, "/readyz": described.ReadinessProbe} {
		if asked.HTTPGet.Path != path || asked.HTTPGet.Port != "health" {
			t.Errorf("Kubernetes asks %+v, want %s on the port health", asked.HTTPGet, path)
		}

		answered, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d%s", described.Ports[1].ContainerPort, path))
		if err != nil {
			t.Errorf("asking %s: %v", path, err)

			continue
		}

		_ = answered.Body.Close()

		if answered.StatusCode != http.StatusOK {
			t.Errorf("%s answers %s", path, answered.Status)
		}
	}

	if err := server.Process.Kill(); err != nil {
		t.Error(err)
	}

	_ = server.Wait()

	if answer != "GOOD $EVENING LADY ADA" {
		t.Errorf("the program answers %q with the variables %q\n%s", answer, server.Env, complaints.String())
	}
}
