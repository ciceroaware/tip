// SPDX-License-Identifier: MIT

// Package peinfo inspects Windows PE binaries (DLLs) to determine their
// architecture and registry view requirements.
package peinfo

import (
	"debug/pe"
	"fmt"
)

// Arch identifies the CPU architecture of a Windows PE binary.
type Arch string

const (
	ArchX86     Arch = "x86"
	ArchX64     Arch = "x64"
	ArchARM64   Arch = "arm64"
	ArchUnknown Arch = "unknown"
)

// RegistryView identifies which Windows registry view (64-bit native or
// 32-bit WOW64) a COM InprocServer32 entry should be written to.
type RegistryView string

const (
	RegistryView64 RegistryView = "64"
	RegistryView32 RegistryView = "32"
)

// Info describes inspected metadata of a PE file.
type Info struct {
	Path         string       `json:"path"`
	Machine      uint16       `json:"machine"`
	Arch         Arch         `json:"arch"`
	RegistryView RegistryView `json:"registry_view"`
	IsDLL        bool         `json:"is_dll"`
}

// Inspect reads the PE header of path and returns its architecture and DLL flag.
func Inspect(path string) (*Info, error) {
	f, err := pe.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open PE %q: %w", path, err)
	}
	defer f.Close()

	arch, view, err := classifyMachine(f.FileHeader.Machine)
	if err != nil {
		return nil, fmt.Errorf("inspect PE %q: %w", path, err)
	}

	const imageFileDLL = 0x2000
	return &Info{
		Path:         path,
		Machine:      f.FileHeader.Machine,
		Arch:         arch,
		RegistryView: view,
		IsDLL:        (f.FileHeader.Characteristics & imageFileDLL) != 0,
	}, nil
}

func classifyMachine(machine uint16) (Arch, RegistryView, error) {
	switch machine {
	case pe.IMAGE_FILE_MACHINE_I386:
		return ArchX86, RegistryView32, nil
	case pe.IMAGE_FILE_MACHINE_AMD64:
		return ArchX64, RegistryView64, nil
	case pe.IMAGE_FILE_MACHINE_ARM64:
		return ArchARM64, RegistryView64, nil
	default:
		return ArchUnknown, "", fmt.Errorf("unsupported PE machine type 0x%04x", machine)
	}
}
