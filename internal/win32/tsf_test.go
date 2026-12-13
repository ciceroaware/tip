// SPDX-License-Identifier: MIT

package win32

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"
)

func TestTFInputProcessorProfileLayout(t *testing.T) {
	var p TFInputProcessorProfile
	ptrSize := unsafe.Sizeof(uintptr(0))

	if ptrSize == 8 {
		if got := unsafe.Sizeof(p); got != 88 {
			t.Fatalf("sizeof(TFInputProcessorProfile) = %d, want 88", got)
		}
		if got := unsafe.Offsetof(p.CLSID); got != 8 {
			t.Fatalf("offsetof(CLSID) = %d, want 8", got)
		}
		if got := unsafe.Offsetof(p.GUIDProfile); got != 24 {
			t.Fatalf("offsetof(GUIDProfile) = %d, want 24", got)
		}
		if got := unsafe.Offsetof(p.CatID); got != 40 {
			t.Fatalf("offsetof(CatID) = %d, want 40", got)
		}
		if got := unsafe.Offsetof(p.HKLSubstitute); got != 56 {
			t.Fatalf("offsetof(HKLSubstitute) = %d, want 56", got)
		}
		if got := unsafe.Offsetof(p.Caps); got != 64 {
			t.Fatalf("offsetof(Caps) = %d, want 64", got)
		}
		if got := unsafe.Offsetof(p.HKL); got != 72 {
			t.Fatalf("offsetof(HKL) = %d, want 72", got)
		}
		if got := unsafe.Offsetof(p.Flags); got != 80 {
			t.Fatalf("offsetof(Flags) = %d, want 80", got)
		}
	} else {
		if got := unsafe.Sizeof(p); got != 68 {
			t.Fatalf("sizeof(TFInputProcessorProfile) = %d, want 68", got)
		}
	}
}

func TestRMProcessInfoLayout(t *testing.T) {
	var info rmProcessInfo
	// 12 (RM_UNIQUE_PROCESS) + 512 (AppName) + 128 (ServiceShortName) + 16 (4 x uint32/int32) = 668
	if got := unsafe.Sizeof(info); got != 668 {
		t.Fatalf("sizeof(rmProcessInfo) = %d, want 668", got)
	}
}

func TestListProfilesSmoke(t *testing.T) {
	profiles, err := ListProfiles(0, true)
	if err != nil {
		t.Fatalf("ListProfiles failed: %v", err)
	}
	if len(profiles) == 0 {
		t.Fatalf("expected at least one installed TSF profile or keyboard layout")
	}
}

func TestFindFileHoldersSmoke(t *testing.T) {
	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	msctfPath := filepath.Join(sysRoot, "System32", "msctf.dll")
	if _, err := os.Stat(msctfPath); err != nil {
		t.Skipf("msctf.dll not found: %v", err)
	}

	// Ensure msctf.dll is loaded in at least this process via ListProfiles first.
	_, _ = ListProfiles(0, false)

	holders, err := FindFileHolders(msctfPath)
	if err != nil {
		t.Fatalf("FindFileHolders(%s) failed: %v", msctfPath, err)
	}
	t.Logf("found %d holder(s) for %s", len(holders), msctfPath)
}
