// SPDX-License-Identifier: MIT

package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/ciceroaware/tip/internal/manifest"
	"github.com/ciceroaware/tip/internal/ops"
	"github.com/ciceroaware/tip/internal/win32"
	"github.com/spf13/cobra"
)

func (a *App) newInstallCmd() *cobra.Command {
	var noACL bool

	cmd := &cobra.Command{
		Use:   "install <manifest.json | -> <source.dll> [dest.dll | dest-dir]",
		Short: "Install a TSF TIP DLL (optionally copying to dest), ACL, COM server, and profiles",
		Long: "Install deploys a TSF TIP DLL, grants AppContainer Read+Execute ACL on the final destination, " +
			"registers the COM InprocServer32 entry in the PE-matched registry view, and registers TSF profiles and categories. " +
			"When destination is omitted, the DLL is installed in-place (destination == source).",
		Args: cobra.RangeArgs(2, 3),
		RunE: func(cmd *cobra.Command, args []string) error {
			manifestArg := args[0]
			srcArg := args[1]
			var dstArg string
			if len(args) == 3 {
				dstArg = args[2]
			}

			// Inspect source PE and resolve final destination path before elevating.
			plan, err := ops.PrepareInstall(srcArg, dstArg)
			if err != nil {
				return usageErr(err)
			}

			var stagedPath string
			var m *manifest.Manifest

			if manifestArg == "-" && !a.DryRun && !win32.IsElevated() && a.Elevate {
				data, readErr := io.ReadAll(a.In)
				if readErr != nil {
					return fmt.Errorf("read manifest from stdin: %w", readErr)
				}
				tmpFile, tmpErr := os.CreateTemp("", "tip-manifest-*.json")
				if tmpErr != nil {
					return fmt.Errorf("stage stdin manifest for elevation: %w", tmpErr)
				}
				stagedPath = tmpFile.Name()
				_, writeErr := tmpFile.Write(data)
				_ = tmpFile.Close()
				defer os.Remove(stagedPath)
				if writeErr != nil {
					return fmt.Errorf("write staged manifest: %w", writeErr)
				}
				m, err = manifest.Load(stagedPath, a.In)
			} else {
				m, err = manifest.Load(manifestArg, a.In)
			}
			if err != nil {
				return usageErr(err)
			}

			// Use the final installed DLL path as the profile icon_file.
			rm, err := m.Resolve(plan.DestPath)
			if err != nil {
				return usageErr(err)
			}
			if noACL {
				rm.AppContainerACL = false
			}

			// Registration in HKLM (COM + TSF) always requires administrator privileges,
			// and elevation also covers writing/ACL changes at plan.DestPath.
			if !a.DryRun {
				elevArgs := buildInstallElevateArgs(manifestArg, stagedPath, plan.SourcePath, plan.DestPath, noACL, a.JSONOutput)
				handled, elevErr := a.runElevatedIfNeeded(elevArgs)
				if handled {
					return elevErr
				}
			}

			res, err := ops.Install(rm, plan, a.DryRun)
			if err != nil {
				return err
			}

			if a.JSONOutput {
				return a.writeJSON(res)
			}

			prefix := "Installed"
			if res.DryRun {
				prefix = "[dry-run] Would install"
			}
			fmt.Fprintf(a.Out, "%s TIP %s (%s)\n", prefix, res.CLSID, res.Description)
			if res.Copied {
				fmt.Fprintf(a.Out, "  DLL (%s / %s-bit): %s -> %s\n", res.Arch, res.RegistryView, res.SourcePath, res.DestPath)
			} else {
				fmt.Fprintf(a.Out, "  DLL (%s / %s-bit, in-place): %s\n", res.Arch, res.RegistryView, res.DestPath)
			}
			if res.InUse {
				if res.DryRun {
					fmt.Fprintf(a.Out, "  status: destination DLL is IN USE by %d process(es); will rename old DLL aside\n", len(res.Holders))
				} else if res.RenamedOldPath != "" {
					fmt.Fprintf(a.Out, "  note: destination DLL was in use; renamed old file to %s\n", res.RenamedOldPath)
				}
			}
			fmt.Fprintf(a.Out, "  COM (%s-bit): %s [ThreadingModel=%s]\n", res.RegistryView, res.DestPath, res.ThreadingModel)
			if res.ACLResult != nil {
				if res.ACLResult.AlreadyOK {
					fmt.Fprintf(a.Out, "  ACL: %s (AppContainer RX already present)\n", res.ACLResult.Path)
				} else {
					fmt.Fprintf(a.Out, "  ACL: %s (grant RX to %v)\n", res.ACLResult.Path, res.ACLResult.AddedSIDs)
				}
			}
			fmt.Fprintf(a.Out, "  TSF profiles: %d, categories: %d\n", res.ProfileCount, len(res.Categories))
			return nil
		},
	}

	cmd.Flags().BoolVar(&noACL, "no-acl", false, "Skip adding AppContainer Read+Execute ACL on the destination DLL")
	return cmd
}

func buildInstallElevateArgs(manifestArg, stagedPath, absSrc, absDst string, noACL, jsonOut bool) []string {
	args := []string{"install"}
	if jsonOut {
		args = append(args, "--json")
	}
	if noACL {
		args = append(args, "--no-acl")
	}
	if stagedPath != "" {
		args = append(args, stagedPath)
	} else {
		if abs, err := filepath.Abs(manifestArg); err == nil {
			args = append(args, abs)
		} else {
			args = append(args, manifestArg)
		}
	}
	args = append(args, absSrc, absDst)
	return args
}
