// SPDX-License-Identifier: MIT

package manifest

import (
	"strings"
	"testing"
)

func TestParseGUID(t *testing.T) {
	g1, err := ParseGUID("34745C63-B2F0-4784-8B67-5E12C8701A31")
	if err != nil {
		t.Fatalf("ParseGUID without braces failed: %v", err)
	}
	g2, err := ParseGUID("{34745C63-B2F0-4784-8B67-5E12C8701A31}")
	if err != nil {
		t.Fatalf("ParseGUID with braces failed: %v", err)
	}
	if g1 != g2 {
		t.Fatalf("GUID mismatch: %v != %v", g1, g2)
	}
	if _, err := ParseGUID("not-a-guid"); err == nil {
		t.Fatalf("expected error for invalid GUID")
	}
}

func TestParseCategory(t *testing.T) {
	kb, err := ParseCategory("keyboard")
	if err != nil {
		t.Fatalf("ParseCategory(keyboard) failed: %v", err)
	}
	kbRaw, err := ParseGUID("{34745C63-B2F0-4784-8B67-5E12C8701A31}")
	if err != nil {
		t.Fatal(err)
	}
	if kb != kbRaw {
		t.Fatalf("keyboard alias mismatch: got %s, want %s", kb, kbRaw)
	}

	imm, err := ParseCategory("IMMERSIVE")
	if err != nil {
		t.Fatalf("ParseCategory(IMMERSIVE) failed: %v", err)
	}
	if imm.String() != "{13A016DF-560B-46CD-947A-4C3AF1E0E35D}" {
		t.Fatalf("unexpected immersive GUID: %s", imm)
	}

	disp, err := ParseCategory("display_attribute_provider")
	if err != nil {
		t.Fatalf("ParseCategory(display_attribute_provider) failed: %v", err)
	}
	if disp.String() != "{046B8C80-1647-40F7-9B21-B93B81AABC1B}" {
		t.Fatalf("unexpected display attribute GUID: %s", disp)
	}

	for alias, want := range map[string]string{
		"immersive-only": "{3A4259AC-640D-4AD4-89F7-1EB67E7C4EE8}",
		"local-server":   "{74769EE9-4A66-4F9D-90D6-BF8B7C3EB461}",
		"tsf3":           "{07DCB4AF-98DE-4548-BEF7-25BD45979A1F}",
		"dual-mode":      "{3AF314A2-D79F-4B1B-9992-15086D339B05}",
	} {
		got, err := ParseCategory(alias)
		if err != nil {
			t.Fatalf("ParseCategory(%q) failed: %v", alias, err)
		}
		if got.String() != want {
			t.Fatalf("ParseCategory(%q) = %s, want %s", alias, got, want)
		}
	}
}

func TestParseLangID(t *testing.T) {
	tests := []struct {
		in   string
		want uint16
	}{
		{"ja-JP", 0x0411},
		{"JA", 0x0411},
		{"en-US", 0x0409},
		{"0x0411", 0x0411},
		{"1041", 0x0411},
	}
	for _, tc := range tests {
		got, err := ParseLangID(tc.in)
		if err != nil {
			t.Fatalf("ParseLangID(%q) error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("ParseLangID(%q) = 0x%04X, want 0x%04X", tc.in, got, tc.want)
		}
	}

	if _, err := ParseLangID("0"); err == nil {
		t.Fatalf("expected error for zero lang_id")
	}
}

func TestLoadAndResolveStdin(t *testing.T) {
	raw := `{
		"clsid": "{11111111-2222-3333-4444-555555555555}",
		"description": "Sample TIP",
		"categories": ["keyboard", "immersive", "ui-element-enabled"],
		"profiles": [
			{
				"guid": "{AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE}",
				"lang_id": "ja-JP",
				"description": "Sample Japanese IME",
				"icon_index": 2
			}
		]
	}`

	m, err := Load("-", strings.NewReader(raw))
	if err != nil {
		t.Fatalf("Load from stdin failed: %v", err)
	}

	destDLL := `C:\Program Files\SampleTip\sample_tip.dll`
	rm, err := m.Resolve(destDLL)
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}

	if rm.ThreadingModel != "Apartment" {
		t.Fatalf("default ThreadingModel = %q, want Apartment", rm.ThreadingModel)
	}
	if !rm.AppContainerACL {
		t.Fatalf("default AppContainerACL = false, want true")
	}
	if len(rm.Categories) != 3 {
		t.Fatalf("len(Categories) = %d, want 3", len(rm.Categories))
	}
	if len(rm.Profiles) != 1 {
		t.Fatalf("len(Profiles) = %d, want 1", len(rm.Profiles))
	}
	p := rm.Profiles[0]
	if p.LangID != 0x0411 || !p.EnabledByDefault || p.IconFile != destDLL || p.IconIndex != 2 {
		t.Fatalf("unexpected profile: %+v", p)
	}
}
