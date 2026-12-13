// SPDX-License-Identifier: MIT

package win32

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modUser32                = windows.NewLazySystemDLL("user32.dll")
	procSystemParametersInfo = modUser32.NewProc("SystemParametersInfoW")
)

const (
	spiGetThreadLocalInputSettings = 0x104E
	spiSetThreadLocalInputSettings = 0x104F
	spifUpdateIniFile              = 0x0001
	spifSendChange                 = 0x0002
)

// GetPerWindowInput queries the Windows user preference "Let me use a
// different input method for each app window" (SPI_GETTHREADLOCALINPUTSETTINGS).
func GetPerWindowInput() (bool, error) {
	var val int32
	r1, _, callErr := procSystemParametersInfo.Call(
		spiGetThreadLocalInputSettings,
		0,
		uintptr(unsafe.Pointer(&val)),
		0,
	)
	if r1 == 0 {
		if callErr != nil && callErr != windows.ERROR_SUCCESS {
			return false, fmt.Errorf("SystemParametersInfoW(SPI_GETTHREADLOCALINPUTSETTINGS) failed: %w", callErr)
		}
		return false, fmt.Errorf("SystemParametersInfoW(SPI_GETTHREADLOCALINPUTSETTINGS) failed")
	}
	return val != 0, nil
}

// SetPerWindowInput updates the session-wide Windows user preference "Let me
// use a different input method for each app window"
// (SPI_SETTHREADLOCALINPUTSETTINGS) and broadcasts WM_SETTINGCHANGE.
func SetPerWindowInput(enabled bool) error {
	var pvParam uintptr
	if enabled {
		pvParam = 1
	}
	r1, _, callErr := procSystemParametersInfo.Call(
		spiSetThreadLocalInputSettings,
		0,
		pvParam,
		spifUpdateIniFile|spifSendChange,
	)
	if r1 == 0 {
		if callErr != nil && callErr != windows.ERROR_SUCCESS {
			return fmt.Errorf("SystemParametersInfoW(SPI_SETTHREADLOCALINPUTSETTINGS) failed: %w", callErr)
		}
		return fmt.Errorf("SystemParametersInfoW(SPI_SETTHREADLOCALINPUTSETTINGS) failed")
	}
	return nil
}
