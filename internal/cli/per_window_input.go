// SPDX-License-Identifier: MIT

package cli

import (
	"fmt"
	"strings"

	"github.com/ciceroaware/tip/internal/win32"
	"github.com/spf13/cobra"
)

type perWindowInputOutput struct {
	Action          string `json:"action"`
	DryRun          bool   `json:"dry_run,omitempty"`
	Enabled         bool   `json:"enabled"`
	PreviousEnabled bool   `json:"previous_enabled,omitempty"`
	Changed         bool   `json:"changed"`
	SPI             string `json:"spi"`
}

func (a *App) newPerWindowInputCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "per-window-input [status | enable | disable]",
		Short: `Query or toggle Windows "different input method for each app window" setting`,
		Long: "Query or toggle the session-wide Windows user preference \"Let me use a different input method for each app window\" " +
			"(SPI_GETTHREADLOCALINPUTSETTINGS / SPI_SETTHREADLOCALINPUTSETTINGS). " +
			"With no argument (or 'status'), reads the current setting without modifying it. " +
			"Enabling or disabling affects all windows in the current user session and does not require administrator privileges.",
		Args:      cobra.MaximumNArgs(1),
		ValidArgs: []string{"status", "enable", "disable"},
		RunE: func(cmd *cobra.Command, args []string) error {
			action := "status"
			if len(args) == 1 {
				action = strings.ToLower(strings.TrimSpace(args[0]))
			}

			switch action {
			case "status", "enable", "disable":
			default:
				return usageErr(fmt.Errorf("invalid argument %q (expected status, enable, or disable)", args[0]))
			}

			current, err := win32.GetPerWindowInput()
			if err != nil {
				return err
			}

			if action == "status" {
				out := perWindowInputOutput{
					Action:  "status",
					Enabled: current,
					Changed: false,
					SPI:     "SPI_GETTHREADLOCALINPUTSETTINGS",
				}
				if a.JSONOutput {
					return a.writeJSON(out)
				}
				state := "disabled"
				if current {
					state = "enabled"
				}
				fmt.Fprintf(a.Out, "per-window-input: %s (SPI_GETTHREADLOCALINPUTSETTINGS=%t)\n", state, current)
				return nil
			}

			target := action == "enable"
			changed := current != target
			out := perWindowInputOutput{
				Action:          action,
				DryRun:          a.DryRun,
				Enabled:         target,
				PreviousEnabled: current,
				Changed:         changed,
				SPI:             "SPI_SETTHREADLOCALINPUTSETTINGS",
			}

			if !a.DryRun && changed {
				if err := win32.SetPerWindowInput(target); err != nil {
					return err
				}
			}

			if a.JSONOutput {
				return a.writeJSON(out)
			}

			state := "disabled"
			if target {
				state = "enabled"
			}
			if a.DryRun {
				if changed {
					fmt.Fprintf(a.Out, "[dry-run] Would set per-window-input to %s (SPI_SETTHREADLOCALINPUTSETTINGS)\n", state)
				} else {
					fmt.Fprintf(a.Out, "[dry-run] per-window-input is already %s\n", state)
				}
				return nil
			}

			if changed {
				fmt.Fprintf(a.Out, "Set per-window-input to %s (session-wide user preference)\n", state)
			} else {
				fmt.Fprintf(a.Out, "per-window-input is already %s\n", state)
			}
			return nil
		},
	}
	return cmd
}
