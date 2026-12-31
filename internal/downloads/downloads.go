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

package downloads

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const longestDownload = 5 * time.Minute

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

func Unpacked(t *testing.T, address, checksum string) string {
	t.Helper()

	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}

	cache = filepath.Join(cache, "forge-dev-codegen", "downloads")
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

	unpack := exec.Command("tar", "--extract", format, "--file", "-", "--directory", unfinished)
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
