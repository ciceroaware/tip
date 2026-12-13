// SPDX-License-Identifier: MIT

package cli

import (
	"fmt"
	"strings"

	"github.com/ciceroaware/tip/internal/manifest"
	"github.com/ciceroaware/tip/internal/ops"
	"github.com/spf13/cobra"
	"golang.org/x/sys/windows"
)

func (a *App) newListCmd() *cobra.Command {
	var langFlag string
	var clsidFlag string
	var enabledOnly bool
	var includeLayouts bool

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List registered TSF Text Input Processors",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var langID uint16
			if langFlag != "" {
				parsed, err := manifest.ParseLangID(langFlag)
				if err != nil {
					return usageErr(fmt.Errorf("invalid --lang %q: %w", langFlag, err))
				}
				langID = parsed
			}

			var filterCLSID *windows.GUID
			if clsidFlag != "" {
				g, err := manifest.ParseGUID(clsidFlag)
				if err != nil {
					return usageErr(fmt.Errorf("invalid --clsid %q: %w", clsidFlag, err))
				}
				filterCLSID = &g
			}

			items, err := ops.List(ops.ListOptions{
				LangID:         langID,
				FilterCLSID:    filterCLSID,
				EnabledOnly:    enabledOnly,
				IncludeLayouts: includeLayouts,
			})
			if err != nil {
				return err
			}

			if a.JSONOutput {
				return a.writeJSON(items)
			}

			if len(items) == 0 {
				fmt.Fprintln(a.Out, "No matching TSF profiles found.")
				return nil
			}

			for _, item := range items {
				if item.Type == "tip" {
					state := "disabled"
					if item.Active {
						state = "active"
					} else if item.Enabled {
						state = "enabled"
					}
					fmt.Fprintf(a.Out, "%s  %s/%s  [%s]  %s\n", item.LangID, item.CLSID, item.ProfileGUID, state, item.Description)
					for _, view := range []string{"64", "32"} {
						if srv, ok := item.COMServers[view]; ok {
							fmt.Fprintf(a.Out, "  dll(%s): %s\n", view, srv.DLLPath)
						}
					}
					if len(item.Categories) > 0 {
						fmt.Fprintf(a.Out, "  categories: %s\n", strings.Join(item.Categories, ", "))
					}
				} else {
					state := "disabled"
					if item.Active {
						state = "active"
					} else if item.Enabled {
						state = "enabled"
					}
					fmt.Fprintf(a.Out, "%s  keyboard-layout:%s  [%s]\n", item.LangID, item.HKL, state)
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&langFlag, "lang", "", "Filter by LANGID or BCP-47 tag (e.g. ja-JP, 0x0411)")
	cmd.Flags().StringVar(&clsidFlag, "clsid", "", "Filter by TIP CLSID GUID")
	cmd.Flags().BoolVar(&enabledOnly, "enabled-only", false, "Show only enabled profiles")
	cmd.Flags().BoolVar(&includeLayouts, "include-layouts", false, "Include standard keyboard layouts in addition to TIPs")
	return cmd
}
