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
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	apitypes "k8s.io/apimachinery/pkg/types"
	applycorev1 "k8s.io/client-go/applyconfigurations/core/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"example.org/website/internal/types/websitetypes"
)

var websiteKind = schema.GroupVersionKind{Group: "example.org", Version: "v1", Kind: "Website"}

type counted struct {
	client.Client
	writes int
}

func countedClient(t *testing.T, statusPatch func(context.Context, client.Client, client.Object) error, objects ...client.Object) *counted {
	t.Helper()

	c := &counted{}
	c.Client = fake.NewClientBuilder().WithScheme(schemeOfTheProgram(t)).WithObjects(objects...).WithStatusSubresource(&websitetypes.Website{}).
		WithInterceptorFuncs(interceptor.Funcs{
			Patch: func(ctx context.Context, w client.WithWatch, object client.Object, patch client.Patch, options ...client.PatchOption) error {
				c.writes++
				return w.Patch(ctx, object, patch, options...)
			},
			Apply: func(ctx context.Context, w client.WithWatch, object runtime.ApplyConfiguration, options ...client.ApplyOption) error {
				c.writes++
				return w.Apply(ctx, object, options...)
			},
			Delete: func(ctx context.Context, w client.WithWatch, object client.Object, options ...client.DeleteOption) error {
				c.writes++
				return w.Delete(ctx, object, options...)
			},
			SubResourcePatch: func(ctx context.Context, inner client.Client, name string, object client.Object, patch client.Patch, options ...client.SubResourcePatchOption) error {
				c.writes++

				if statusPatch != nil {
					if err := statusPatch(ctx, inner, object); err != nil {
						return err
					}
				}

				return inner.SubResource(name).Patch(ctx, object, patch, options...)
			},
		}).Build()

	return c
}

func reconcileOnce(t *testing.T, c client.Client, website *websitetypes.Website) (ctrl.Result, error) {
	t.Helper()

	return (&WebsiteReconciler{Client: c, Log: logr.Discard()}).Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(website)})
}

func reconcileUntilCorrect(t *testing.T, c client.Client, website *websitetypes.Website) {
	t.Helper()

	for range 10 {
		if _, err := reconcileOnce(t, c, website); err != nil && !apierrors.IsConflict(err) {
			t.Fatal(err)
		}
	}

	if ready := readyOf(t, c, website); ready.Status != metav1.ConditionTrue || ready.Reason != string(Correct) {
		t.Fatalf("got %+v", ready)
	}
}

func closedWebsite(name string) *websitetypes.Website {
	return websiteNamed(name, websitetypes.WebsiteSpec{Maintenance: true})
}

func TestAForeignConditionThatArrivesDuringTheRunStays(t *testing.T) {
	website, arrived := closedWebsite("shop"), false
	c := countedClient(t, func(ctx context.Context, inner client.Client, _ client.Object) error {
		if arrived {
			return nil
		}

		arrived = true
		current := &websitetypes.Website{}
		must(t, inner.Get(ctx, client.ObjectKeyFromObject(website), current))
		meta.SetStatusCondition(&current.Status.Conditions, metav1.Condition{Type: "CertificateReady", Status: metav1.ConditionTrue, Reason: "Issued"})

		return inner.Status().Update(ctx, current)
	}, website)

	reconcileUntilCorrect(t, c, website)

	if !meta.IsStatusConditionTrue(website.Status.Conditions, "CertificateReady") {
		t.Fatalf("the foreign condition is gone: %+v", website.Status.Conditions)
	}
}

func TestAnErrorOfTheStatusWriteIsReturned(t *testing.T) {
	for _, refused := range []error{
		errors.New("the status is forbidden"),
		apierrors.NewNotFound(schema.GroupResource{Group: "example.org", Resource: "websites"}, "shop"),
	} {
		website := closedWebsite("shop")
		c := countedClient(t, func(context.Context, client.Client, client.Object) error { return refused }, website)

		if result, err := reconcileOnce(t, c, website); !errors.Is(err, refused) || result != (ctrl.Result{}) {
			t.Errorf("want %v, got %v %v", refused, result, err)
		}
	}
}

func TestTheTimeOfWaitDecidesTheNextRun(t *testing.T) {
	website := websiteNamed("shop", websitetypes.WebsiteSpec{})
	c := countedClient(t, nil, website)

	for range 2 {
		if result, err := reconcileOnce(t, c, website); err != nil || result.RequeueAfter != time.Minute {
			t.Fatal(result, err)
		}
	}

	if ready := readyOf(t, c, website); ready.Status != metav1.ConditionFalse || ready.Message != "Deployment: the website has no image" {
		t.Fatalf("got %+v", ready)
	}
}

func TestAnObjectInDeletionGetsNoWrites(t *testing.T) {
	now := metav1.Now()
	website := websiteNamed("shop", websitetypes.WebsiteSpec{Tiers: []string{"gold"}, Pages: map[string]string{"home": "one"}})
	website.DeletionTimestamp, website.Finalizers = &now, []string{"example.org/keep"}
	c := countedClient(t, nil, website)

	if result, err := reconcileOnce(t, c, website); err != nil || result != (ctrl.Result{}) || c.writes != 0 {
		t.Fatal(result, err, c.writes)
	}
}

func TestTheRemovalOfAnUnwantedLabelIsNoError(t *testing.T) {
	website := closedWebsite("shop")
	website.Labels = map[string]string{tierDomain + "old": "", "team": "storage"}
	c := countedClient(t, nil, website)

	if result, err := reconcileOnce(t, c, website); err != nil || result != (ctrl.Result{}) || c.writes != 1 {
		t.Fatal(result, err, c.writes)
	}

	reconcileUntilCorrect(t, c, website)

	if !maps.Equal(website.Labels, map[string]string{"team": "storage"}) {
		t.Fatal(website.Labels)
	}
}

func configMapOf(name string, owners ...metav1.OwnerReference) *corev1.ConfigMap {
	return &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: metav1.NamespaceDefault, Name: name, OwnerReferences: owners}}
}

func TestOnlyOwnUnwantedChildrenGo(t *testing.T) {
	controls := true
	owner := func(name, uid string) metav1.OwnerReference {
		return metav1.OwnerReference{APIVersion: "example.org/v1", Kind: "Website", Name: name, UID: apitypes.UID(uid), Controller: &controls}
	}

	website := closedWebsite("shop")
	website.UID = "own"
	mentioned := owner("shop", "own")
	mentioned.Controller = nil

	c := countedClient(t, nil, website, configMapOf("own", owner("shop", "own")), configMapOf("other", owner("other", "foreign")), configMapOf("nobody"), configMapOf("mentioned", mentioned))
	reconcileUntilCorrect(t, c, website)

	left := &corev1.ConfigMapList{}
	must(t, c.List(t.Context(), left))

	names := []string{}
	for _, one := range left.Items {
		names = append(names, one.Name)
	}

	if got := strings.Join(names, " "); got != "mentioned nobody other" {
		t.Fatalf("the ConfigMaps %q are left", got)
	}
}

func TestTheDeletionNamesTheObjectThatTheRunHasRead(t *testing.T) {
	controls := true
	website := closedWebsite("shop")
	website.UID = "own"

	child := configMapOf("shop-home", metav1.OwnerReference{APIVersion: "example.org/v1", Kind: "Website", Name: "shop", UID: "own", Controller: &controls})
	child.UID = "read"

	var asked *apitypes.UID

	c := fake.NewClientBuilder().WithScheme(schemeOfTheProgram(t)).WithObjects(child).WithInterceptorFuncs(interceptor.Funcs{
		Delete: func(_ context.Context, _ client.WithWatch, _ client.Object, options ...client.DeleteOption) error {
			if conditions := (&client.DeleteOptions{}).ApplyOptions(options).Preconditions; conditions != nil {
				asked = conditions.UID
			}

			return nil
		},
	}).Build()

	state, err := reconcileChildren(t.Context(), c, website, websiteKind, []*applycorev1.ConfigMapApplyConfiguration{}, []client.Object{child})
	if err != nil || state != Unwanted {
		t.Fatal(state, err)
	}

	if asked == nil || *asked != "read" {
		t.Fatal("the deletion names no UID, so a new object with the same name can disappear")
	}
}

func TestWrongWantedChildrenAreRefusedByNameBeforeAnyWrite(t *testing.T) {
	first := func() *applycorev1.ConfigMapApplyConfiguration { return applycorev1.ConfigMap("shop-first", "") }

	for reason, wrong := range map[string][]*applycorev1.ConfigMapApplyConfiguration{
		"two wanted objects have the name shop-home":                            {applycorev1.ConfigMap("shop-home", ""), applycorev1.ConfigMap("shop-home", "")},
		"the wanted ConfigMap shop-home has the namespace other, and its owner": {applycorev1.ConfigMap("shop-home", "other")},
		"a wanted ConfigMap has no name":                                        {applycorev1.ConfigMap("", "")},
	} {
		website := closedWebsite("shop")
		c := countedClient(t, nil, website)

		state, err := reconcileChildren(t.Context(), c, website, websiteKind, append([]*applycorev1.ConfigMapApplyConfiguration{first()}, wrong...), nil)
		if err == nil || !strings.Contains(err.Error(), reason) || state != Unknown || c.writes != 0 {
			t.Errorf("want %q, got %v %v and %d writes", reason, state, err, c.writes)
		}
	}
}

func TestAChildMayNameTheNamespaceOfItsOwner(t *testing.T) {
	website := closedWebsite("shop")
	c := countedClient(t, nil, website)

	state, err := reconcileChildren(t.Context(), c, website, websiteKind, []*applycorev1.ConfigMapApplyConfiguration{applycorev1.ConfigMap("shop-home", website.Namespace)}, nil)
	if err != nil || state != Missing {
		t.Fatal(state, err)
	}
}
