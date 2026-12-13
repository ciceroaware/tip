// SPDX-License-Identifier: MIT

package peinfo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInspectSystemDLL(t *testing.T) {
	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	msctfPath := filepath.Join(sysRoot, "System32", "msctf.dll")
	if _, err := os.Stat(msctfPath); err != nil {
		t.Skipf("msctf.dll not found at %s: %v", msctfPath, err)
	}

	info, err := Inspect(msctfPath)
	if err != nil {
		t.Fatalf("Inspect(%s) failed: %v", msctfPath, err)
	}
	if !info.IsDLL {
		t.Fatalf("expected IsDLL=true for %s", msctfPath)
	}
	if info.RegistryView != RegistryView64 {
		t.Fatalf("expected 64-bit registry view for System32 msctf.dll, got %q (arch %q)", info.RegistryView, info.Arch)
	}
}
