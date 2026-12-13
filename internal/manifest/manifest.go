// SPDX-License-Identifier: MIT

// Package manifest loads and validates declarative TIP installation manifests.
package manifest

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/windows"
)

// Manifest defines metadata required to install or uninstall a TSF TIP.
// DLL and icon paths are supplied via CLI arguments rather than the manifest.
type Manifest struct {
	CLSID           string    `json:"clsid"`
	Description     string    `json:"description"`
	ThreadingModel  string    `json:"threading_model,omitempty"`
	Categories      []string  `json:"categories,omitempty"`
	Profiles        []Profile `json:"profiles,omitempty"`
	AppContainerACL *bool     `json:"app_container_acl,omitempty"`
}

// Profile defines a single TSF language profile for a TIP.
type Profile struct {
	GUID              string `json:"guid"`
	LangID            string `json:"lang_id"`
	Description       string `json:"description"`
	IconIndex         uint32 `json:"icon_index,omitempty"`
	SubstituteLayout  string `json:"substitute_layout,omitempty"`
	PreferredLayout   uint32 `json:"preferred_layout,omitempty"`
	EnabledByDefault  *bool  `json:"enabled_by_default,omitempty"`
	HiddenInSettingUI bool   `json:"hidden_in_setting_ui,omitempty"`
}

// ResolvedManifest is a validated, normalized manifest ready for installation.
type ResolvedManifest struct {
	CLSID           windows.GUID
	Description     string
	ThreadingModel  string
	Categories      []windows.GUID
	Profiles        []ResolvedProfile
	AppContainerACL bool
}

// ResolvedProfile is a validated, normalized language profile.
type ResolvedProfile struct {
	GUID              windows.GUID
	LangID            uint16
	Description       string
	IconFile          string
	IconIndex         uint32
	SubstituteHKL     uintptr
	PreferredLayout   uint32
	EnabledByDefault  bool
	HiddenInSettingUI bool
}

// CategoryAliases maps friendly category names to TSF category GUID strings.
var CategoryAliases = map[string]string{
	"keyboard":                   "{34745C63-B2F0-4784-8B67-5E12C8701A31}", // GUID_TFCAT_TIP_KEYBOARD
	"speech":                     "{B5A73CD1-8355-426B-A161-259808F26B14}", // GUID_TFCAT_TIP_SPEECH
	"handwriting":                "{246ECB87-C2F2-4ABE-905B-C8B38ADD2C43}", // GUID_TFCAT_TIP_HANDWRITING
	"display-attribute-provider": "{046B8C80-1647-40F7-9B21-B93B81AABC1B}", // GUID_TFCAT_DISPLAYATTRIBUTEPROVIDER
	"secure-mode":                "{49D2F9CE-1F5E-11D7-A6D3-00065B84435C}", // GUID_TFCAT_TIPCAP_SECUREMODE
	"ui-element-enabled":         "{49D2F9CF-1F5E-11D7-A6D3-00065B84435C}", // GUID_TFCAT_TIPCAP_UIELEMENTENABLED
	"input-mode-compartment":     "{CCF05DD7-4A87-11D7-A6E2-00065B84435C}", // GUID_TFCAT_TIPCAP_INPUTMODECOMPARTMENT
	"comless":                    "{364215D9-75BC-11D7-A6EF-00065B84435C}", // GUID_TFCAT_TIPCAP_COMLESS
	"wow16":                      "{364215DA-75BC-11D7-A6EF-00065B84435C}", // GUID_TFCAT_TIPCAP_WOW16
	"immersive":                  "{13A016DF-560B-46CD-947A-4C3AF1E0E35D}", // GUID_TFCAT_TIPCAP_IMMERSIVESUPPORT
	"immersive-only":             "{3A4259AC-640D-4AD4-89F7-1EB67E7C4EE8}", // GUID_TFCAT_TIPCAP_IMMERSIVEONLY
	"local-server":               "{74769EE9-4A66-4F9D-90D6-BF8B7C3EB461}", // GUID_TFCAT_TIPCAP_LOCALSERVER
	"tsf3":                       "{07DCB4AF-98DE-4548-BEF7-25BD45979A1F}", // GUID_TFCAT_TIPCAP_TSF3
	"dual-mode":                  "{3AF314A2-D79F-4B1B-9992-15086D339B05}", // GUID_TFCAT_TIPCAP_DUALMODE
	"systray":                    "{25504FB4-7BAB-4BC1-9C69-CF81890F0EF5}", // GUID_TFCAT_TIPCAP_SYSTRAYSUPPORT
}

// CommonLangIDs maps common BCP-47 language tags (lowercased) to Win32 LANGIDs.
var CommonLangIDs = map[string]uint16{
	"en-us":   0x0409,
	"en-gb":   0x0809,
	"ja":      0x0411,
	"ja-jp":   0x0411,
	"zh-cn":   0x0804,
	"zh-hans": 0x0804,
	"zh-tw":   0x0404,
	"zh-hant": 0x0404,
	"zh-hk":   0x0C04,
	"ko":      0x0412,
	"ko-kr":   0x0412,
	"de-de":   0x0407,
	"fr-fr":   0x040C,
	"es-es":   0x0C0A,
	"it-it":   0x0410,
	"pt-br":   0x0416,
	"ru-ru":   0x0419,
	"vi-vn":   0x042A,
	"th-th":   0x041E,
}

// Load reads a Manifest from a file path, or from stdin when path == "-".
func Load(path string, stdin io.Reader) (*Manifest, error) {
	var data []byte
	var err error

	if path == "-" {
		data, err = io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("read manifest from stdin: %w", err)
		}
	} else {
		absPath, absErr := filepath.Abs(path)
		if absErr != nil {
			return nil, fmt.Errorf("resolve manifest path %q: %w", path, absErr)
		}
		data, err = os.ReadFile(absPath)
		if err != nil {
			return nil, fmt.Errorf("read manifest %q: %w", absPath, err)
		}
	}

	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse manifest JSON: %w", err)
	}
	return &m, nil
}

// Resolve validates and normalizes a Manifest. iconDLLPath is used as the
// icon_file for all language profiles (typically the installed TIP DLL path).
func (m *Manifest) Resolve(iconDLLPath string) (*ResolvedManifest, error) {
	clsid, err := ParseGUID(m.CLSID)
	if err != nil {
		return nil, fmt.Errorf("invalid clsid %q: %w", m.CLSID, err)
	}

	threading := m.ThreadingModel
	if threading == "" {
		threading = "Apartment"
	}

	cats := make([]windows.GUID, 0, len(m.Categories))
	for _, c := range m.Categories {
		g, err := ParseCategory(c)
		if err != nil {
			return nil, fmt.Errorf("invalid category %q: %w", c, err)
		}
		cats = append(cats, g)
	}

	profiles := make([]ResolvedProfile, 0, len(m.Profiles))
	for i, p := range m.Profiles {
		pg, err := ParseGUID(p.GUID)
		if err != nil {
			return nil, fmt.Errorf("profiles[%d]: invalid guid %q: %w", i, p.GUID, err)
		}
		langID, err := ParseLangID(p.LangID)
		if err != nil {
			return nil, fmt.Errorf("profiles[%d]: invalid lang_id %q: %w", i, p.LangID, err)
		}
		if p.Description == "" {
			return nil, fmt.Errorf("profiles[%d]: description is required", i)
		}
		var subHKL uintptr
		if p.SubstituteLayout != "" {
			v, err := parseHexUint(p.SubstituteLayout)
			if err != nil {
				return nil, fmt.Errorf("profiles[%d]: invalid substitute_layout %q: %w", i, p.SubstituteLayout, err)
			}
			subHKL = uintptr(v)
		}
		enabled := true
		if p.EnabledByDefault != nil {
			enabled = *p.EnabledByDefault
		}
		profiles = append(profiles, ResolvedProfile{
			GUID:              pg,
			LangID:            langID,
			Description:       p.Description,
			IconFile:          iconDLLPath,
			IconIndex:         p.IconIndex,
			SubstituteHKL:     subHKL,
			PreferredLayout:   p.PreferredLayout,
			EnabledByDefault:  enabled,
			HiddenInSettingUI: p.HiddenInSettingUI,
		})
	}

	aclEnabled := true
	if m.AppContainerACL != nil {
		aclEnabled = *m.AppContainerACL
	}

	desc := m.Description
	if desc == "" && len(profiles) > 0 {
		desc = profiles[0].Description
	}

	return &ResolvedManifest{
		CLSID:           clsid,
		Description:     desc,
		ThreadingModel:  threading,
		Categories:      cats,
		Profiles:        profiles,
		AppContainerACL: aclEnabled,
	}, nil
}

// ParseGUID parses a GUID string with or without surrounding braces.
func ParseGUID(s string) (windows.GUID, error) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return windows.GUID{}, fmt.Errorf("empty GUID")
	}
	if !strings.HasPrefix(trimmed, "{") {
		trimmed = "{" + trimmed + "}"
	}
	return windows.GUIDFromString(trimmed)
}

// ParseCategory resolves either a friendly category alias or a raw GUID string.
func ParseCategory(s string) (windows.GUID, error) {
	key := strings.ToLower(strings.TrimSpace(s))
	key = strings.ReplaceAll(key, "_", "-")
	if mapped, ok := CategoryAliases[key]; ok {
		return ParseGUID(mapped)
	}
	return ParseGUID(s)
}

// ParseLangID parses a Win32 LANGID given as hex ("0x0411"), decimal ("1041"),
// or a common BCP-47 tag ("ja-JP", "en-US").
func ParseLangID(s string) (uint16, error) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return 0, fmt.Errorf("empty lang_id")
	}
	if id, ok := CommonLangIDs[strings.ToLower(trimmed)]; ok {
		return id, nil
	}
	v, err := strconv.ParseUint(trimmed, 0, 16)
	if err != nil {
		return 0, fmt.Errorf("expected hex/decimal LANGID or BCP-47 tag (e.g. 0x0411, ja-JP): %w", err)
	}
	if v == 0 {
		return 0, fmt.Errorf("lang_id must be non-zero")
	}
	return uint16(v), nil
}

func parseHexUint(s string) (uint64, error) {
	trimmed := strings.TrimSpace(s)
	if strings.HasPrefix(trimmed, "0x") || strings.HasPrefix(trimmed, "0X") {
		return strconv.ParseUint(trimmed[2:], 16, 64)
	}
	return strconv.ParseUint(trimmed, 16, 64)
}
