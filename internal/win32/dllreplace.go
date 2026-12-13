// SPDX-License-Identifier: MIT

package win32

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// ReplaceDLLResult describes the outcome of replacing a deployed TIP DLL.
type ReplaceDLLResult struct {
	SourcePath          string   `json:"source_path"`
	DestPath            string   `json:"dest_path"`
	InUse               bool     `json:"in_use"`
	RenamedOldPath      string   `json:"renamed_old_path,omitempty"`
	PendingRebootDelete bool     `json:"pending_reboot_delete,omitempty"`
	CleanedStaleFiles   []string `json:"cleaned_stale_files,omitempty"`
}

// ReplaceDLL deploys srcPath to dstPath. If dstPath is currently loaded by
// running processes, it renames dstPath aside (Windows Installer style),
// schedules the renamed file for deletion on reboot, and moves the new DLL
// into place. It also opportunistically cleans up stale *.old.* files from
// previous updates.
func ReplaceDLL(srcPath, dstPath string) (*ReplaceDLLResult, error) {
	absSrc, err := filepath.Abs(srcPath)
	if err != nil {
		return nil, fmt.Errorf("resolve source path %q: %w", srcPath, err)
	}
	absDst, err := filepath.Abs(dstPath)
	if err != nil {
		return nil, fmt.Errorf("resolve destination path %q: %w", dstPath, err)
	}

	if strings.EqualFold(absSrc, absDst) {
		return nil, fmt.Errorf("source and destination paths are identical: %q", absSrc)
	}

	res := &ReplaceDLLResult{
		SourcePath: absSrc,
		DestPath:   absDst,
	}

	dstDir := filepath.Dir(absDst)
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return nil, fmt.Errorf("create destination directory %q: %w", dstDir, err)
	}

	// Best-effort cleanup of stale renamed DLLs from prior updates.
	res.CleanedStaleFiles = cleanupStaleOldFiles(absDst)

	// Stage the new DLL in the destination directory for atomic same-volume move.
	stagingPath := fmt.Sprintf("%s.new.%d.%d.tmp", absDst, os.Getpid(), time.Now().UnixNano())
	if err := copyFile(absSrc, stagingPath); err != nil {
		return nil, fmt.Errorf("stage DLL to %q: %w", stagingPath, err)
	}
	stagingMoved := false
	defer func() {
		if !stagingMoved {
			_ = os.Remove(stagingPath)
		}
	}()

	// Attempt direct replacement first.
	srcPtr, err := windows.UTF16PtrFromString(stagingPath)
	if err != nil {
		return nil, err
	}
	dstPtr, err := windows.UTF16PtrFromString(absDst)
	if err != nil {
		return nil, err
	}

	moveErr := windows.MoveFileEx(srcPtr, dstPtr, windows.MOVEFILE_REPLACE_EXISTING)
	if moveErr == nil {
		stagingMoved = true
		return res, nil
	}

	if !isFileInUseError(moveErr) {
		return nil, fmt.Errorf("replace %q: %w", absDst, moveErr)
	}

	// Destination DLL is locked/mapped by active processes: rename it aside.
	oldPath := fmt.Sprintf("%s.old.%s", absDst, time.Now().UTC().Format("20060102T150405.000Z"))
	if err := os.Rename(absDst, oldPath); err != nil {
		return nil, fmt.Errorf("rename in-use DLL %q to %q: %w", absDst, oldPath, err)
	}

	// Schedule the renamed old DLL for deletion on reboot (best-effort; requires admin).
	if oldPtr, pErr := windows.UTF16PtrFromString(oldPath); pErr == nil {
		if delErr := windows.MoveFileEx(oldPtr, nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT); delErr == nil {
			res.PendingRebootDelete = true
		}
	}

	// Now move the staged new DLL into the freed destination path.
	if err := windows.MoveFileEx(srcPtr, dstPtr, windows.MOVEFILE_REPLACE_EXISTING); err != nil {
		// Try to roll back the rename if placing the new DLL failed.
		_ = os.Rename(oldPath, absDst)
		return nil, fmt.Errorf("deploy new DLL to %q after renaming old file: %w", absDst, err)
	}

	stagingMoved = true
	res.InUse = true
	res.RenamedOldPath = oldPath
	return res, nil
}

func isFileInUseError(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
		errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}

func cleanupStaleOldFiles(dstPath string) []string {
	pattern := dstPath + ".old.*"
	matches, err := filepath.Glob(pattern)
	if err != nil || len(matches) == 0 {
		return nil
	}
	var cleaned []string
	for _, m := range matches {
		if err := os.Remove(m); err == nil {
			cleaned = append(cleaned, m)
		}
	}
	return cleaned
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}

	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}
