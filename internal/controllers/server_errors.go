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

package controllers

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
)

const (
	kindREST = "rest"
	kindGRPC = "grpc"
)

var driverDirectories = map[Language]string{Rust: goldenpath.DriverDirectory, Go: goldenpath.GoDriverDirectory}

type GRPCCode struct {
	Name         string
	HTTPStatuses []int
}

func (c GRPCCode) StandardError() StandardError { return standardError(c.HTTPStatuses[0]) }

func GRPCCodes() []GRPCCode {
	return []GRPCCode{
		{"InvalidArgument", []int{http.StatusBadRequest, http.StatusUnprocessableEntity}},
		{"Unauthenticated", []int{http.StatusUnauthorized}},
		{"PermissionDenied", []int{http.StatusForbidden}},
		{"NotFound", []int{http.StatusNotFound}},
		{"FailedPrecondition", []int{http.StatusConflict}},
		{"ResourceExhausted", []int{http.StatusTooManyRequests}},
		{"Unimplemented", []int{http.StatusNotImplemented}},
		{"Unavailable", []int{http.StatusServiceUnavailable}},
	}
}

func GRPCCodeOf(httpStatus int) (string, bool) {
	code, known := find(GRPCCodes(), func(c GRPCCode) bool { return slices.Contains(c.HTTPStatuses, httpStatus) })

	return code.Name, known
}

func statusesOfGRPC() string {
	statuses := []int{}
	for _, code := range GRPCCodes() {
		statuses = append(statuses, code.HTTPStatuses...)
	}

	slices.Sort(statuses)

	return namesOf(statuses, strconv.Itoa)
}

func (l Language) kindsOfDrivers(rootDir string) ([]string, error) {
	cells, err := filepath.Glob(filepath.Join(rootDir, filepath.FromSlash(driverDirectories[l]), "*", rootConfig))
	if err != nil {
		return nil, fmt.Errorf("finding the drivers: %w", err)
	}

	kinds := []string{}

	for _, cell := range cells {
		source, err := os.ReadFile(cell)
		if err != nil {
			return nil, fmt.Errorf("reading the kind of a driver: %w", err)
		}

		var config struct {
			Kind string `json:"kind"`
		}
		if err := yaml12.Decode(source, &config); err != nil {
			return nil, refusal.InAnotherFile(fmt.Errorf("reading the kind of the driver in %s: %w", cell, err))
		}

		kinds = append(kinds, config.Kind)
	}

	return kinds, nil
}

func (s *Spec) checkStatuses(rootDir string) error {
	if rootDir == "" {
		return nil
	}

	kinds, err := s.language.kindsOfDrivers(rootDir)
	if err != nil {
		return err
	}

	servesGRPC := slices.Contains(kinds, kindGRPC)
	s.AnswersErrors = servesGRPC || slices.Contains(kinds, kindREST)

	mistakes := []error{}

	for _, declared := range s.Errors {
		for _, err := range declared.checkStatus(s.AnswersErrors, servesGRPC) {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("error %q: %w", declared.Name, err), "errors", declared.Name))
		}
	}

	return errors.Join(mistakes...)
}

func (e DeclaredError) checkStatus(answersErrors, servesGRPC bool) []error {
	mistakes := []error{}

	switch {
	case answersErrors && e.HTTPStatus == 0:
		return []error{errors.New("it has no httpStatus, and the server of the program answers with this status. Add a line such as httpStatus: 404")}
	case answersErrors:
		return e.checkAnswer(servesGRPC)
	case e.HTTPStatus != 0:
		mistakes = append(mistakes, withoutEffect("httpStatus"))
	}

	if e.RetryAfter != 0 {
		mistakes = append(mistakes, withoutEffect("retryAfter"))
	}

	return mistakes
}

func withoutEffect(key string) error {
	return refusal.At(fmt.Errorf("%s has no effect, because the program has no driver of the kind rest or grpc. Remove the line", key), key)
}
