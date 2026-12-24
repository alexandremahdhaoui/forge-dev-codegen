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

package cargotest

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"
)

const (
	pipeOfTokens  = "jobs"
	lockOfCargos  = "jobs.running"
	tokenOfRefill = "jobs.token"
)

type jobs struct {
	directory string
	pipe      int
}

func joinJobs(directory string, cores int) (*jobs, error) {
	path := filepath.Join(directory, pipeOfTokens)
	if err := syscall.Mkfifo(path, 0o644); err != nil && !errors.Is(err, syscall.EEXIST) {
		return nil, fmt.Errorf("creating the pipe %s: %w", path, err)
	}

	pipe, err := syscall.Open(path, syscall.O_RDWR|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("opening the pipe %s: %w", path, err)
	}

	joined := &jobs{directory: directory, pipe: pipe}

	if _, err := joined.refill(cores); err != nil {
		joined.leave()

		return nil, fmt.Errorf("filling the pipe %s: %w", path, err)
	}

	return joined, nil
}

func (j *jobs) refill(cores int) (int, error) {
	running, err := lockOf(filepath.Join(j.directory, lockOfCargos))
	if running == nil || err != nil {
		return 0, err
	}

	count, err := j.unused()
	if err == nil && count != cores {
		err = j.fill(cores)
	}

	return cores - count, errors.Join(err, unlock(running))
}

func (j *jobs) refillAfterEachKill(cores int) {
	for range time.Tick(time.Second) {
		lost, err := j.refill(cores)
		if err != nil {
			fmt.Fprintf(os.Stderr, "filling the tokens of the cargo tests: %v\n", err)
		}

		if lost > 0 {
			fmt.Fprintf(os.Stderr, "%d of %d tokens of the cargo tests were gone although no cargo ran, a killed test run can lose them, all of them are back\n", lost, cores)
		}
	}
}

func (j *jobs) fill(cores int) error {
	old := make([]byte, 4096)

	for {
		if _, err := syscall.Read(j.pipe, old); errors.Is(err, syscall.EAGAIN) {
			break
		} else if err != nil {
			return err
		}
	}

	file := filepath.Join(j.directory, tokenOfRefill)

	last, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	token := []byte("a")
	if len(last) > 0 && last[0] < 'z' {
		token[0] = last[0] + 1
	}

	if err := errors.Join(os.WriteFile(file+".new", append(token, '\n'), 0o644), os.Rename(file+".new", file)); err != nil {
		return err
	}

	_, err = syscall.Write(j.pipe, bytes.Repeat(token[:1], cores))

	return err
}

func (j *jobs) unused() (int, error) {
	const bytesInAPipe = 0x541B

	var count int32

	if _, _, code := syscall.Syscall(syscall.SYS_IOCTL, uintptr(j.pipe), bytesInAPipe, uintptr(unsafe.Pointer(&count))); code != 0 {
		return 0, fmt.Errorf("counting the unused tokens: %w", code)
	}

	return int(count), nil
}

func (j *jobs) stayUnused(tokens int, during time.Duration) (bool, error) {
	for end := time.Now().Add(during); ; time.Sleep(pause) {
		if count, err := j.unused(); count < tokens || err != nil {
			return false, err
		}

		if !time.Now().Before(end) {
			return true, nil
		}
	}
}

func (j *jobs) leave() {
	_ = syscall.Close(j.pipe)
}
