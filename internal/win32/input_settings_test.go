// SPDX-License-Identifier: MIT

package win32

import "testing"

func TestGetPerWindowInputSmoke(t *testing.T) {
	enabled, err := GetPerWindowInput()
	if err != nil {
		t.Fatalf("GetPerWindowInput failed: %v", err)
	}
	t.Logf("SPI_GETTHREADLOCALINPUTSETTINGS = %v", enabled)
}
