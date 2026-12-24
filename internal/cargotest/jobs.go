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
	"os"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"
)

type jobs struct {
	pipe    int
	members *os.File
}

func joinJobs(directory string, cores int) (*jobs, error) {
	door, err := os.OpenFile(filepath.Join(directory, "jobs.door"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}

	defer func() { _ = unlock(door) }()

	if err := syscall.Flock(int(door.Fd()), syscall.LOCK_EX); err != nil {
		return nil, fmt.Errorf("waiting for %s: %w", door.Name(), err)
	}

	path := filepath.Join(directory, "jobs")
	if err := syscall.Mkfifo(path, 0o644); err != nil && !errors.Is(err, syscall.EEXIST) {
		return nil, fmt.Errorf("creating the pipe %s: %w", path, err)
	}

	pipe, err := syscall.Open(path, syscall.O_RDWR|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("opening the pipe %s: %w", path, err)
	}

	members, err := os.OpenFile(filepath.Join(directory, "jobs.members"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, errors.Join(err, syscall.Close(pipe))
	}

	joined := &jobs{pipe: pipe, members: members}

	if syscall.Flock(int(members.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
		if err := joined.fill(cores); err != nil {
			joined.leave()

			return nil, fmt.Errorf("filling the pipe %s: %w", path, err)
		}
	}

	if err := syscall.Flock(int(members.Fd()), syscall.LOCK_SH); err != nil {
		joined.leave()

		return nil, fmt.Errorf("joining the jobs of %s: %w", path, err)
	}

	return joined, nil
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

	_, err := syscall.Write(j.pipe, bytes.Repeat([]byte("+"), cores))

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
	_ = unlock(j.members)
}
