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

package restapi

import (
	"fmt"
	"math"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/pattern"
)

const (
	MustBePresent   = "is required"
	MustBeAFlag     = "must be true or false"
	MustBeAList     = "must be a list"
	MustBeANumber   = "must be a number"
	MustBeAText     = "must be a text"
	MustBeAnInteger = "must be an integer"
	MustBeAnObject  = "must be an object"
	MustBeUTF8      = "must be valid UTF-8"
	MustBeJSON      = "must be valid JSON"
	MustBeReadable  = "must arrive completely"
	MustFit         = "must fit its schema"

	PlaceIsTooLong = "A value has a wrong form, and its place is too long to show."
)

type RuleOfAText struct {
	Must  string
	Check string
}

type LanguageOfRules struct {
	Format  func(name string) string
	OneOf   func(values []string) string
	Length  func(shortest int, longest *int) string
	Pattern func(p *pattern.Pattern) string
}

func (b Bounds) RulesOfAText(in LanguageOfRules) []RuleOfAText {
	rules := []RuleOfAText{}

	if must := formats[b.Format].must; must != "" {
		rules = append(rules, RuleOfAText{must, in.Format(b.Format)})
	}

	if len(b.Enum) > 0 {
		rules = append(rules, RuleOfAText{mustBeOneOf(b.Enum), in.OneOf(b.Enum)})
	}

	shortest := 0
	if b.MinLength != nil {
		shortest = *b.MinLength
	}

	if shortest > 0 || b.MaxLength != nil {
		rules = append(rules, RuleOfAText{mustHaveLetters(shortest, b.MaxLength), in.Length(shortest, b.MaxLength)})
	}

	if b.Pattern != nil {
		rules = append(rules, RuleOfAText{"must match the pattern " + b.Pattern.Declared, in.Pattern(b.Pattern)})
	}

	return rules
}

func mustBeOneOf(values []string) string {
	if len(values) == 1 {
		return "must be " + values[0]
	}

	return "must be one of " + strings.Join(values, ", ")
}

func mustHaveLetters(shortest int, longest *int) string {
	characters := func(count int) string {
		if count == 1 {
			return "1 character"
		}

		return fmt.Sprintf("%d characters", count)
	}

	switch {
	case longest == nil:
		return "must have at least " + characters(shortest)
	case shortest == *longest:
		return "must have " + characters(shortest)
	case shortest == 0:
		return "must have at most " + characters(*longest)
	default:
		return fmt.Sprintf("must have %d to %s", shortest, characters(*longest))
	}
}

func (b Bounds) MustOfTheNumbers() string {
	lowest, highest := "", ""

	if b.Minimum != nil {
		lowest = b.Minimum.text
	}

	if b.Maximum != nil {
		highest = b.Maximum.text
	}

	return mustBeBetween(lowest, highest)
}

func (b Bounds) MustOfTheRange() string {
	floor, ceiling := b.Interval()
	lowest, highest := "", ""

	if floor != math.MinInt64 {
		lowest = fmt.Sprint(floor)
	}

	if ceiling != math.MaxInt64 {
		highest = fmt.Sprint(ceiling)
	}

	return mustBeBetween(lowest, highest)
}

func mustBeBetween(lowest, highest string) string {
	switch {
	case lowest == "" && highest == "":
		return ""
	case highest == "":
		return "must be at least " + lowest
	case lowest == "":
		return "must be at most " + highest
	case lowest == highest:
		return "must be " + lowest
	default:
		return "must be from " + lowest + " to " + highest
	}
}
