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

package programtest

import (
	"fmt"
	"net/netip"
	"os"
	"testing"
)

func TestLinuxNeverGivesAFreeAddressOfATestToAnotherProgram(t *testing.T) {
	const setting = "/proc/sys/net/ipv4/ip_local_port_range"

	content, err := os.ReadFile(setting)
	if err != nil {
		t.Skipf("this system has no %s: %v", setting, err)
	}

	var first, last uint16
	if _, err := fmt.Sscan(string(content), &first, &last); err != nil {
		t.Fatal(err)
	}

	for range 200 {
		address := netip.MustParseAddrPort(FreeAddress(t))

		if address.Port() >= first && address.Port() <= last {
			t.Fatalf("Linux gives the ports from %d to %d to any program that asks for none by number, and the test got %s", first, last, address)
		}
	}
}
