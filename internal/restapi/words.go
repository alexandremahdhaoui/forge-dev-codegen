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

package restapi

import (
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
)

func WordsOfErrors(more template.FuncMap) template.FuncMap {
	words := template.FuncMap{
		"longestListOfMistakes": func() int { return controllers.LongestListOfMistakes },
		"longestNameInAMistake": func() int { return controllers.LongestNameInAMistake },
		"mostListedMistakes":    func() int { return controllers.MostListedMistakes },
		"standardErrors":        controllers.StandardErrors,
	}

	for name, word := range map[string]string{
		"contentTypeOfAnError": controllers.ContentTypeOfAnError,
		"internalServerError":  controllers.InternalServerError.Name,
		"noOwnType":            controllers.NoOwnType,

		"internalServerErrorTitle": controllers.InternalServerError.Title,

		"placeOfOwnTypes":      controllers.PlaceOfOwnTypes,
		"requestNotValid":      controllers.RequestNotValid.Name,
		"requestNotValidTitle": controllers.TitleOf(controllers.RequestNotValid.Name),
		"serviceUnavailable":   controllers.ServiceUnavailable.Name,
		"valueHasWrongForm":    controllers.PlaceOfOwnTypes + controllers.ValueHasWrongForm,
		"valueIsMissing":       controllers.PlaceOfOwnTypes + controllers.ValueIsMissing,

		"mustBePresent":   MustBePresent,
		"mustBeAFlag":     MustBeAFlag,
		"mustBeAList":     MustBeAList,
		"mustBeANumber":   MustBeANumber,
		"mustBeAText":     MustBeAText,
		"mustBeAnInteger": MustBeAnInteger,
		"mustBeAnObject":  MustBeAnObject,
		"mustBeUTF8":      MustBeUTF8,
		"mustBeJSON":      MustBeJSON,
		"mustBeReadable":  MustBeReadable,
		"mustFit":         MustFit,
		"placeIsTooLong":  PlaceIsTooLong,
	} {
		words[name] = func() string { return word }
	}

	for name, function := range more {
		words[name] = function
	}

	return words
}
