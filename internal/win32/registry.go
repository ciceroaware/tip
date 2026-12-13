// SPDX-License-Identifier: MIT

package win32

import (
	"errors"
	"fmt"
	"unsafe"

	"github.com/ciceroaware/tip/internal/peinfo"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var procRegDeleteKeyExW = modAdvapi32.NewProc("RegDeleteKeyExW")

// COMServerInfo holds the registry registration details of an InprocServer32 CLSID.
type COMServerInfo struct {
	View           peinfo.RegistryView `json:"view"`
	DLLPath        string              `json:"dll_path"`
	Description    string              `json:"description,omitempty"`
	ThreadingModel string              `json:"threading_model,omitempty"`
}

func wow64Access(view peinfo.RegistryView) (uint32, error) {
	switch view {
	case peinfo.RegistryView64:
		return registry.WOW64_64KEY, nil
	case peinfo.RegistryView32:
		return registry.WOW64_32KEY, nil
	default:
		return 0, fmt.Errorf("unsupported registry view %q", view)
	}
}

func clsidSubkey(clsid windows.GUID) string {
	return `SOFTWARE\Classes\CLSID\` + clsid.String()
}

// RegisterCOMServer writes HKLM\SOFTWARE\Classes\CLSID\{CLSID}\InprocServer32
// in the specified registry view (64-bit native or 32-bit WOW64).
func RegisterCOMServer(clsid windows.GUID, dllPath, description, threadingModel string, view peinfo.RegistryView) error {
	wow, err := wow64Access(view)
	if err != nil {
		return err
	}
	if threadingModel == "" {
		threadingModel = "Apartment"
	}

	subkey := clsidSubkey(clsid)
	clsidKey, _, err := registry.CreateKey(registry.LOCAL_MACHINE, subkey, registry.SET_VALUE|registry.CREATE_SUB_KEY|wow)
	if err != nil {
		return fmt.Errorf("create registry key HKLM\\%s (view %s): %w", subkey, view, err)
	}
	defer clsidKey.Close()

	if description != "" {
		if err := clsidKey.SetStringValue("", description); err != nil {
			return fmt.Errorf("set CLSID default description: %w", err)
		}
	}

	inprocKey, _, err := registry.CreateKey(clsidKey, "InprocServer32", registry.SET_VALUE|wow)
	if err != nil {
		return fmt.Errorf("create InprocServer32 subkey: %w", err)
	}
	defer inprocKey.Close()

	if err := inprocKey.SetStringValue("", dllPath); err != nil {
		return fmt.Errorf("set InprocServer32 DLL path: %w", err)
	}
	if err := inprocKey.SetStringValue("ThreadingModel", threadingModel); err != nil {
		return fmt.Errorf("set ThreadingModel: %w", err)
	}
	return nil
}

// UnregisterCOMServer deletes HKLM\SOFTWARE\Classes\CLSID\{CLSID} recursively
// in each specified registry view (defaults to both 64-bit and 32-bit views).
// Returns the list of views where the key existed and was removed.
func UnregisterCOMServer(clsid windows.GUID, views []peinfo.RegistryView) ([]peinfo.RegistryView, error) {
	if len(views) == 0 {
		views = []peinfo.RegistryView{peinfo.RegistryView64, peinfo.RegistryView32}
	}

	subkey := clsidSubkey(clsid)
	var removed []peinfo.RegistryView
	for _, view := range views {
		wow, err := wow64Access(view)
		if err != nil {
			return removed, err
		}
		deleted, err := deleteKeyTree(registry.LOCAL_MACHINE, subkey, wow)
		if err != nil {
			return removed, fmt.Errorf("delete HKLM\\%s (view %s): %w", subkey, view, err)
		}
		if deleted {
			removed = append(removed, view)
		}
	}
	return removed, nil
}

// LookupCOMServer reads InprocServer32 registrations for clsid across both
// 64-bit and 32-bit registry views.
func LookupCOMServer(clsid windows.GUID) map[peinfo.RegistryView]COMServerInfo {
	result := make(map[peinfo.RegistryView]COMServerInfo)
	subkey := clsidSubkey(clsid)

	for _, view := range []peinfo.RegistryView{peinfo.RegistryView64, peinfo.RegistryView32} {
		wow, _ := wow64Access(view)
		clsidKey, err := registry.OpenKey(registry.LOCAL_MACHINE, subkey, registry.QUERY_VALUE|wow)
		if err != nil {
			continue
		}
		desc, _, _ := clsidKey.GetStringValue("")
		clsidKey.Close()

		inprocKey, err := registry.OpenKey(registry.LOCAL_MACHINE, subkey+`\InprocServer32`, registry.QUERY_VALUE|wow)
		if err != nil {
			continue
		}
		dllPath, _, dllErr := inprocKey.GetStringValue("")
		threading, _, _ := inprocKey.GetStringValue("ThreadingModel")
		inprocKey.Close()

		if dllErr == nil && dllPath != "" {
			result[view] = COMServerInfo{
				View:           view,
				DLLPath:        dllPath,
				Description:    desc,
				ThreadingModel: threading,
			}
		}
	}
	return result
}

func deleteKeyTree(root registry.Key, subkey string, wow64Flag uint32) (bool, error) {
	k, err := registry.OpenKey(root, subkey, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE|windows.DELETE|wow64Flag)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) || errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
			return false, nil
		}
		return false, err
	}

	subkeys, err := k.ReadSubKeyNames(-1)
	k.Close()
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return false, err
	}

	for _, child := range subkeys {
		if _, err := deleteKeyTree(root, subkey+`\`+child, wow64Flag); err != nil {
			return false, err
		}
	}

	pathPtr, err := windows.UTF16PtrFromString(subkey)
	if err != nil {
		return false, err
	}
	r1, _, _ := procRegDeleteKeyExW.Call(
		uintptr(root),
		uintptr(unsafe.Pointer(pathPtr)),
		uintptr(wow64Flag),
		0,
	)
	if r1 != 0 {
		winErr := windows.Errno(r1)
		if errors.Is(winErr, windows.ERROR_FILE_NOT_FOUND) {
			return false, nil
		}
		return false, winErr
	}
	return true, nil
}
