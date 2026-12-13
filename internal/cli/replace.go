// SPDX-License-Identifier: MIT

package cli

import (
	"fmt"
	"path/filepath"

	"github.com/ciceroaware/tip/internal/manifest"
	"github.com/ciceroaware/tip/internal/ops"
	"github.com/ciceroaware/tip/internal/win32"
	"github.com/spf13/cobra"
	"golang.org/x/sys/windows"
)

func (a *App) newReplaceCmd() *cobra.Command {
	var clsidFlag string
	var noACL bool

	cmd := &cobra.Command{
		Use:   "replace <source.dll> [dest.dll]",
		Short: "Replace a deployed TIP DLL safely (renames aside if currently in use)",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			srcArg := args[0]
			var dstArg string
			if len(args) == 2 {
				dstArg = args[1]
			}
			if dstArg != "" && clsidFlag != "" {
				return usageErr(fmt.Errorf("specify either a destination path or --clsid, not both"))
			}

			var clsid *windows.GUID
			if clsidFlag != "" {
				g, err := manifest.ParseGUID(clsidFlag)
				if err != nil {
					return usageErr(fmt.Errorf("invalid --clsid %q: %w", clsidFlag, err))
				}
				clsid = &g
			}

			info, dstPath, err := ops.ResolveReplaceTarget(srcArg, dstArg, clsid)
			if err != nil {
				return usageErr(err)
			}

			// Elevate only when not in dry-run AND the destination directory is not
			// writable by the current user (e.g. C:\Program Files\...).
			if !a.DryRun && !win32.IsElevated() && !win32.CanWriteDirectory(filepath.Dir(dstPath)) {
				absSrc, _ := filepath.Abs(srcArg)
				elevArgs := []string{"replace"}
				if a.JSONOutput {
					elevArgs = append(elevArgs, "--json")
				}
				if noACL {
					elevArgs = append(elevArgs, "--no-acl")
				}
				elevArgs = append(elevArgs, absSrc, dstPath)

				handled, elevErr := a.runElevatedIfNeeded(elevArgs)
				if handled {
					return elevErr
				}
			}

			res, err := ops.Replace(info, dstPath, !noACL, a.DryRun)
			if err != nil {
				return err
			}

			if a.JSONOutput {
				return a.writeJSON(res)
			}

			if res.DryRun {
				fmt.Fprintf(a.Out, "[dry-run] Would replace DLL (%s / %s-bit)\n", res.Arch, res.RegistryView)
				fmt.Fprintf(a.Out, "  from: %s\n  to:   %s\n", res.SourcePath, res.DestPath)
				if res.InUse {
					fmt.Fprintf(a.Out, "  status: IN USE by %d process(es); will rename old DLL aside and replace\n", len(res.Holders))
				}
				return nil
			}

			fmt.Fprintf(a.Out, "Replaced DLL (%s): %s -> %s\n", res.Arch, res.SourcePath, res.DestPath)
			if res.InUse {
				fmt.Fprintf(a.Out, "  note: destination DLL was in use; renamed old file to %s\n", res.RenamedOldPath)
				if res.PendingRebootDelete {
					fmt.Fprintf(a.Out, "  cleanup: scheduled old file for deletion on reboot\n")
				}
				if len(res.Holders) > 0 {
					fmt.Fprintf(a.Out, "  existing processes still using old DLL (%d): restart them or launch a new process to load the updated DLL\n", len(res.Holders))
					for _, h := range res.Holders {
						fmt.Fprintf(a.Out, "    PID %-6d %s (%s)\n", h.PID, h.AppName, h.AppType)
					}
				}
			}
			if res.ACLResult != nil {
				if res.ACLResult.AlreadyOK {
					fmt.Fprintf(a.Out, "  ACL: AppContainer RX already present\n")
				} else {
					fmt.Fprintf(a.Out, "  ACL: granted AppContainer RX to %v\n", res.ACLResult.AddedSIDs)
				}
			}
			if len(res.CleanedStaleFiles) > 0 {
				fmt.Fprintf(a.Out, "  cleaned %d stale .old file(s)\n", len(res.CleanedStaleFiles))
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&clsidFlag, "clsid", "", "Look up deployed DLL path from HKLM COM registration for this CLSID")
	cmd.Flags().BoolVar(&noACL, "no-acl", false, "Skip adding AppContainer Read+Execute ACL")
	return cmd
}
