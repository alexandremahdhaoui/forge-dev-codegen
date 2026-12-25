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
	"time"

	applyappsv1 "k8s.io/client-go/applyconfigurations/apps/v1"
	applycorev1 "k8s.io/client-go/applyconfigurations/core/v1"
	applymetav1 "k8s.io/client-go/applyconfigurations/meta/v1"

	"example.org/website/internal/types/websitetypes"
)

const tierDomain = "tier.example.org/"

func (r *WebsiteReconciler) wantedLabels(_ context.Context, website *websitetypes.Website) (map[string]string, error) {
	labels := map[string]string{}
	for _, tier := range website.Spec.Tiers {
		labels[tierDomain+tier] = ""
	}

	return labels, nil
}

func (r *WebsiteReconciler) wantedConfigMaps(_ context.Context, website *websitetypes.Website) ([]*applycorev1.ConfigMapApplyConfiguration, error) {
	wanted := make([]*applycorev1.ConfigMapApplyConfiguration, 0, len(website.Spec.Pages))
	for page, content := range website.Spec.Pages {
		wanted = append(wanted, applycorev1.ConfigMap(website.Name+"-"+page, "").WithData(map[string]string{"content": content}))
	}

	return wanted, nil
}

func (r *WebsiteReconciler) wantedDeployments(_ context.Context, website *websitetypes.Website) ([]*applyappsv1.DeploymentApplyConfiguration, error) {
	if website.Spec.Maintenance {
		return nil, nil
	}

	if website.Spec.Image == "" {
		return nil, Wait{Reason: "the website has no image", After: time.Minute}
	}

	labels := map[string]string{"website": website.Name}
	container := applycorev1.Container().
		WithName("web").
		WithImage(website.Spec.Image).
		WithPorts(applycorev1.ContainerPort().WithContainerPort(80))
	pod := applycorev1.PodTemplateSpec().
		WithLabels(labels).
		WithSpec(applycorev1.PodSpec().WithContainers(container))

	return []*applyappsv1.DeploymentApplyConfiguration{
		applyappsv1.Deployment(website.Name, "").WithSpec(applyappsv1.DeploymentSpec().
			WithSelector(applymetav1.LabelSelector().WithMatchLabels(labels)).
			WithTemplate(pod)),
	}, nil
}
