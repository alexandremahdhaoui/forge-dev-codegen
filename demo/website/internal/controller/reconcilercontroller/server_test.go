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
	"context"
	"os"
	"testing"
	"time"

	"github.com/go-logr/logr"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/yaml"

	"example.org/website/internal/types/v1types"
)

const programRole = "website"

func must(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

func schemeOfTheProgram(t *testing.T) *runtime.Scheme {
	t.Helper()

	scheme := runtime.NewScheme()
	must(t, clientgoscheme.AddToScheme(scheme))
	must(t, v1types.AddToScheme(scheme))

	return scheme
}

func startServer(t *testing.T) (client.Client, *envtest.AuthenticatedUser) {
	t.Helper()

	environment := &envtest.Environment{
		BinaryAssetsDirectory: serverPrograms(t),
		CRDDirectoryPaths:     []string{"../../../config/crd"},
		ErrorIfCRDPathMissing: true,
	}
	access, err := environment.Start()
	must(t, err)
	t.Cleanup(func() { must(t, environment.Stop()) })

	admin, err := client.New(access, client.Options{Scheme: schemeOfTheProgram(t)})
	must(t, err)
	grantTheGeneratedRole(t, admin)

	user, err := environment.AddUser(envtest.User{Name: programRole}, nil)
	must(t, err)

	return admin, user
}

func startServerAndProgram(t *testing.T) (admin, program client.Client) {
	t.Helper()

	admin, user := startServer(t)

	config := user.Config()
	config.QPS = -1

	manager, err := ctrl.NewManager(config, ctrl.Options{Scheme: schemeOfTheProgram(t), Logger: logr.Discard(), Metrics: metricsserver.Options{BindAddress: "0"}})
	must(t, err)

	reconciler := &WebsiteReconciler{Log: logr.Discard()}
	must(t, reconciler.SetupWithManager(manager))

	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan error, 1)

	go func() { stopped <- manager.Start(ctx) }()

	t.Cleanup(func() {
		cancel()
		must(t, <-stopped)
	})

	return admin, reconciler.Client
}

func grantTheGeneratedRole(t *testing.T, c client.Client) {
	t.Helper()

	text, err := os.ReadFile("../../../config/rbac/role.yaml")
	must(t, err)

	role := &rbacv1.ClusterRole{}
	must(t, yaml.UnmarshalStrict(text, role))
	must(t, c.Create(context.Background(), role))
	must(t, c.Create(context.Background(), &rbacv1.ClusterRoleBinding{
		ObjectMeta: metav1.ObjectMeta{Name: programRole},
		RoleRef:    rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "ClusterRole", Name: role.Name},
		Subjects:   []rbacv1.Subject{{Kind: rbacv1.UserKind, Name: programRole}},
	}))
}

func until(t *testing.T, what string, reached func() bool) {
	t.Helper()

	for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if reached() {
			return
		}
	}

	t.Fatal("never reached: ", what)
}
