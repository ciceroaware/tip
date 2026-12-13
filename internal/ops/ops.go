// SPDX-License-Identifier: MIT

// Package ops implements the high-level operations behind tip CLI commands.
package ops

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ciceroaware/tip/internal/manifest"
	"github.com/ciceroaware/tip/internal/peinfo"
	"github.com/ciceroaware/tip/internal/win32"
	"golang.org/x/sys/windows"
)

// InstallPlan holds resolved paths and PE metadata for `tip install`.
type InstallPlan struct {
	SourcePath   string
	DestPath     string
	WillCopy     bool
	Arch         peinfo.Arch
	RegistryView peinfo.RegistryView
}

// InstallResult is the structured output of `tip install`.
type InstallResult struct {
	DryRun              bool                  `json:"dry_run"`
	CLSID               string                `json:"clsid"`
	Description         string                `json:"description"`
	SourcePath          string                `json:"source_path"`
	DestPath            string                `json:"dest_path"`
	Copied              bool                  `json:"copied"`
	Arch                peinfo.Arch           `json:"arch"`
	RegistryView        peinfo.RegistryView   `json:"registry_view"`
	ThreadingModel      string                `json:"threading_model"`
	InUse               bool                  `json:"in_use,omitempty"`
	RenamedOldPath      string                `json:"renamed_old_path,omitempty"`
	PendingRebootDelete bool                  `json:"pending_reboot_delete,omitempty"`
	CleanedStaleFiles   []string              `json:"cleaned_stale_files,omitempty"`
	Holders             []win32.ProcessHolder `json:"holders,omitempty"`
	ACLResult           *win32.ACLResult      `json:"acl_result,omitempty"`
	ProfileCount        int                   `json:"profile_count"`
	Categories          []string              `json:"categories,omitempty"`
	AppContainerACL     bool                  `json:"app_container_acl"`
}

// PrepareInstall inspects srcArg and resolves the final destination path.
// If dstArg is empty, the DLL is installed in-place (dest == source).
// If dstArg is an existing directory or ends with a path separator, the
// source filename is appended automatically.
func PrepareInstall(srcArg, dstArg string) (*InstallPlan, error) {
	absSrc, err := filepath.Abs(srcArg)
	if err != nil {
		return nil, fmt.Errorf("resolve source DLL %q: %w", srcArg, err)
	}

	info, err := peinfo.Inspect(absSrc)
	if err != nil {
		return nil, err
	}
	if !info.IsDLL {
		return nil, fmt.Errorf("%q is not a Windows DLL", absSrc)
	}

	absDst := absSrc
	if dstArg != "" {
		trailingSep := strings.HasSuffix(dstArg, `\`) || strings.HasSuffix(dstArg, `/`)
		resolvedDst, err := filepath.Abs(dstArg)
		if err != nil {
			return nil, fmt.Errorf("resolve destination path %q: %w", dstArg, err)
		}
		if trailingSep {
			absDst = filepath.Join(resolvedDst, filepath.Base(absSrc))
		} else if st, statErr := os.Stat(resolvedDst); statErr == nil && st.IsDir() {
			absDst = filepath.Join(resolvedDst, filepath.Base(absSrc))
		} else {
			absDst = resolvedDst
		}
	}

	return &InstallPlan{
		SourcePath:   absSrc,
		DestPath:     absDst,
		WillCopy:     !strings.EqualFold(absSrc, absDst),
		Arch:         info.Arch,
		RegistryView: info.RegistryView,
	}, nil
}

// Install deploys (when source != dest), applies AppContainer ACL to the final
// destination path, registers the COM InprocServer32 entry, and registers TSF
// profiles and categories.
func Install(rm *manifest.ResolvedManifest, plan *InstallPlan, dryRun bool) (*InstallResult, error) {
	catStrs := make([]string, 0, len(rm.Categories))
	for _, c := range rm.Categories {
		catStrs = append(catStrs, c.String())
	}

	res := &InstallResult{
		DryRun:          dryRun,
		CLSID:           rm.CLSID.String(),
		Description:     rm.Description,
		SourcePath:      plan.SourcePath,
		DestPath:        plan.DestPath,
		Copied:          plan.WillCopy,
		Arch:            plan.Arch,
		RegistryView:    plan.RegistryView,
		ThreadingModel:  rm.ThreadingModel,
		ProfileCount:    len(rm.Profiles),
		Categories:      catStrs,
		AppContainerACL: rm.AppContainerACL,
	}

	if plan.WillCopy {
		if _, err := os.Stat(plan.DestPath); err == nil {
			if holders, hErr := win32.FindFileHolders(plan.DestPath); hErr == nil && len(holders) > 0 {
				res.InUse = true
				res.Holders = holders
			}
		}
	}

	if dryRun {
		if rm.AppContainerACL {
			res.ACLResult = previewAppContainerACL(plan.DestPath)
		}
		return res, nil
	}

	if plan.WillCopy {
		rep, err := win32.ReplaceDLL(plan.SourcePath, plan.DestPath)
		if err != nil {
			return nil, err
		}
		res.InUse = res.InUse || rep.InUse
		res.RenamedOldPath = rep.RenamedOldPath
		res.PendingRebootDelete = rep.PendingRebootDelete
		res.CleanedStaleFiles = rep.CleanedStaleFiles
	}

	if rm.AppContainerACL {
		aclRes, err := win32.EnsureAppContainerACL(plan.DestPath, false)
		if err != nil {
			return nil, err
		}
		res.ACLResult = aclRes
	}

	if err := win32.RegisterCOMServer(rm.CLSID, plan.DestPath, rm.Description, rm.ThreadingModel, plan.RegistryView); err != nil {
		return nil, err
	}

	tsfProfiles := make([]win32.RegisterProfileParams, 0, len(rm.Profiles))
	for _, p := range rm.Profiles {
		tsfProfiles = append(tsfProfiles, win32.RegisterProfileParams{
			GUID:              p.GUID,
			LangID:            p.LangID,
			Description:       p.Description,
			IconFile:          p.IconFile,
			IconIndex:         p.IconIndex,
			SubstituteHKL:     p.SubstituteHKL,
			PreferredLayout:   p.PreferredLayout,
			EnabledByDefault:  p.EnabledByDefault,
			HiddenInSettingUI: p.HiddenInSettingUI,
		})
	}

	if err := win32.RegisterTIP(rm.CLSID, tsfProfiles, rm.Categories); err != nil {
		return nil, err
	}

	return res, nil
}

// previewAppContainerACL evaluates AppContainer ACL state at dstPath without
// modifying disk. If dstPath does not yet exist, it inspects the nearest
// existing ancestor directory to predict inherited access.
func previewAppContainerACL(dstPath string) *win32.ACLResult {
	if _, err := os.Stat(dstPath); err == nil {
		if aclRes, aclErr := win32.EnsureAppContainerACL(dstPath, true); aclErr == nil {
			return aclRes
		}
	}

	cur := filepath.Dir(dstPath)
	for {
		if _, err := os.Stat(cur); err == nil {
			if aclRes, aclErr := win32.EnsureAppContainerACL(cur, true); aclErr == nil {
				aclRes.Path = dstPath
				return aclRes
			}
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}

	return &win32.ACLResult{
		Path:      dstPath,
		AddedSIDs: []string{win32.AllApplicationPackagesSID},
		AlreadyOK: false,
	}
}

// UninstallResult is the structured output of `tip uninstall`.
type UninstallResult struct {
	DryRun          bool                  `json:"dry_run"`
	CLSID           string                `json:"clsid"`
	RemovedCOMViews []peinfo.RegistryView `json:"removed_com_views,omitempty"`
	TargetCOMViews  []peinfo.RegistryView `json:"target_com_views"`
}

// Uninstall removes TSF profiles/categories and COM InprocServer32 keys.
func Uninstall(clsid windows.GUID, profiles []win32.ProfileKey, categories []windows.GUID, views []peinfo.RegistryView, dryRun bool) (*UninstallResult, error) {
	if len(views) == 0 {
		views = []peinfo.RegistryView{peinfo.RegistryView64, peinfo.RegistryView32}
	}

	res := &UninstallResult{
		DryRun:         dryRun,
		CLSID:          clsid.String(),
		TargetCOMViews: views,
	}

	if dryRun {
		existing := win32.LookupCOMServer(clsid)
		for _, v := range views {
			if _, ok := existing[v]; ok {
				res.RemovedCOMViews = append(res.RemovedCOMViews, v)
			}
		}
		return res, nil
	}

	if err := win32.UnregisterTIP(clsid, profiles, categories); err != nil {
		return nil, err
	}

	removed, err := win32.UnregisterCOMServer(clsid, views)
	if err != nil {
		return nil, err
	}
	res.RemovedCOMViews = removed
	return res, nil
}

// ListItem represents a single entry in `tip list` output.
type ListItem struct {
	Type        string                         `json:"type"`
	LangID      string                         `json:"lang_id"`
	CLSID       string                         `json:"clsid,omitempty"`
	ProfileGUID string                         `json:"profile_guid,omitempty"`
	Description string                         `json:"description,omitempty"`
	Active      bool                           `json:"active"`
	Enabled     bool                           `json:"enabled"`
	HKL         string                         `json:"hkl,omitempty"`
	Categories  []string                       `json:"categories,omitempty"`
	COMServers  map[string]win32.COMServerInfo `json:"com_servers,omitempty"`
}

// ListOptions controls filtering for `tip list`.
type ListOptions struct {
	LangID         uint16
	FilterCLSID    *windows.GUID
	EnabledOnly    bool
	IncludeLayouts bool
}

// List enumerates installed TSF profiles enriched with COM registry info.
func List(opts ListOptions) ([]ListItem, error) {
	profiles, err := win32.ListProfiles(opts.LangID, opts.IncludeLayouts)
	if err != nil {
		return nil, err
	}

	comCache := make(map[windows.GUID]map[peinfo.RegistryView]win32.COMServerInfo)
	reverseCat := buildReverseCategoryMap()

	items := make([]ListItem, 0, len(profiles))
	for _, p := range profiles {
		if opts.FilterCLSID != nil && p.CLSID != *opts.FilterCLSID {
			continue
		}
		enabled := (p.Flags & win32.TFIppFlagEnabled) != 0
		if opts.EnabledOnly && !enabled {
			continue
		}

		item := ListItem{
			LangID:  fmt.Sprintf("0x%04X", p.LangID),
			Active:  (p.Flags & win32.TFIppFlagActive) != 0,
			Enabled: enabled,
		}

		if p.ProfileType == win32.TFProfileTypeInputProcessor {
			item.Type = "tip"
			item.CLSID = p.CLSID.String()
			item.ProfileGUID = p.GUIDProfile.String()
			item.Description = p.Description

			if len(p.Categories) > 0 {
				cats := make([]string, 0, len(p.Categories))
				for _, c := range p.Categories {
					if alias, ok := reverseCat[strings.ToUpper(c.String())]; ok {
						cats = append(cats, alias)
					} else {
						cats = append(cats, c.String())
					}
				}
				sort.Strings(cats)
				item.Categories = cats
			}

			servers, cached := comCache[p.CLSID]
			if !cached {
				servers = win32.LookupCOMServer(p.CLSID)
				comCache[p.CLSID] = servers
			}
			if len(servers) > 0 {
				item.COMServers = make(map[string]win32.COMServerInfo, len(servers))
				for view, srv := range servers {
					item.COMServers[string(view)] = srv
				}
			}
		} else {
			item.Type = "keyboard-layout"
			item.HKL = fmt.Sprintf("0x%08X", uint64(p.HKL))
		}

		items = append(items, item)
	}
	return items, nil
}

func buildReverseCategoryMap() map[string]string {
	m := make(map[string]string, len(manifest.CategoryAliases))
	for alias, guidStr := range manifest.CategoryAliases {
		m[strings.ToUpper(guidStr)] = alias
	}
	return m
}

// ReplaceResult is the structured output of `tip replace`.
type ReplaceResult struct {
	DryRun              bool                  `json:"dry_run"`
	SourcePath          string                `json:"source_path"`
	DestPath            string                `json:"dest_path"`
	Arch                peinfo.Arch           `json:"arch"`
	RegistryView        peinfo.RegistryView   `json:"registry_view"`
	InUse               bool                  `json:"in_use"`
	RenamedOldPath      string                `json:"renamed_old_path,omitempty"`
	PendingRebootDelete bool                  `json:"pending_reboot_delete,omitempty"`
	CleanedStaleFiles   []string              `json:"cleaned_stale_files,omitempty"`
	Holders             []win32.ProcessHolder `json:"holders,omitempty"`
	ACLResult           *win32.ACLResult      `json:"acl_result,omitempty"`
}

// ResolveReplaceTarget inspects srcPath and determines dstPath (either explicit
// or discovered from HKLM COM registration for clsid matching srcPath's PE view).
func ResolveReplaceTarget(srcPath, dstPath string, clsid *windows.GUID) (*peinfo.Info, string, error) {
	info, err := peinfo.Inspect(srcPath)
	if err != nil {
		return nil, "", err
	}
	if !info.IsDLL {
		return nil, "", fmt.Errorf("%q is not a Windows DLL", srcPath)
	}

	if dstPath != "" {
		absDst, err := filepath.Abs(dstPath)
		if err != nil {
			return nil, "", fmt.Errorf("resolve destination path %q: %w", dstPath, err)
		}
		return info, absDst, nil
	}

	if clsid == nil {
		return nil, "", fmt.Errorf("either a destination DLL path or --clsid must be provided")
	}

	servers := win32.LookupCOMServer(*clsid)
	srv, ok := servers[info.RegistryView]
	if !ok {
		return nil, "", fmt.Errorf("CLSID %s has no registered InprocServer32 in %s-bit registry view (matched %s DLL)", clsid.String(), info.RegistryView, info.Arch)
	}
	return info, srv.DLLPath, nil
}

// Replace deploys srcPath to dstPath, handling in-use locks and AppContainer ACLs.
func Replace(info *peinfo.Info, dstPath string, applyACL, dryRun bool) (*ReplaceResult, error) {
	absSrc, err := filepath.Abs(info.Path)
	if err != nil {
		return nil, err
	}

	holders, _ := win32.FindFileHolders(dstPath)

	res := &ReplaceResult{
		DryRun:       dryRun,
		SourcePath:   absSrc,
		DestPath:     dstPath,
		Arch:         info.Arch,
		RegistryView: info.RegistryView,
		InUse:        len(holders) > 0,
		Holders:      holders,
	}

	if dryRun {
		if applyACL {
			res.ACLResult = previewAppContainerACL(dstPath)
		}
		return res, nil
	}

	rep, err := win32.ReplaceDLL(absSrc, dstPath)
	if err != nil {
		return nil, err
	}
	res.InUse = rep.InUse || len(holders) > 0
	res.RenamedOldPath = rep.RenamedOldPath
	res.PendingRebootDelete = rep.PendingRebootDelete
	res.CleanedStaleFiles = rep.CleanedStaleFiles

	if applyACL {
		aclRes, err := win32.EnsureAppContainerACL(dstPath, false)
		if err != nil {
			return nil, err
		}
		res.ACLResult = aclRes
	}
	return res, nil
}
