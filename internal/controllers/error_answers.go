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
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/surface"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	ContentTypeOfAnError = "application/problem+json"
	NoOwnType            = "about:blank"
	PlaceOfOwnTypes      = "/errors/"

	ValueHasWrongForm = "valueHasWrongForm"
	ValueIsMissing    = "valueIsMissing"

	MostListedMistakes    = 100
	LongestListOfMistakes = 16_384
	LongestNameInAMistake = 64

	shortestNameOfAValue = 3
)

type StandardError struct {
	Name       string
	Title      string
	HTTPStatus int
}

var titlesOfStatuses = map[int]string{
	http.StatusBadRequest:                   "Bad Request",
	http.StatusUnauthorized:                 "Unauthorized",
	http.StatusPaymentRequired:              "Payment Required",
	http.StatusForbidden:                    "Forbidden",
	http.StatusNotFound:                     "Not Found",
	http.StatusMethodNotAllowed:             "Method Not Allowed",
	http.StatusNotAcceptable:                "Not Acceptable",
	http.StatusProxyAuthRequired:            "Proxy Authentication Required",
	http.StatusRequestTimeout:               "Request Timeout",
	http.StatusConflict:                     "Conflict",
	http.StatusGone:                         "Gone",
	http.StatusLengthRequired:               "Length Required",
	http.StatusPreconditionFailed:           "Precondition Failed",
	http.StatusRequestEntityTooLarge:        "Content Too Large",
	http.StatusRequestURITooLong:            "URI Too Long",
	http.StatusUnsupportedMediaType:         "Unsupported Media Type",
	http.StatusRequestedRangeNotSatisfiable: "Range Not Satisfiable",
	http.StatusExpectationFailed:            "Expectation Failed",
	http.StatusMisdirectedRequest:           "Misdirected Request",
	http.StatusUnprocessableEntity:          "Unprocessable Content",
	http.StatusUpgradeRequired:              "Upgrade Required",
	http.StatusPreconditionRequired:         "Precondition Required",
	http.StatusTooManyRequests:              "Too Many Requests",
	http.StatusRequestHeaderFieldsTooLarge:  "Request Header Fields Too Large",
	http.StatusInternalServerError:          "Internal Server Error",
	http.StatusNotImplemented:               "Not Implemented",
	http.StatusBadGateway:                   "Bad Gateway",
	http.StatusServiceUnavailable:           "Service Unavailable",
	http.StatusGatewayTimeout:               "Gateway Timeout",
	http.StatusHTTPVersionNotSupported:      "HTTP Version Not Supported",
}

var (
	RequestNotValid = DeclaredError{Name: "requestNotValid", HTTPStatus: http.StatusBadRequest}

	Unauthorized        = standardError(http.StatusUnauthorized)
	RequestTimeout      = standardError(http.StatusRequestTimeout)
	InternalServerError = standardError(http.StatusInternalServerError)
	ServiceUnavailable  = standardError(http.StatusServiceUnavailable)

	fieldsOfAnErrorAnswer  = []string{"detail", "errors", "instance", "status", "title", "type"}
	ownErrorsOfAServer     = []string{RequestNotValid.Name, ValueHasWrongForm, ValueIsMissing}
	statusesWithARetry     = []int{http.StatusTooManyRequests, http.StatusServiceUnavailable}
	statusesAboutTheTicket = []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden}
)

var functionsOfAnErrorInRust = []string{"answer", "error_type", "from", "into_source", "login_refused", "unavailable", "with_hidden"}

func FunctionOfAnErrorInRust(name string) (string, error) {
	if !slices.Contains(functionsOfAnErrorInRust, name) {
		return "", fmt.Errorf("the function %s of an error is not in the list of the names that an author cannot use", name)
	}

	return name, nil
}

func standardError(status int) StandardError {
	title := titlesOfStatuses[status]

	return StandardError{Name: surface.Camel(strings.ToLower(title)), Title: title, HTTPStatus: status}
}

func StandardErrors() []StandardError {
	standard := make([]StandardError, 0, len(titlesOfStatuses))
	for status := range titlesOfStatuses {
		standard = append(standard, standardError(status))
	}

	slices.SortFunc(standard, func(a, b StandardError) int { return a.HTTPStatus - b.HTTPStatus })

	return standard
}

func StandardErrorNamed(name string) (StandardError, error) {
	standard, known := find(StandardErrors(), func(e StandardError) bool { return e.Name == name })
	if !known {
		return standard, fmt.Errorf("RFC 9110 has no error %s", name)
	}

	return standard, nil
}

func ErrorsNotAboutTheTicket() []string {
	names := []string{}

	for _, standard := range StandardErrors() {
		if !slices.Contains(statusesAboutTheTicket, standard.HTTPStatus) {
			names = append(names, standard.Name)
		}
	}

	return names
}

func TitleOf(name string) string {
	words := strings.ReplaceAll(rustname.Snake(name), "_", " ")

	return strings.ToUpper(words[:1]) + words[1:]
}

func refuseAReservedName(name string) error {
	snake := rustname.Snake(name)

	if slices.Contains(functionsOfAnErrorInRust, snake) {
		return fmt.Errorf("the name is reserved, the generator writes the function %s", snake)
	}

	for _, own := range ownErrorsOfAServer {
		if rustname.Snake(own) == snake {
			return fmt.Errorf("the name is reserved, a server gives the error %s itself", own)
		}
	}

	for _, standard := range StandardErrors() {
		if rustname.Snake(standard.Name) == snake {
			return fmt.Errorf("the name is reserved, %s is the standard error with the status %d. Choose a name that says what happened, for example roomIsTaken", standard.Name, standard.HTTPStatus)
		}
	}

	return nil
}

func (e DeclaredError) checkAnswer(servesGRPC bool) []error {
	mistakes := []error{}

	if _, hasACode := GRPCCodeOf(e.HTTPStatus); servesGRPC && !hasACode {
		mistakes = append(mistakes, refusal.At(fmt.Errorf("httpStatus is %d, and gRPC has no code for this status, a program with a gRPC server takes one of %s", e.HTTPStatus, statusesOfGRPC()), "httpStatus"))
	}

	if e.RetryAfter > 0 && !slices.Contains(statusesWithARetry, e.HTTPStatus) {
		mistakes = append(mistakes, refusal.At(fmt.Errorf("retryAfter says when a new request makes sense, and only an error with httpStatus 429 or 503 has it. Remove the line or change httpStatus %d", e.HTTPStatus), "retryAfter"))
	}

	for _, value := range e.Values() {
		switch {
		case slices.Contains(fieldsOfAnErrorAnswer, value):
			mistakes = append(mistakes, refusal.At(fmt.Errorf("the value {%s} has the name of a standard field of an error answer, the standard fields are %s. Choose another name", value, strings.Join(fieldsOfAnErrorAnswer, ", ")), "message"))
		case len(value) < shortestNameOfAValue:
			mistakes = append(mistakes, refusal.At(fmt.Errorf("the value {%s} is a field of the error answer, and RFC 9457 wants names with at least %d letters. Choose a longer name", value, shortestNameOfAValue), "message"))
		}
	}

	return mistakes
}

func secondsOf(retryAfter string) (int, error) {
	pause, err := time.ParseDuration(retryAfter)
	if err != nil || pause < time.Second || pause%time.Second != 0 {
		return 0, refusal.At(fmt.Errorf("retryAfter is %q, and it is a time in whole seconds such as 60s or 1m30s", retryAfter), "retryAfter")
	}

	return int(pause / time.Second), nil
}
