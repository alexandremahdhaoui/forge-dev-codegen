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

package clippylist

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	startsFromNothing = "starts from nothing"
	needsAValue       = "needs a value"
)

var sourcesOfModule = map[string][]string{
	"std::env":               {"env.rs"},
	"std::fs":                {"fs.rs"},
	"std::hash":              {"hash/random.rs"},
	"std::io":                {"io/stdio.rs", "io/pipe.rs"},
	"std::net":               {"net/mod.rs", "net/socket_addr.rs", "net/tcp.rs", "net/udp.rs"},
	"std::os::unix::fs":      {"os/unix/fs.rs"},
	"std::os::unix::net":     {"os/unix/net/addr.rs", "os/unix/net/datagram.rs", "os/unix/net/listener.rs", "os/unix/net/stream.rs"},
	"std::os::unix::process": {"os/unix/process.rs"},
	"std::os::windows::fs":   {"os/windows/fs.rs"},
	"std::path":              {"path.rs"},
	"std::process":           {"process.rs"},
	"std::thread":            {"thread/mod.rs", "thread/functions.rs", "thread/builder.rs", "thread/scoped.rs", "thread/current.rs"},
	"std::time":              {"time.rs"},
}

var (
	implRe     = regexp.MustCompile(`^(?:unsafe )?impl(?:<.*?>)? (?:([A-Za-z0-9_:]+)(?:<.*?>)? for )?&?(?:mut )?(?:[a-z_]+::)*([A-Za-z0-9_]+)`)
	traitRe    = regexp.MustCompile(`^pub (?:impl\([a-z]+\) )?(?:unsafe )?trait ([A-Za-z0-9_]+)`)
	functionRe = regexp.MustCompile(`^(\s*)(pub )?(?:const )?(?:unsafe )?fn ([a-z0-9_]+)`)
	receiverRe = regexp.MustCompile(`\(\s*(?:&(?:'[a-z_]+ )?)?(?:mut )?self\b`)
	diskRe     = regexp.MustCompile(`\b(?:fs|sys|env)::`)
)

func functionsOfStd(source string) (map[string]string, error) {
	functions := map[string]string{}

	for module, files := range sourcesOfModule {
		for _, file := range files {
			content, err := os.ReadFile(filepath.Join(source, file))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}

			if err != nil {
				return nil, fmt.Errorf("reading the source of %s: %w", module, err)
			}

			for name, reach := range functionsOf(module, string(content)) {
				functions[name] = reach
			}
		}
	}

	return functions, nil
}

func functionsOf(module, content string) map[string]string {
	functions := map[string]string{}
	lines := strings.Split(content, "\n")
	owner, inTrait, ofTraitImpl := "", false, false
	attributes, attributeOpen := "", false

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)

		if attributeOpen || strings.HasPrefix(trimmed, "#[") {
			attributes += trimmed
			attributeOpen = !strings.HasSuffix(trimmed, "]") && !strings.Contains(trimmed, "] //")

			continue
		}

		if strings.HasPrefix(trimmed, "//") || trimmed == "" {
			continue
		}

		if match := traitRe.FindStringSubmatch(line); match != nil {
			owner, inTrait = match[1]+"::", true
		} else if match := implRe.FindStringSubmatch(line); match != nil {
			owner, ofTraitImpl = match[2]+"::", match[1] != ""
		}

		match := functionRe.FindStringSubmatch(line)
		stable := !strings.Contains(attributes, "#[unstable")
		attributes = ""

		declared := match != nil && stable && !ofTraitImpl && (match[2] != "" || inTrait)
		if declared && (match[1] == "") == (owner == "") && len(match[1]) <= len("    ") {
			functions[module+"::"+owner+match[3]] = reachOf(lines[i:], owner, content)
		}

		if !strings.HasPrefix(line, " ") && strings.HasSuffix(line, "}") {
			owner, inTrait, ofTraitImpl = "", false, false
		}
	}

	return functions
}

func reachOf(lines []string, owner, content string) string {
	indent := lines[0][:len(lines[0])-len(strings.TrimLeft(lines[0], " "))]
	signature, body := "", ""

	for i, line := range lines {
		if signature == "" && strings.ContainsAny(line, "{;") {
			signature = strings.Join(lines[:i+1], " ")
		}

		body += line + "\n"

		closed := line == indent+"}" || i == 0 && strings.HasSuffix(line, "}")
		if closed || signature != "" && strings.HasSuffix(line, ";") && !strings.Contains(signature, "{") {
			break
		}
	}

	if !receiverRe.MatchString(signature) {
		return startsFromNothing
	}

	textHasIt := strings.Contains(content, "impl "+strings.TrimSuffix(owner, "::")+" for str")
	pathReachesTheDisk := owner == "Path::" && diskRe.MatchString(body)
	constantHasIt := owner == "SystemTime::" && strings.Contains(body, "::now()")

	if textHasIt || pathReachesTheDisk || constantHasIt {
		return startsFromNothing
	}

	return needsAValue
}

func render(functions map[string]string) string {
	lines := make([]string, 0, len(functions))
	for name, reach := range functions {
		lines = append(lines, name+" "+reach+"\n")
	}

	sort.Strings(lines)

	return strings.Join(lines, "")
}
