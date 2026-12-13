// SPDX-License-Identifier: MIT

package ops

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrepareInstallPaths(t *testing.T) {
	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	msctfPath := filepath.Join(sysRoot, "System32", "msctf.dll")
	if _, err := os.Stat(msctfPath); err != nil {
		t.Skipf("msctf.dll not found: %v", err)
	}

	// 1. Omitted destination -> in-place (dest == source, WillCopy == false).
	inPlace, err := PrepareInstall(msctfPath, "")
	if err != nil {
		t.Fatalf("PrepareInstall(in-place) failed: %v", err)
	}
	if inPlace.WillCopy {
		t.Fatalf("expected WillCopy=false when destination is omitted")
	}
	if inPlace.DestPath != inPlace.SourcePath {
		t.Fatalf("DestPath = %q, want %q", inPlace.DestPath, inPlace.SourcePath)
	}

	// 2. Explicit file destination -> WillCopy == true.
	tmpDir := t.TempDir()
	dstFile := filepath.Join(tmpDir, "custom.dll")
	copied, err := PrepareInstall(msctfPath, dstFile)
	if err != nil {
		t.Fatalf("PrepareInstall(explicit file) failed: %v", err)
	}
	if !copied.WillCopy || copied.DestPath != dstFile {
		t.Fatalf("unexpected explicit file plan: %+v", copied)
	}

	// 3. Existing directory destination -> appends source basename.
	dirPlan, err := PrepareInstall(msctfPath, tmpDir)
	if err != nil {
		t.Fatalf("PrepareInstall(existing dir) failed: %v", err)
	}
	wantInDir := filepath.Join(tmpDir, "msctf.dll")
	if !dirPlan.WillCopy || dirPlan.DestPath != wantInDir {
		t.Fatalf("unexpected dir plan: got %q (WillCopy=%v), want %q", dirPlan.DestPath, dirPlan.WillCopy, wantInDir)
	}
}
