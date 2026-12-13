// SPDX-License-Identifier: MIT

package win32

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReplaceDLLAndStaleCleanup(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "new.dll")
	dst := filepath.Join(dir, "deployed.dll")
	stale := dst + ".old.20250101T000000.000Z"

	if err := os.WriteFile(src, []byte("new-payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("old-payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte("stale-payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := ReplaceDLL(src, dst)
	if err != nil {
		t.Fatalf("ReplaceDLL failed: %v", err)
	}
	if res.InUse {
		t.Fatalf("expected InUse=false for unlocked test file")
	}
	if len(res.CleanedStaleFiles) != 1 || res.CleanedStaleFiles[0] != stale {
		t.Fatalf("CleanedStaleFiles = %v, want [%s]", res.CleanedStaleFiles, stale)
	}

	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new-payload" {
		t.Fatalf("dst content = %q, want %q", string(got), "new-payload")
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("expected stale file to be removed")
	}
}

func TestEnsureAppContainerACLIdempotent(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "sample.dll")
	if err := os.WriteFile(f, []byte("dummy"), 0o644); err != nil {
		t.Fatal(err)
	}

	dryRes, err := EnsureAppContainerACL(f, true)
	if err != nil {
		t.Fatalf("EnsureAppContainerACL(dryRun) failed: %v", err)
	}
	if dryRes.AlreadyOK {
		t.Logf("temp file already inherited AppContainer RX ACL")
	}

	applyRes, err := EnsureAppContainerACL(f, false)
	if err != nil {
		t.Fatalf("EnsureAppContainerACL(apply) failed: %v", err)
	}
	_ = applyRes

	secondRes, err := EnsureAppContainerACL(f, false)
	if err != nil {
		t.Fatalf("EnsureAppContainerACL(second) failed: %v", err)
	}
	if !secondRes.AlreadyOK {
		t.Fatalf("expected second EnsureAppContainerACL call to report AlreadyOK=true, got %+v", secondRes)
	}
}
