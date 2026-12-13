// SPDX-License-Identifier: MIT

package win32

import (
	"fmt"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modRstrtmgr        = windows.NewLazySystemDLL("rstrtmgr.dll")
	procRmStartSession = modRstrtmgr.NewProc("RmStartSession")
	procRmRegisterRes  = modRstrtmgr.NewProc("RmRegisterResources")
	procRmGetList      = modRstrtmgr.NewProc("RmGetList")
	procRmEndSession   = modRstrtmgr.NewProc("RmEndSession")
)

const (
	cchRmMaxAppName    = 255
	cchRmMaxSvcName    = 63
	cchRmSessionKeyLen = 32
	rmErrorMoreData    = 234 // ERROR_MORE_DATA
)

type rmUniqueProcess struct {
	ProcessID        uint32
	ProcessStartTime windows.Filetime
}

type rmProcessInfo struct {
	Process          rmUniqueProcess
	AppName          [cchRmMaxAppName + 1]uint16
	ServiceShortName [cchRmMaxSvcName + 1]uint16
	ApplicationType  uint32
	AppStatus        uint32
	TSSessionID      uint32
	Restartable      int32
}

// ProcessHolder describes a process currently holding a lock/handle on a file.
type ProcessHolder struct {
	PID         uint32 `json:"pid"`
	AppName     string `json:"app_name"`
	ServiceName string `json:"service_name,omitempty"`
	ImagePath   string `json:"image_path,omitempty"`
	AppType     string `json:"app_type"`
	SessionID   uint32 `json:"session_id"`
	Restartable bool   `json:"restartable"`
}

func rmAppTypeName(t uint32) string {
	switch t {
	case 0:
		return "unknown"
	case 1:
		return "main-window"
	case 2:
		return "other-window"
	case 3:
		return "service"
	case 4:
		return "explorer"
	case 5:
		return "console"
	case 1000:
		return "critical"
	default:
		return fmt.Sprintf("type(%d)", t)
	}
}

// FindFileHolders uses the Windows Restart Manager API (rstrtmgr.dll) to list
// processes currently locking or mapping the given file (such as a TIP DLL).
func FindFileHolders(path string) ([]ProcessHolder, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve path %q: %w", path, err)
	}

	var session uint32
	var sessionKey [cchRmSessionKeyLen + 1]uint16
	r1, _, _ := procRmStartSession.Call(
		uintptr(unsafe.Pointer(&session)),
		0,
		uintptr(unsafe.Pointer(&sessionKey[0])),
	)
	if r1 != 0 {
		return nil, fmt.Errorf("RmStartSession failed: %w", windows.Errno(r1))
	}
	defer procRmEndSession.Call(uintptr(session))

	pathPtr, err := windows.UTF16PtrFromString(absPath)
	if err != nil {
		return nil, err
	}
	files := []*uint16{pathPtr}
	r1, _, _ = procRmRegisterRes.Call(
		uintptr(session),
		1,
		uintptr(unsafe.Pointer(&files[0])),
		0, 0,
		0, 0,
	)
	if r1 != 0 {
		return nil, fmt.Errorf("RmRegisterResources(%q) failed: %w", absPath, windows.Errno(r1))
	}

	var needed, count, rebootReasons uint32
	var procs []rmProcessInfo

	for attempt := 0; attempt < 5; attempt++ {
		var bufPtr uintptr
		if count > 0 {
			procs = make([]rmProcessInfo, count)
			bufPtr = uintptr(unsafe.Pointer(&procs[0]))
		}
		r1, _, _ = procRmGetList.Call(
			uintptr(session),
			uintptr(unsafe.Pointer(&needed)),
			uintptr(unsafe.Pointer(&count)),
			bufPtr,
			uintptr(unsafe.Pointer(&rebootReasons)),
		)
		if r1 == 0 {
			break
		}
		if r1 == rmErrorMoreData {
			count = needed
			continue
		}
		return nil, fmt.Errorf("RmGetList failed: %w", windows.Errno(r1))
	}

	holders := make([]ProcessHolder, 0, count)
	for i := uint32(0); i < count; i++ {
		p := procs[i]
		holders = append(holders, ProcessHolder{
			PID:         p.Process.ProcessID,
			AppName:     windows.UTF16ToString(p.AppName[:]),
			ServiceName: windows.UTF16ToString(p.ServiceShortName[:]),
			ImagePath:   queryProcessImagePath(p.Process.ProcessID),
			AppType:     rmAppTypeName(p.ApplicationType),
			SessionID:   p.TSSessionID,
			Restartable: p.Restartable != 0,
		})
	}
	return holders, nil
}

func queryProcessImagePath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)

	buf := make([]uint16, 512)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}
