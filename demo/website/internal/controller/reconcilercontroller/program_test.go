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

package reconcilercontroller

import (
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	apitypes "k8s.io/apimachinery/pkg/types"

	"example.org/website/internal/types/v1types"
)

func freeAddress(t *testing.T) string {
	t.Helper()

	const firstPort, ports, tries = 20000, 12000, 100

	for range tries {
		address := fmt.Sprintf("127.0.0.1:%d", firstPort+rand.IntN(ports))

		if listener, err := net.Listen("tcp", address); err == nil {
			must(t, listener.Close())

			return address
		}
	}

	t.Fatalf("no port from %d to %d is free", firstPort, firstPort+ports-1)

	return ""
}

func answerOf(url string) (int, string) {
	response, err := http.Get(url)
	if err != nil {
		return 0, err.Error()
	}

	defer func() { _ = response.Body.Close() }()

	content, _ := io.ReadAll(response.Body)

	return response.StatusCode, string(content)
}

func TestTheGeneratedProgramServesItsHealthAndHoldsTheLockAndWatchesOneNamespace(t *testing.T) {
	admin, user := startServer(t)

	access, err := user.KubeConfig()
	must(t, err)

	directory := t.TempDir()
	file, program := filepath.Join(directory, "access.yaml"), filepath.Join(directory, "website")
	must(t, os.WriteFile(file, access, 0o600))

	if out, err := exec.Command("go", "build", "-o", program, "../../../cmd/website").CombinedOutput(); err != nil {
		t.Fatalf("building the program: %v\n%s", err, out)
	}

	health, metrics := freeAddress(t), freeAddress(t)
	command := exec.Command(program, "--health-addr="+health, "--metrics-addr="+metrics, "--namespace=default", "--leader-election=true")
	command.Env = append(os.Environ(), "KUBECONFIG="+file)

	output := &strings.Builder{}
	command.Stdout, command.Stderr = output, output

	must(t, command.Start())
	t.Cleanup(func() { _ = command.Process.Kill() })

	until(t, "the program is ready", func() bool {
		code, _ := answerOf("http://" + health + "/readyz")

		return code == http.StatusOK
	})

	if code, content := answerOf("http://" + health + "/healthz"); code != http.StatusOK {
		t.Errorf("/healthz answers %d %s", code, content)
	}

	must(t, admin.Create(t.Context(), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "other"}}))

	inside := websiteNamed("inside", v1types.WebsiteSpec{Image: "nginx:1", Tiers: []string{"gold"}})
	outside := websiteNamed("outside", v1types.WebsiteSpec{Image: "nginx:1", Tiers: []string{"gold"}})
	outside.Namespace = "other"

	must(t, admin.Create(t.Context(), outside))
	must(t, admin.Create(t.Context(), inside))

	until(t, "the label of the website", func() bool {
		must(t, admin.Get(t.Context(), apitypes.NamespacedName{Namespace: "default", Name: "inside"}, inside))
		_, held := inside.Labels[tierDomain+"gold"]

		return held
	})

	must(t, admin.Get(t.Context(), apitypes.NamespacedName{Namespace: "other", Name: "outside"}, outside))

	if len(outside.Labels) > 0 {
		t.Errorf("the program changed an object of another namespace: %v", outside.Labels)
	}

	lease := &coordinationv1.Lease{}
	must(t, admin.Get(t.Context(), apitypes.NamespacedName{Namespace: "default", Name: "website-leader"}, lease))

	if lease.Spec.HolderIdentity == nil || *lease.Spec.HolderIdentity == "" {
		t.Error("nobody holds the lock of the program")
	}

	if _, content := answerOf("http://" + metrics + "/metrics"); !strings.Contains(content, "reconciler_states_total") {
		t.Error("the metrics miss reconciler_states_total")
	}

	must(t, command.Process.Signal(syscall.SIGTERM))

	if err := command.Wait(); err != nil {
		t.Errorf("the program ends with %v\n%s", err, output)
	}

	if strings.Contains(output.String(), "forbidden") {
		t.Errorf("the generated access rights are too small\n%s", output)
	}
}
