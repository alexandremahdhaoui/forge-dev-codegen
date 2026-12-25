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
	"fmt"
	"os"

	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"

	"example.org/website/internal/controller/websitecontroller"
	"example.org/website/internal/types/websitetypes"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	log := zap.New()
	ctrl.SetLogger(log)

	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{clientgoscheme.AddToScheme, websitetypes.AddToScheme} {
		if err := add(scheme); err != nil {
			return fmt.Errorf("registering the kinds: %w", err)
		}
	}

	config, err := ctrl.GetConfig()
	if err != nil {
		return fmt.Errorf("reading the address of the API server: %w", err)
	}

	manager, err := ctrl.NewManager(config, ctrl.Options{Scheme: scheme, Logger: log})
	if err != nil {
		return fmt.Errorf("creating the manager: %w", err)
	}

	if err := (&websitecontroller.WebsiteReconciler{Log: log}).SetupWithManager(manager); err != nil {
		return err
	}

	if err := manager.Start(ctrl.SetupSignalHandler()); err != nil {
		return fmt.Errorf("running the manager: %w", err)
	}

	return nil
}
