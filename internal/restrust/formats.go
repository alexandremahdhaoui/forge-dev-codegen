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

package restrust

import (
	"fmt"
	"math"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restapi"
)

type checkOfAFormat struct {
	name    string
	helpers []string
}

var checksOfFormats = map[string]checkOfAFormat{
	"byte":      {name: "is_base64", helpers: []string{isBase64}},
	"date":      {name: "is_date", helpers: []string{isDate, numberAt}},
	"date-time": {name: "is_date_time", helpers: []string{isDate, isDateTime, numberAt}},
	"uuid":      {name: "is_uuid", helpers: []string{isUUID}},
}

func shapeOfText(b restapi.Bounds) string {
	fault := b.FaultOfTheFormat()
	if fault == "" {
		return "Shape::Text"
	}

	return fmt.Sprintf("Shape::Format(%q, %s)", fault, checksOfFormats[b.Format].name)
}

func shapeOfInteger(b restapi.Bounds) string {
	fault := b.FaultOfTheRange()
	if fault == "" {
		return "Shape::Integer"
	}

	floor, ceiling := b.Interval()
	from, to := fmt.Sprint(floor), fmt.Sprint(ceiling)

	if floor == math.MinInt64 {
		from = "i64::MIN"
	}

	if ceiling == math.MaxInt64 {
		to = "i64::MAX"
	}

	return fmt.Sprintf("Shape::Within(%s, %s, %q)", from, to, fault)
}

func shapeOfNumber(b restapi.Bounds) string {
	fault := b.FaultOfTheNumbers()
	if fault == "" {
		return "Shape::Number"
	}

	lowest, highest := b.IntervalOfNumbers()

	return fmt.Sprintf("Shape::Between(%s, %s, %q)", numberInRust(lowest), numberInRust(highest), fault)
}

func numberInRust(number float64) string {
	switch text := fmt.Sprint(number); {
	case number == -math.MaxFloat64:
		return "f64::MIN"
	case number == math.MaxFloat64:
		return "f64::MAX"
	case strings.ContainsAny(text, ".e"):
		return text
	default:
		return text + ".0"
	}
}

const (
	isBase64 = `fn is_base64(text: &str) -> bool {
    let held = text.trim_end_matches('=');

    text.len().is_multiple_of(4)
        && text.len() - held.len() <= 2
        && held.bytes().all(|byte| byte.is_ascii_alphanumeric() || matches!(byte, b'+' | b'/'))
}`

	isDate = `fn is_date(text: &str) -> bool {
    let (Some(year), Some(month), Some(day)) = (number_at(text, 0, 4), number_at(text, 5, 2), number_at(text, 8, 2)) else {
        return false;
    };
    let is_leap_year = year.is_multiple_of(4) && (!year.is_multiple_of(100) || year.is_multiple_of(400));
    let days = match month {
        2 if is_leap_year => 29,
        2 => 28,
        4 | 6 | 9 | 11 => 30,
        _ => 31,
    };

    text.len() == 10
        && text.get(4..5) == Some("-")
        && text.get(7..8) == Some("-")
        && (1..=12).contains(&month)
        && (1..=days).contains(&day)
}`

	isDateTime = `fn is_date_time(text: &str) -> bool {
    let is_hour_and_minute = |clock: &str| {
        clock.len() == 5
            && clock.get(2..3) == Some(":")
            && number_at(clock, 0, 2).is_some_and(|hour| hour < 24)
            && number_at(clock, 3, 2).is_some_and(|minute| minute < 60)
    };
    let Some((date, clock)) = text.split_once('T') else {
        return false;
    };
    let (Some(start), Some(":"), Some(second), Some(rest)) = (clock.get(..5), clock.get(5..6), number_at(clock, 6, 2), clock.get(8..)) else {
        return false;
    };
    let zone = match rest.strip_prefix('.') {
        Some(fraction) if fraction.starts_with(|sign: char| sign.is_ascii_digit()) => {
            fraction.trim_start_matches(|sign: char| sign.is_ascii_digit())
        }
        _ => rest,
    };

    is_date(date)
        && is_hour_and_minute(start)
        && second < 60
        && (zone == "Z" || zone.strip_prefix(['+', '-']).is_some_and(is_hour_and_minute))
}`

	isUUID = `fn is_uuid(text: &str) -> bool {
    text.len() == 36
        && text.bytes().enumerate().all(|(at, byte)| match at {
            8 | 13 | 18 | 23 => byte == b'-',
            _ => byte.is_ascii_hexdigit(),
        })
}`

	numberAt = `fn number_at(text: &str, start: usize, length: usize) -> Option<u32> {
    let digits = text.get(start..start + length)?;

    digits.bytes().all(|byte| byte.is_ascii_digit()).then(|| digits.parse().ok())?
}`
)
