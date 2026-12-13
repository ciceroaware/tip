// SPDX-License-Identifier: MIT

package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ciceroaware/tip/internal/win32"
)

func TestElevationIsOptInByDefault(t *testing.T) {
	if win32.IsElevated() {
		t.Skip("running elevated; cannot test non-elevated opt-in rejection")
	}

	var out, errOut bytes.Buffer
	code := Execute(
		[]string{"uninstall", "--clsid", "{11111111-2222-3333-4444-555555555555}", "--json"},
		strings.NewReader(""),
		&out,
		&errOut,
	)

	if code != ExitElevationRequired {
		t.Fatalf("exit code = %d, want %d (stderr: %s)", code, ExitElevationRequired, errOut.String())
	}

	var payload struct {
		Error string `json:"error"`
		Code  int    `json:"code"`
	}
	if err := json.Unmarshal(errOut.Bytes(), &payload); err != nil {
		t.Fatalf("expected JSON error payload, got %q: %v", errOut.String(), err)
	}
	if payload.Code != ExitElevationRequired {
		t.Fatalf("payload.code = %d, want %d", payload.Code, ExitElevationRequired)
	}
	if !strings.Contains(payload.Error, "--elevate") {
		t.Fatalf("expected error message to mention --elevate, got %q", payload.Error)
	}
}

func TestPerWindowInputStatusAndDryRun(t *testing.T) {
	var out, errOut bytes.Buffer
	code := Execute([]string{"per-window-input", "--json"}, strings.NewReader(""), &out, &errOut)
	if code != ExitOK {
		t.Fatalf("per-window-input status failed (code=%d): %s", code, errOut.String())
	}

	var status perWindowInputOutput
	if err := json.Unmarshal(out.Bytes(), &status); err != nil {
		t.Fatalf("invalid status JSON %q: %v", out.String(), err)
	}
	if status.Action != "status" || status.SPI != "SPI_GETTHREADLOCALINPUTSETTINGS" {
		t.Fatalf("unexpected status payload: %+v", status)
	}

	out.Reset()
	errOut.Reset()
	code = Execute([]string{"per-window-input", "enable", "--dry-run", "--json"}, strings.NewReader(""), &out, &errOut)
	if code != ExitOK {
		t.Fatalf("per-window-input enable --dry-run failed (code=%d): %s", code, errOut.String())
	}

	var dry perWindowInputOutput
	if err := json.Unmarshal(out.Bytes(), &dry); err != nil {
		t.Fatalf("invalid dry-run JSON %q: %v", out.String(), err)
	}
	if !dry.DryRun || dry.Action != "enable" || !dry.Enabled || dry.SPI != "SPI_SETTHREADLOCALINPUTSETTINGS" {
		t.Fatalf("unexpected dry-run payload: %+v", dry)
	}

	out.Reset()
	errOut.Reset()
	code = Execute([]string{"per-window-input", "bogus"}, strings.NewReader(""), &out, &errOut)
	if code != ExitUsage {
		t.Fatalf("expected exit code %d for invalid argument, got %d", ExitUsage, code)
	}
}
