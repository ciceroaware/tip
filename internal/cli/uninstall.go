// SPDX-License-Identifier: MIT

package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/ciceroaware/tip/internal/manifest"
	"github.com/ciceroaware/tip/internal/ops"
	"github.com/ciceroaware/tip/internal/peinfo"
	"github.com/ciceroaware/tip/internal/win32"
	"github.com/spf13/cobra"
	"golang.org/x/sys/windows"
)

func (a *App) newUninstallCmd() *cobra.Command {
	var clsidFlag string
	var viewFlag string

	cmd := &cobra.Command{
		Use:   "uninstall [manifest.json | -]",
		Short: "Uninstall a TSF TIP's profiles, categories, and COM server registration",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && clsidFlag == "" {
				return usageErr(fmt.Errorf("provide either a manifest path or --clsid"))
			}
			if len(args) > 0 && clsidFlag != "" {
				return usageErr(fmt.Errorf("specify either a manifest path or --clsid, not both"))
			}

			views, err := parseViewsFlag(viewFlag)
			if err != nil {
				return usageErr(err)
			}

			var clsid windows.GUID
			var profiles []win32.ProfileKey
			var categories []windows.GUID
			var stagedPath string

			if len(args) == 1 {
				manifestArg := args[0]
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
				rm, err := m.Resolve("")
				if err != nil {
					return usageErr(err)
				}
				clsid = rm.CLSID
				categories = rm.Categories
				for _, p := range rm.Profiles {
					profiles = append(profiles, win32.ProfileKey{
						LangID: p.LangID,
						GUID:   p.GUID,
					})
				}
			} else {
				clsid, err = manifest.ParseGUID(clsidFlag)
				if err != nil {
					return usageErr(fmt.Errorf("invalid --clsid %q: %w", clsidFlag, err))
				}
			}

			if !a.DryRun {
				elevArgs := buildUninstallElevateArgs(args, stagedPath, clsidFlag, viewFlag, a.JSONOutput)
				handled, elevErr := a.runElevatedIfNeeded(elevArgs)
				if handled {
					return elevErr
				}
			}

			res, err := ops.Uninstall(clsid, profiles, categories, views, a.DryRun)
			if err != nil {
				return err
			}

			if a.JSONOutput {
				return a.writeJSON(res)
			}

			prefix := "Uninstalled"
			if res.DryRun {
				prefix = "[dry-run] Would uninstall"
			}
			fmt.Fprintf(a.Out, "%s TIP %s\n", prefix, res.CLSID)
			if len(res.RemovedCOMViews) > 0 {
				fmt.Fprintf(a.Out, "  COM registry views: %v\n", res.RemovedCOMViews)
			} else {
				fmt.Fprintf(a.Out, "  COM registry views: none found\n")
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&clsidFlag, "clsid", "", "TIP CLSID GUID to uninstall")
	cmd.Flags().StringVar(&viewFlag, "view", "all", "Registry views to clean: all, 64, or 32")
	return cmd
}

func parseViewsFlag(v string) ([]peinfo.RegistryView, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "all":
		return []peinfo.RegistryView{peinfo.RegistryView64, peinfo.RegistryView32}, nil
	case "64":
		return []peinfo.RegistryView{peinfo.RegistryView64}, nil
	case "32":
		return []peinfo.RegistryView{peinfo.RegistryView32}, nil
	default:
		return nil, fmt.Errorf("invalid --view %q (expected all, 64, or 32)", v)
	}
}

func buildUninstallElevateArgs(args []string, stagedPath, clsidFlag, viewFlag string, jsonOut bool) []string {
	out := []string{"uninstall"}
	if jsonOut {
		out = append(out, "--json")
	}
	if viewFlag != "" && viewFlag != "all" {
		out = append(out, "--view", viewFlag)
	}
	if clsidFlag != "" {
		out = append(out, "--clsid", clsidFlag)
	}
	if stagedPath != "" {
		out = append(out, stagedPath)
	} else if len(args) == 1 {
		if abs, err := filepath.Abs(args[0]); err == nil {
			out = append(out, abs)
		} else {
			out = append(out, args[0])
		}
	}
	return out
}
