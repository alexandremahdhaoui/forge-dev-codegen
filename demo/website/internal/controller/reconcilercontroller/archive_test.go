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

package reconcilercontroller

import (
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const (
	serverPlatform = "linux/amd64"
	serverURL      = "https://github.com/kubernetes-sigs/controller-tools/releases/download/envtest-v1.38.0/envtest-v1.38.0-linux-amd64.tar.gz"
	serverDigest   = "ee813fab60c2e8bcfbabf09a725f7078738fcacecefb1fb2e2e5a50799631311ee17503830f502033fc345098023c7d492420332898d573667e68417073a17c9"
)

func serverPrograms(t *testing.T) string {
	t.Helper()

	must(t, refuseSystem(runtime.GOOS+"/"+runtime.GOARCH))

	cache, err := os.UserCacheDir()
	must(t, err)

	archive, err := cachedArchive(filepath.Join(cache, "envtest"), serverURL, serverDigest)
	must(t, err)

	programs := t.TempDir()
	must(t, unpack(archive, programs))

	return programs
}

func refuseSystem(platform string) error {
	if platform != serverPlatform {
		return fmt.Errorf("this test needs %s, because the API server is pinned for this system, and this machine is %s", serverPlatform, platform)
	}

	if _, err := exec.LookPath("tar"); err != nil {
		return fmt.Errorf("this test needs the program tar: %w", err)
	}

	return nil
}

func TestAnotherSystemIsRefusedByName(t *testing.T) {
	if err := refuseSystem("darwin/arm64"); err == nil || !strings.Contains(err.Error(), "this machine is darwin/arm64") {
		t.Errorf("another system was not refused by name: %v", err)
	}

	t.Setenv("PATH", t.TempDir())

	if err := refuseSystem(serverPlatform); err == nil || !strings.Contains(err.Error(), "needs the program tar") {
		t.Errorf("a system without tar was not refused by name: %v", err)
	}
}

func cachedArchive(directory, url, digest string) (string, error) {
	archive := filepath.Join(directory, path.Base(url))

	switch found, err := digestOf(archive); {
	case err == nil && found == digest:
		return archive, nil
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return "", err
	}

	if err := os.MkdirAll(directory, 0o755); err != nil {
		return "", fmt.Errorf("creating the cache: %w", err)
	}

	download, err := os.CreateTemp(directory, "download-*")
	if err != nil {
		return "", fmt.Errorf("creating the download: %w", err)
	}

	defer func() { _ = os.Remove(download.Name()) }()

	if err := errors.Join(fetch(url, download), download.Close()); err != nil {
		return "", fmt.Errorf("downloading %s: %w", url, err)
	}

	found, err := digestOf(download.Name())
	if err != nil {
		return "", err
	}

	if found != digest {
		return "", fmt.Errorf("%s has the digest %s, want %s", url, found, digest)
	}

	if err := os.Rename(download.Name(), archive); err != nil {
		return "", fmt.Errorf("storing %s: %w", archive, err)
	}

	return archive, nil
}

func fetch(url string, out io.Writer) error {
	response, err := (&http.Client{Timeout: 10 * time.Minute}).Get(url)
	if err != nil {
		return err
	}

	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusOK {
		return errors.New(response.Status)
	}

	_, err = io.Copy(out, response.Body)

	return err
}

func digestOf(file string) (string, error) {
	content, err := os.Open(file)
	if err != nil {
		return "", fmt.Errorf("reading the digest: %w", err)
	}

	defer func() { _ = content.Close() }()

	sum := sha512.New()
	if _, err := io.Copy(sum, content); err != nil {
		return "", fmt.Errorf("reading the digest of %s: %w", file, err)
	}

	return hex.EncodeToString(sum.Sum(nil)), nil
}

func unpack(archive, directory string) error {
	output, err := exec.Command("tar", "-xzf", archive, "-C", directory, "--strip-components=2").CombinedOutput()
	if err != nil {
		return fmt.Errorf("unpacking %s: %w: %s", archive, err, output)
	}

	return nil
}

func TestTheArchiveIsDownloadedOnceAndItsDigestIsCheckedEachTime(t *testing.T) {
	const right = "the right archive"

	served, downloads := right, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		downloads++

		_, _ = io.WriteString(w, served)
	}))
	t.Cleanup(server.Close)

	sum := sha512.Sum512([]byte(right))
	digest, cache, url := hex.EncodeToString(sum[:]), filepath.Join(t.TempDir(), "cache"), server.URL+"/archive.tar.gz"

	for range 2 {
		archive, err := cachedArchive(cache, url, digest)
		must(t, err)

		if content, err := os.ReadFile(archive); err != nil || string(content) != right {
			t.Fatalf("the cache holds %q: %v", content, err)
		}
	}

	if downloads != 1 {
		t.Fatalf("%d downloads, want 1", downloads)
	}

	must(t, os.WriteFile(filepath.Join(cache, "archive.tar.gz"), []byte("a broken archive"), 0o600))

	if _, err := cachedArchive(cache, url, digest); err != nil || downloads != 2 {
		t.Fatalf("a broken archive in the cache: %d downloads and %v", downloads, err)
	}

	served = "a foreign archive"

	if _, err := cachedArchive(filepath.Join(cache, "empty"), url, digest); err == nil || !strings.Contains(err.Error(), "has the digest") {
		t.Fatalf("a foreign archive was accepted: %v", err)
	}

	if left, err := os.ReadDir(filepath.Join(cache, "empty")); err != nil || len(left) > 0 {
		t.Fatalf("the refused download stays: %v %v", left, err)
	}
}
