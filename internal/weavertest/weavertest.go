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

package weavertest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/observability"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	addressOfReleases = "https://github.com/open-telemetry/weaver/releases/download/v0.30.0/"
	addressOfNames    = "https://github.com/open-telemetry/semantic-conventions/archive/refs/tags/v1.46.0.tar.gz"
	checksumOfNames   = "99c28b9b192ba62c64204b0475592e44294785919d32ea5f7c2ed92ce1abf665"
	longestDownload   = 2 * time.Minute
	longestStart      = 30 * time.Second
)

var releases = map[string]struct{ name, checksum string }{
	"linux/amd64": {"weaver-x86_64-unknown-linux-musl", "4ad17812657d1066a6cb4c2d41ae079cea9d201424f3654ef20d7bad9f827367"},
	"linux/arm64": {"weaver-aarch64-unknown-linux-musl", "f322168b876c5a9e1373cbcbdcca5f096f3f124b5776f9f867c18b6d2e44c6a6"},
}

var hints = []string{"not_stable", "missing_namespace", "conditionally_required_attribute_not_present"}

var listening = regexp.MustCompile(`(?s)OTLP HTTP listener started on (\S+)\n.*POST to http://(\S+)/stop\n`)

type LiveCheck struct {
	URL     string
	admin   string
	command *exec.Cmd
	report  bytes.Buffer
	log     logOfWeaver
	ended   chan error
}

type logOfWeaver struct {
	urls chan [2]string

	lock        sync.Mutex
	text        bytes.Buffer
	isListening bool
}

func download(address, checksum string) ([]byte, error) {
	answer, err := (&http.Client{Timeout: longestDownload}).Get(address)
	if err != nil {
		return nil, fmt.Errorf("downloading %s: %w", address, err)
	}

	defer func() { _ = answer.Body.Close() }()

	if answer.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("downloading %s: status %s", address, answer.Status)
	}

	content, err := io.ReadAll(answer.Body)
	if err != nil {
		return nil, fmt.Errorf("downloading %s: %w", address, err)
	}

	if sum := sha256.Sum256(content); hex.EncodeToString(sum[:]) != checksum {
		return nil, fmt.Errorf("downloading %s: the checksum is %x and not %s", address, sum, checksum)
	}

	return content, nil
}

func unpacked(t *testing.T, address, checksum string) string {
	t.Helper()

	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}

	cache = filepath.Join(cache, "forge-dev-codegen", "weavertest")
	place := filepath.Join(cache, checksum)

	if _, err := os.Stat(place); err == nil {
		return place
	}

	content, err := download(address, checksum)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}

	unfinished, err := os.MkdirTemp(cache, "unfinished-")
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = os.RemoveAll(unfinished) }()

	format := "--gzip"
	if strings.HasSuffix(address, ".xz") {
		format = "--xz"
	}

	unpack := exec.Command("tar", "--extract", format, "--file", "-", "--strip-components", "1", "--directory", unfinished)
	unpack.Stdin = bytes.NewReader(content)

	if out, err := unpack.CombinedOutput(); err != nil {
		t.Fatalf("unpacking %s: %v\n%s", address, err, out)
	}

	if err := os.Rename(unfinished, place); err != nil {
		if _, isThere := os.Stat(place); isThere != nil {
			t.Fatal(err)
		}
	}

	return place
}

func program(t *testing.T) string {
	t.Helper()

	platform := runtime.GOOS + "/" + runtime.GOARCH

	release, isKnown := releases[platform]
	if !isKnown {
		t.Skipf("weavertest names no weaver for %s", platform)
	}

	return filepath.Join(unpacked(t, addressOfReleases+release.name+".tar.xz", release.checksum), "weaver")
}

func registryOf(t *testing.T, measurements string) string {
	t.Helper()

	registry := t.TempDir()
	programtest.Write(t, registry, observability.CatalogFile, measurements)
	programtest.Write(t, registry, "manifest.yaml", "schema_url: https://example.com/program/0.1.0\n"+
		"description: The measurements of a test program\n"+
		"stability: development\n"+
		"dependencies:\n"+
		"  - schema_url: https://opentelemetry.io/schemas/semconv-dev/1.46.0-dev\n"+
		"    registry_path: "+filepath.Join(unpacked(t, addressOfNames, checksumOfNames), "model")+"\n")

	return registry
}

func (l *logOfWeaver) Write(part []byte) (int, error) {
	l.lock.Lock()
	defer l.lock.Unlock()

	_, _ = l.text.Write(part)

	if found := listening.FindStringSubmatch(l.text.String()); found != nil && !l.isListening {
		l.isListening = true
		l.urls <- [2]string{"http://" + found[1], "http://" + found[2]}
	}

	return len(part), nil
}

func (l *logOfWeaver) String() string {
	l.lock.Lock()
	defer l.lock.Unlock()

	return l.text.String()
}

func Start(t *testing.T, measurements string) *LiveCheck {
	t.Helper()

	check, err := start(t, measurements)
	if err != nil {
		t.Fatal(err)
	}

	return check
}

func start(t *testing.T, measurements string) (*LiveCheck, error) {
	t.Helper()

	check := &LiveCheck{log: logOfWeaver{urls: make(chan [2]string, 1)}, ended: make(chan error, 1)}

	check.command = exec.Command(program(t), "registry", "live-check", "--registry", registryOf(t, measurements),
		"--input-source", "otlp", "--otlp-grpc-address", "127.0.0.1", "--otlp-grpc-port", "0", "--otlp-http-port", "0",
		"--admin-port", "0", "--inactivity-timeout", "600", "--format", "json", "--no-stream", "--fail-on", "none")
	check.command.Stdout, check.command.Stderr = &check.report, &check.log

	if err := check.command.Start(); err != nil {
		return nil, fmt.Errorf("starting weaver: %w", err)
	}

	go func() { check.ended <- check.command.Wait() }()

	t.Cleanup(func() { _ = check.command.Process.Kill() })

	select {
	case urls := <-check.log.urls:
		check.URL, check.admin = urls[0], urls[1]

		return check, nil
	case err := <-check.ended:
		return nil, fmt.Errorf("weaver ended before it listened: %v\n%s", err, check.log.String())
	case <-time.After(longestStart):
		_ = check.command.Process.Kill()
		ending := <-check.ended

		return nil, fmt.Errorf("weaver does not listen after %s, and it ended with %v\n%s", longestStart, ending, check.log.String())
	}
}

func (c *LiveCheck) Faults(t *testing.T, metrics ...string) []string {
	t.Helper()

	answer, err := http.Post(c.admin+"/stop", "", nil)
	if err != nil {
		t.Fatal(err)
	}

	_ = answer.Body.Close()

	if err := <-c.ended; err != nil {
		t.Fatalf("weaver ends with %v\n%s", err, c.log.String())
	}

	var report any
	if err := json.Unmarshal(c.report.Bytes(), &report); err != nil {
		t.Fatalf("the report of weaver is no JSON: %v\n%s\n%s", err, c.report.String(), c.log.String())
	}

	faults, seen := []string{}, []string{}
	collect(report, &faults, &seen)

	for _, metric := range metrics {
		if !slices.Contains(seen, metric) {
			faults = append(faults, "weaver received no metric "+metric)
		}
	}

	slices.Sort(faults)

	return slices.Compact(faults)
}

func isOwnErrorType(id string, finding map[string]any) bool {
	context, _ := finding["context"].(map[string]any)

	return id == "undefined_enum_variant" && context["attribute_key"] == "error.type"
}

func collect(value any, faults, metrics *[]string) {
	switch held := value.(type) {
	case []any:
		for _, entry := range held {
			collect(entry, faults, metrics)
		}
	case map[string]any:
		if metric, isMetric := held["metric"].(map[string]any); isMetric {
			*metrics = append(*metrics, fmt.Sprint(metric["name"]))
		}

		if id, isFinding := held["id"].(string); isFinding && held["level"] != nil && !slices.Contains(hints, id) && !isOwnErrorType(id, held) {
			*faults = append(*faults, fmt.Sprintf("%s: %v", id, held["message"]))
		}

		for _, entry := range held {
			collect(entry, faults, metrics)
		}
	}
}
