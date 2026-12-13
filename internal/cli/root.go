// SPDX-License-Identifier: MIT

// Package cli defines the tip command-line interface and subcommands.
package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/ciceroaware/tip/internal/win32"
	"github.com/spf13/cobra"
)

// Version is overridden at build time via -ldflags.
var Version = "0.1.0"

const (
	ExitOK                = 0
	ExitError             = 1
	ExitUsage             = 2
	ExitElevationRequired = 3
)

// CodedError carries a process exit code for deterministic CLI error handling.
type CodedError struct {
	Code   int
	Err    error
	Silent bool
}

func (e *CodedError) Error() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}

func (e *CodedError) Unwrap() error {
	return e.Err
}

func usageErr(err error) error {
	return &CodedError{Code: ExitUsage, Err: err}
}

func elevationErr(err error) error {
	return &CodedError{Code: ExitElevationRequired, Err: err}
}

// App holds global CLI flags and I/O streams.
type App struct {
	JSONOutput bool
	DryRun     bool
	Elevate    bool

	In  io.Reader
	Out io.Writer
	Err io.Writer

	rawArgs []string
}

// Execute parses args and runs the tip CLI, returning the process exit code.
func Execute(args []string, in io.Reader, out, errOut io.Writer) int {
	app := &App{
		In:      in,
		Out:     out,
		Err:     errOut,
		rawArgs: args,
	}

	root := app.newRootCmd()
	root.SetArgs(args)
	root.SetIn(in)
	root.SetOut(out)
	root.SetErr(errOut)

	err := root.Execute()
	if err == nil {
		return ExitOK
	}

	code := ExitError
	silent := false
	var ce *CodedError
	if errors.As(err, &ce) {
		code = ce.Code
		silent = ce.Silent
	}

	if !silent {
		if app.JSONOutput {
			enc := json.NewEncoder(errOut)
			_ = enc.Encode(map[string]any{
				"error": err.Error(),
				"code":  code,
			})
		} else {
			fmt.Fprintf(errOut, "error: %s\n", err.Error())
		}
	}
	return code
}

func (a *App) newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "tip",
		Version:       Version,
		Short:         "Lightweight CLI for developing and managing Windows TSF TIP DLLs",
		Long:          "tip manages Windows Text Services Framework (TSF) Text Input Processor (TIP) DLL registration, deployment, and diagnostics.",
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	pf := root.PersistentFlags()
	pf.BoolVar(&a.JSONOutput, "json", false, "Output machine-readable JSON")
	pf.BoolVar(&a.DryRun, "dry-run", false, "Plan mutating operations without modifying the system")
	pf.BoolVar(&a.Elevate, "elevate", false, "Prompt for UAC elevation when administrator privileges are required")

	root.AddCommand(
		a.newInstallCmd(),
		a.newUninstallCmd(),
		a.newListCmd(),
		a.newReplaceCmd(),
		a.newHoldersCmd(),
		a.newPerWindowInputCmd(),
	)
	return root
}

func (a *App) writeJSON(v any) error {
	enc := json.NewEncoder(a.Out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// runElevatedIfNeeded triggers UAC self-elevation when not already elevated
// and --elevate was explicitly specified. Otherwise it fails with exit code 3.
func (a *App) runElevatedIfNeeded(elevateArgs []string) (handled bool, err error) {
	if win32.IsElevated() {
		return false, nil
	}
	if !a.Elevate {
		return true, elevationErr(fmt.Errorf("administrator privileges required; re-run from an elevated terminal or pass --elevate to request UAC elevation"))
	}

	code, runErr := win32.RunElevated(elevateArgs, a.Out, a.Err)
	if runErr != nil {
		if errors.Is(runErr, win32.ErrElevationCanceled) {
			return true, elevationErr(runErr)
		}
		return true, &CodedError{Code: code, Err: runErr}
	}
	if code != 0 {
		// Elevated child already wrote its error output via the relayed stderr pipe.
		return true, &CodedError{Code: code, Silent: true}
	}
	return true, nil
}
