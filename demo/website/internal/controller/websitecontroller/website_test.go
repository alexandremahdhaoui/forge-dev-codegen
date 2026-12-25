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

package websitecontroller

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/prometheus/client_golang/prometheus/testutil"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	apitypes "k8s.io/apimachinery/pkg/types"
	applybatchv1 "k8s.io/client-go/applyconfigurations/batch/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"example.org/website/internal/types/websitetypes"
)

func websiteNamed(name string, spec websitetypes.WebsiteSpec) *websitetypes.Website {
	return &websitetypes.Website{ObjectMeta: metav1.ObjectMeta{Namespace: metav1.NamespaceDefault, Name: name}, Spec: spec}
}

func merge(t *testing.T, c client.Client, object client.Object, change string) {
	t.Helper()
	must(t, c.Patch(t.Context(), object, client.RawPatch(apitypes.MergePatchType, []byte(change))))
}

func readyOf(t *testing.T, c client.Client, website *websitetypes.Website) metav1.Condition {
	t.Helper()
	must(t, c.Get(t.Context(), client.ObjectKeyFromObject(website), website))

	ready := meta.FindStatusCondition(website.Status.Conditions, "Ready")
	if ready == nil || ready.ObservedGeneration != website.Generation {
		return metav1.Condition{}
	}

	return *ready
}

func runs() float64 {
	total := 0.0

	for _, manages := range []string{"labels", "ConfigMap", "Deployment"} {
		for _, state := range []State{Correct, Missing, Outdated, Unwanted, Waiting, Unknown} {
			total += testutil.ToFloat64(states.WithLabelValues("Website", manages, string(state)))
		}
	}

	return total
}

func noRunFollows(t *testing.T) {
	t.Helper()

	last := runs()

	until(t, "one second without a run", func() bool {
		time.Sleep(time.Second)

		before := last
		last = runs()

		return last == before
	})

	time.Sleep(2 * time.Second)

	if after := runs(); after != last {
		t.Fatalf("the reconciler still runs, %v runs and then %v", last, after)
	}
}

func TestTheReconcilerOnAnAPIServer(t *testing.T) {
	c, program := startServerAndProgram(t)

	t.Run("a write to the status starts no run", func(t *testing.T) {
		website := closedWebsite("status")
		must(t, c.Create(t.Context(), website))
		until(t, "Correct", func() bool { return readyOf(t, c, website).Reason == string(Correct) })
		noRunFollows(t)

		before := runs()

		meta.SetStatusCondition(&website.Status.Conditions, metav1.Condition{Type: "CertificateReady", Status: metav1.ConditionTrue, Reason: "Issued"})
		must(t, c.Status().Update(t.Context(), website))
		time.Sleep(2 * time.Second)

		if after := runs(); after != before {
			t.Fatalf("the write started a run, %v runs and then %v", before, after)
		}
	})

	t.Run("the program reads its own write at once", func(t *testing.T) {
		website := closedWebsite("own-write")
		must(t, c.Create(t.Context(), website))
		until(t, "the program knows the website", func() bool { return program.Get(t.Context(), client.ObjectKeyFromObject(website), website) == nil })

		for i := range 50 {
			merge(t, program, website, fmt.Sprintf(`{"metadata":{"labels":{"foreign":"write-%d"}}}`, i))

			read := &websitetypes.Website{}
			must(t, program.Get(t.Context(), client.ObjectKeyFromObject(website), read))

			if want := fmt.Sprintf("write-%d", i); read.Labels["foreign"] != want {
				t.Fatalf("read %q after the write of %q", read.Labels["foreign"], want)
			}
		}
	})

	t.Run("a foreign label stays and an own label goes", func(t *testing.T) {
		website := websiteNamed("labels", websitetypes.WebsiteSpec{Image: "nginx:1", Tiers: []string{"gold"}})
		website.Labels = map[string]string{"team": "storage", "example.org/owner": "alice", tierDomain + "silver": ""}
		must(t, c.Create(t.Context(), website))

		want := map[string]string{"team": "storage", "example.org/owner": "alice", tierDomain + "gold": ""}

		until(t, "Correct", func() bool {
			return readyOf(t, c, website).Reason == string(Correct) && maps.Equal(website.Labels, want)
		})
	})

	t.Run("fifty parallel changes of one object end in the wanted labels", func(t *testing.T) {
		website := websiteNamed("parallel", websitetypes.WebsiteSpec{Image: "nginx:1"})
		must(t, c.Create(t.Context(), website))

		changes := sync.WaitGroup{}

		for i := range 50 {
			changes.Go(func() {
				change := fmt.Sprintf(`{"metadata":{"labels":{"foreign-%d":"x","%swrong-%d":""}},"spec":{"tiers":["t%d"]}}`, i, tierDomain, i, i)
				if err := c.Patch(t.Context(), websiteNamed("parallel", websitetypes.WebsiteSpec{}), client.RawPatch(apitypes.MergePatchType, []byte(change))); err != nil {
					t.Error(err)
				}
			})
		}

		changes.Wait()

		until(t, "50 foreign labels and one own label", func() bool {
			ready := readyOf(t, c, website)
			_, wanted := website.Labels[tierDomain+website.Spec.Tiers[0]]

			return ready.Reason == string(Correct) && wanted && len(website.Labels) == 51
		})
	})

	t.Run("child objects follow the website", func(t *testing.T) {
		website := websiteNamed("shop", websitetypes.WebsiteSpec{Image: "nginx:1", Pages: map[string]string{"home": "one", "about": "two"}})
		must(t, c.Create(t.Context(), website))
		until(t, "Correct", func() bool { return readyOf(t, c, website).Reason == string(Correct) })
		noRunFollows(t)

		key, deployment := client.ObjectKeyFromObject(website), &appsv1.Deployment{}
		must(t, c.Get(t.Context(), key, deployment))

		if !metav1.IsControlledBy(deployment, website) {
			t.Fatal("the Deployment has no owner")
		}

		must(t, c.Patch(t.Context(), deployment, client.RawPatch(apitypes.StrategicMergePatchType,
			[]byte(`{"spec":{"replicas":3,"template":{"spec":{"containers":[{"name":"web","image":"foreign:1"}]}}}}`))))
		until(t, "the image is repaired and the foreign number of replicas stays", func() bool {
			must(t, c.Get(t.Context(), key, deployment))

			return deployment.Spec.Template.Spec.Containers[0].Image == "nginx:1" && *deployment.Spec.Replicas == 3
		})

		deployment.Status.Replicas = 3
		must(t, c.Status().Update(t.Context(), deployment))
		noRunFollows(t)

		merge(t, c, website, `{"spec":{"pages":{"home":"changed","about":null}}}`)
		until(t, "one page changed and one page gone", func() bool {
			home, about := &corev1.ConfigMap{}, &corev1.ConfigMap{}
			must(t, c.Get(t.Context(), client.ObjectKey{Namespace: website.Namespace, Name: "shop-home"}, home))

			return home.Data["content"] == "changed" &&
				apierrors.IsNotFound(c.Get(t.Context(), client.ObjectKey{Namespace: website.Namespace, Name: "shop-about"}, about))
		})

		merge(t, c, website, `{"spec":{"image":null}}`)
		until(t, "Waiting", func() bool {
			ready := readyOf(t, c, website)

			return ready.Reason == string(Waiting) && strings.Contains(ready.Message, "the website has no image")
		})
		must(t, c.Get(t.Context(), key, deployment))

		merge(t, c, website, `{"spec":{"maintenance":true}}`)
		until(t, "the Deployment is gone", func() bool {
			return apierrors.IsNotFound(c.Get(t.Context(), key, deployment)) && readyOf(t, c, website).Reason == string(Correct)
		})
	})

	t.Run("an unwanted Job goes and never orphans its pods", func(t *testing.T) {
		website, controls := closedWebsite("jobs"), true
		must(t, c.Create(t.Context(), website))

		pod := corev1.PodTemplateSpec{Spec: corev1.PodSpec{RestartPolicy: corev1.RestartPolicyNever, Containers: []corev1.Container{{Name: "work", Image: "nginx:1"}}}}
		job := &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:       website.Namespace,
				Name:            "jobs-work",
				OwnerReferences: []metav1.OwnerReference{{APIVersion: "example.org/v1", Kind: "Website", Name: website.Name, UID: website.UID, Controller: &controls}},
			},
			Spec: batchv1.JobSpec{Template: pod},
		}
		must(t, c.Create(t.Context(), job))

		state, err := reconcileChildren(t.Context(), c, website, websiteKind, []*applybatchv1.JobApplyConfiguration{}, []client.Object{job})
		if err != nil || state != Unwanted {
			t.Fatal(state, err)
		}

		if err := c.Get(t.Context(), client.ObjectKeyFromObject(job), job); !apierrors.IsNotFound(err) {
			t.Fatalf("the Job waits until its pods have no owner, with the finalizers %v and the error %v", job.Finalizers, err)
		}
	})

	t.Run("an object of somebody else stays", func(t *testing.T) {
		theirs := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: metav1.NamespaceDefault, Name: "other-home"}, Data: map[string]string{"content": "theirs"}}
		must(t, c.Create(t.Context(), theirs))

		website := websiteNamed("other", websitetypes.WebsiteSpec{Image: "nginx:1", Pages: map[string]string{"home": "mine"}})
		must(t, c.Create(t.Context(), website))
		until(t, "Unknown", func() bool {
			ready := readyOf(t, c, website)

			return ready.Reason == string(Unknown) && strings.Contains(ready.Message, "does not belong to the Website other")
		})

		must(t, c.Get(t.Context(), client.ObjectKeyFromObject(theirs), theirs))

		if theirs.Data["content"] != "theirs" {
			t.Fatal(theirs.Data)
		}
	})
}

func TestARefusedWriteReturnsTheErrorAndStandsInTheStatus(t *testing.T) {
	refused := errors.New("labels are forbidden")
	website := websiteNamed("shop", websitetypes.WebsiteSpec{Tiers: []string{"gold"}})
	c := fake.NewClientBuilder().WithScheme(schemeOfTheProgram(t)).WithObjects(website).WithStatusSubresource(website).
		WithInterceptorFuncs(interceptor.Funcs{
			Patch: func(context.Context, client.WithWatch, client.Object, client.Patch, ...client.PatchOption) error {
				return refused
			},
		}).Build()

	result, err := (&WebsiteReconciler{Client: c, Log: logr.Discard()}).Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(website)})
	if !errors.Is(err, refused) || result != (ctrl.Result{}) {
		t.Fatal(result, err)
	}

	ready := readyOf(t, c, website)
	if ready.Status != metav1.ConditionFalse || ready.Reason != string(Missing) || !strings.Contains(ready.Message, refused.Error()) {
		t.Fatal(ready)
	}
}
