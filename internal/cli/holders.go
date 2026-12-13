// SPDX-License-Identifier: MIT

package cli

import (
	"fmt"
	"path/filepath"

	"github.com/ciceroaware/tip/internal/win32"
	"github.com/spf13/cobra"
)

type holdersOutput struct {
	Path    string                `json:"path"`
	Holders []win32.ProcessHolder `json:"holders"`
}

func (a *App) newHoldersCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "holders <dll-path>",
		Short: "List processes currently holding/loading the specified DLL",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			absPath, err := filepath.Abs(args[0])
			if err != nil {
				return usageErr(err)
			}

			holders, err := win32.FindFileHolders(absPath)
			if err != nil {
				return err
			}

			if a.JSONOutput {
				return a.writeJSON(holdersOutput{
					Path:    absPath,
					Holders: holders,
				})
			}

			if len(holders) == 0 {
				fmt.Fprintf(a.Out, "No processes are currently holding %s\n", absPath)
				return nil
			}

			fmt.Fprintf(a.Out, "Processes holding %s (%d):\n", absPath, len(holders))
			for _, h := range holders {
				if h.ImagePath != "" {
					fmt.Fprintf(a.Out, "  PID %-6d [%-12s] %s (%s)\n", h.PID, h.AppType, h.AppName, h.ImagePath)
				} else {
					fmt.Fprintf(a.Out, "  PID %-6d [%-12s] %s\n", h.PID, h.AppType, h.AppName)
				}
			}
			return nil
		},
	}
	return cmd
}
