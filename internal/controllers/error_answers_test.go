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

package controllers_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
)

func TestNoErrorTakesTheNameOfAStandardErrorOrOfAnErrorThatTheServerGivesItself(t *testing.T) {
	reserved := map[string]string{
		"requestNotValid":   "a server gives the error requestNotValid itself",
		"valueIsMissing":    "a server gives the error valueIsMissing itself",
		"valueHasWrongForm": "a server gives the error valueHasWrongForm itself",
		"answer":            "the generator writes the function answer",
	}

	for _, standard := range controllers.StandardErrors() {
		reserved[standard.Name] = standard.Name + " is the standard error with the status "
	}

	for name, want := range reserved {
		_, err := readWithDrivers(t, strings.Replace(program, "  chatIsUnknown:\n", "  "+name+":\n", 1), "rest")
		if err == nil || !strings.Contains(err.Error(), "the name is reserved, "+want) {
			t.Errorf("the error %s gives %v, want %s", name, err, want)
		}
	}
}

func TestAStandardErrorHasItsStandardNameAsOneWord(t *testing.T) {
	for _, want := range []controllers.StandardError{
		{Name: "internalServerError", Title: "Internal Server Error", HTTPStatus: 500},
		{Name: "contentTooLarge", Title: "Content Too Large", HTTPStatus: 413},
		{Name: "uriTooLong", Title: "URI Too Long", HTTPStatus: 414},
		{Name: "gone", Title: "Gone", HTTPStatus: 410},
	} {
		if got, err := controllers.StandardErrorNamed(want.Name); err != nil || got != want {
			t.Errorf("the error %s is %+v and the error is %v", want.Name, got, err)
		}
	}
}

func TestTheTitleOfAnErrorIsItsNameInWords(t *testing.T) {
	for name, want := range map[string]string{"cardIsExpired": "Card is expired", "requestNotValid": "Request not valid", "closed": "Closed"} {
		if got := controllers.TitleOf(name); got != want {
			t.Errorf("the error %s has the title %q, want %q", name, got, want)
		}
	}
}

func TestOnlyAnErrorThatSaysNothingAboutTheTicketIsAFailureOfTheLoginServer(t *testing.T) {
	names := controllers.ErrorsNotAboutTheTicket()

	for name, isAFailure := range map[string]bool{
		"serviceUnavailable": true, "internalServerError": true, "notFound": true, "badGateway": true,
		"unauthorized": false, "forbidden": false, "badRequest": false, "requestNotValid": false, "ticketIsTooOld": false,
	} {
		if slices.Contains(names, name) != isAFailure {
			t.Errorf("the error %s is a failure of the login server: %t, want %t", name, !isAFailure, isAFailure)
		}
	}
}

func TestAnAnswerRefusesAValueOrATimeThatTheStandardForbids(t *testing.T) {
	const statusAndMessage = "    httpStatus: 404\n    message: 'no chat has the reference \"{reference}\"'\n"

	for name, test := range map[string]struct {
		entry string
		kinds []string
		want  []string
	}{
		"a time for a new request": {
			"    httpStatus: 503\n    message: the chat is closed\n    retryAfter: 1m30s\n", []string{"rest"}, nil,
		},
		"a time with a status that promises nothing": {
			"    httpStatus: 404\n    message: the chat is closed\n    retryAfter: 60s\n",
			[]string{"rest"},
			[]string{"only an error with httpStatus 429 or 503 has it. Remove the line or change httpStatus 404"},
		},
		"a time below one second": {
			"    httpStatus: 503\n    message: the chat is closed\n    retryAfter: 500ms\n",
			[]string{"rest"},
			[]string{`retryAfter is "500ms", and it is a time in whole seconds such as 60s`},
		},
		"a time with a part of a second": {
			"    httpStatus: 503\n    message: the chat is closed\n    retryAfter: 1.5s\n",
			[]string{"rest"},
			[]string{`retryAfter is "1.5s", and it is a time in whole seconds such as 60s`},
		},
		"a status and a time without a server": {
			"    httpStatus: 503\n    message: the chat is closed\n    retryAfter: 60s\n",
			[]string{"cli"},
			[]string{"httpStatus has no effect", "retryAfter has no effect"},
		},
		"values with the names of standard fields": {
			"    httpStatus: 404\n    message: 'the chat {title} has the state {status}'\n",
			[]string{"rest"},
			[]string{"the value {title} has the name of a standard field", "the value {status} has the name of a standard field"},
		},
		"a value with a short name": {
			"    httpStatus: 404\n    message: 'no chat has the id {id}'\n",
			[]string{"grpc"},
			[]string{"the value {id} is a field of the error answer, and RFC 9457 wants names with at least 3 letters. Choose a longer name"},
		},
		"a value with a short name in a command": {
			"    message: 'no chat has the id {id}'\n", []string{"cli"}, nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			changed := strings.Replace(program, statusAndMessage, test.entry, 1)
			if changed == program {
				t.Fatal("the program of the test has no such error")
			}

			spec, err := readWithDrivers(t, changed, test.kinds...)

			for _, want := range test.want {
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("got  %v\nwant %s", err, want)
				}
			}

			if len(test.want) == 0 && err != nil {
				t.Fatal(err)
			}

			if name == "a time for a new request" && spec.Errors[0].RetryAfter != 90 {
				t.Errorf("a new request makes sense after %d seconds, want 90", spec.Errors[0].RetryAfter)
			}
		})
	}
}
