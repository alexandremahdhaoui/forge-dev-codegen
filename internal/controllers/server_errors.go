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
	"maps"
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

type ServerError struct {
	Type       string
	HTTPStatus int
}

var (
	RequestNotValid    = ServerError{Type: "requestNotValid", HTTPStatus: http.StatusBadRequest}
	LoginMissing       = ServerError{Type: "loginMissing", HTTPStatus: http.StatusUnauthorized}
	LoginRefused       = ServerError{Type: "loginRefused", HTTPStatus: http.StatusUnauthorized}
	PathNotFound       = ServerError{Type: "pathNotFound", HTTPStatus: http.StatusNotFound}
	MethodNotAllowed   = ServerError{Type: "methodNotAllowed", HTTPStatus: http.StatusMethodNotAllowed}
	BodyTooLarge       = ServerError{Type: "bodyTooLarge", HTTPStatus: http.StatusRequestEntityTooLarge}
	ContentTypeNotJSON = ServerError{Type: "contentTypeNotJson", HTTPStatus: http.StatusUnsupportedMediaType}
	InternalError      = ServerError{Type: "internalError", HTTPStatus: http.StatusInternalServerError}
	Unavailable        = ServerError{Type: "unavailable", HTTPStatus: http.StatusServiceUnavailable}
)

func ServerErrors() map[string]ServerError {
	byType := map[string]ServerError{}

	for _, e := range []ServerError{
		RequestNotValid, LoginMissing, LoginRefused, PathNotFound, MethodNotAllowed, BodyTooLarge, ContentTypeNotJSON, InternalError, Unavailable,
	} {
		byType[e.Type] = e
	}

	return byType
}

func TypesNotAboutTheTicket() []string {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(ServerErrors())), func(errorType string) bool {
		return errorType == RequestNotValid.Type || errorType == LoginRefused.Type
	})
}

type GRPCCode struct {
	Name         string
	HTTPStatuses []int
}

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
		if err := declared.checkStatus(s.AnswersErrors, servesGRPC); err != nil {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("error %q: %w", declared.Name, err), "errors", declared.Name))
		}
	}

	return errors.Join(mistakes...)
}

func (e DeclaredError) checkStatus(answersErrors, servesGRPC bool) error {
	_, hasACode := GRPCCodeOf(e.HTTPStatus)

	switch {
	case answersErrors && e.HTTPStatus == 0:
		return errors.New("it has no httpStatus, and the server of the program answers with this status. Add a line such as httpStatus: 404")
	case !answersErrors && e.HTTPStatus != 0:
		return refusal.At(errors.New("httpStatus has no effect, because the program has no driver of the kind rest or grpc. Remove the line"), "httpStatus")
	case servesGRPC && !hasACode:
		return refusal.At(fmt.Errorf("httpStatus is %d, and gRPC has no code for this status, a program with a gRPC server takes one of %s", e.HTTPStatus, statusesOfGRPC()), "httpStatus")
	default:
		return nil
	}
}
