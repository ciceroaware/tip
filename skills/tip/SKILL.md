---
name: tip
description: Use the `tip` CLI to install, uninstall, list, inspect locks, and update Windows TSF Text Input Processor (TIP) DLLs during development.
---

# Developing Windows TSF TIP DLLs with `tip`

Use `tip` (`tip.exe`) whenever you need to install, uninstall, inspect, or hot-replace a Windows TSF TIP DLL.

## Core Conventions

1. **Always pass `--json`** when parsing output programmatically.
2. **Preview mutating changes first with `--dry-run --json`** before requesting elevation.
3. **UAC elevation is strictly opt-in (`--elevate`)**: `tip` never triggers a UAC prompt unless `--elevate` is explicitly passed. If administrator privileges are needed without `--elevate`, `tip` exits immediately with code `3`.
   - `install` and `uninstall` always require administrator privileges (HKLM COM + TSF registration, plus destination writes when deploying to protected paths).
   - `replace` only requires administrator privileges if the final destination directory is not writable by the current user (for example under `C:\Program Files`).
   - `per-window-input` does not require administrator privileges, **but** `enable` / `disable` changes a **session-wide Windows user preference** (`SPI_SETTHREADLOCALINPUTSETTINGS`). Always check `tip per-window-input --json` first and ask the user before running `enable` or `disable`.
   - Inform the user before running a command with `--elevate` so they expect the UAC prompt.

## Manifest Schema (`tip.json`)

The manifest contains only TIP metadata (`dll` and `icon_file` are omitted and derived from the destination DLL path passed to `tip install`). Set `"enabled_by_default": false` during development so an unfinished TIP does not automatically enable itself:

```json
{
  "clsid": "{11111111-2222-3333-4444-555555555555}",
  "description": "My Sample TIP",
  "threading_model": "Apartment",
  "app_container_acl": true,
  "categories": ["keyboard", "immersive", "systray", "ui-element-enabled", "display-attribute-provider"],
  "profiles": [
    {
      "guid": "{AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE}",
      "lang_id": "ja-JP",
      "description": "My Sample IME",
      "icon_index": 0,
      "enabled_by_default": false
    }
  ]
}
```

Supported `categories` aliases (raw GUIDs are also accepted): `keyboard`, `speech`, `handwriting`, `display-attribute-provider`, `secure-mode`, `ui-element-enabled`, `input-mode-compartment`, `comless`, `wow16`, `immersive`, `immersive-only`, `local-server`, `tsf3`, `dual-mode`, `systray`.

## Typical Edit-Build-Deploy Loop (Admin Only at Start & End)

Keep the coding agent unelevated. Use `--elevate` only once at initial `install` and once at final `uninstall`; run the entire edit-build-update-test loop with standard user privileges by installing into a **user-writable** directory (with `"enabled_by_default": false`).

### 0. Check per-window input isolation (once before testing)
Check whether Windows *"Let me use a different input method for each app window"* (`SPI_GETTHREADLOCALINPUTSETTINGS`) is enabled so switching to the dev TIP in a test window does not hijack other apps:

```powershell
# Read-only check (safe to run anytime)
tip per-window-input --json

# If enabled is false, ask the user before enabling (session-wide user preference, no UAC needed):
tip per-window-input enable --json
```

### 1. First-time installation (Admin once)
Pass `<manifest.json | ->`, `<source.dll>`, and an optional `[dest.dll | dest-dir]`. For a zero-UAC inner loop, install into a user-writable path (or in-place):

```powershell
# Preview in-place installation without elevation
tip install tip.json build/x64/Debug/my_tip.dll --dry-run --json

# Install in-place (destination omitted => destination == source; requires --elevate for HKLM)
tip install tip.json build/x64/Debug/my_tip.dll --elevate --json

# Or copy to a user-writable dev slot (allows unprivileged replace later)
tip install tip.json build/x64/Debug/my_tip.dll C:\dev\tip-slot\my_tip.dll --elevate --json

# Or copy to Program Files (subsequent replace will require --elevate)
tip install tip.json build/x64/Release/my_tip.dll "C:\Program Files\MyTip\my_tip.dll" --elevate --json
tip install tip.json build/x64/Release/my_tip.dll "C:\Program Files\MyTip\" --elevate --json

# Pipe a manifest via stdin (-)
$manifest | tip install - build/x64/Debug/my_tip.dll --elevate --json
```

`tip install` automatically:
- Copies `<source.dll>` to `[dest]` when a different destination is given (safely renaming aside if the existing destination DLL is in use).
- Evaluates and grants Read+Execute ACL to `ALL APPLICATION PACKAGES` (`S-1-15-2-1`) on the **final destination DLL** so UWP/AppContainer apps (Windows 11 Notepad, Edge, etc.) can load DLLs located outside `Program Files`.
- Inspects the DLL's PE header and writes `HKLM\SOFTWARE\Classes\CLSID\{CLSID}\InprocServer32` to the matching 64-bit or 32-bit WOW64 registry view.
- Registers TSF profiles (using the final destination DLL path as `icon_file`) and categories via COM-less `msctf.dll` APIs.

### 2. Rebuilding and deploying a new DLL (User privileges only for local slots)
After rebuilding the TIP DLL, deploy it with `replace`. Elevation is evaluated against the **final destination**:

```powershell
# Local user-writable deployment: no --elevate needed
tip replace --clsid "{YOUR-CLSID}" build/x64/Debug/my_tip.dll --json
tip replace build/x64/Debug/my_tip.dll C:\dev\tip-slot\my_tip.dll --json

# Protected deployment (e.g. Program Files): pass --elevate
tip replace build/x64/Release/my_tip.dll "C:\Program Files\MyTip\my_tip.dll" --elevate --json
tip replace --clsid "{YOUR-CLSID}" build/x64/Release/my_tip.dll --elevate --json
```

**Important TSF behavior when `in_use: true`:**
- `tip replace` renames the locked DLL aside (`*.old.<timestamp>`), schedules it for deletion on reboot (when elevated; otherwise stale `*.old.*` files are cleaned up on the next `replace` after old processes exit), and moves the new DLL into place.
- **Processes that already loaded the old DLL continue executing the old binary in memory** until restarted.
- To test the new DLL immediately, check `holders` and launch a **fresh** test process (e.g., a new Notepad or Win32 edit control window):

```powershell
tip holders C:\dev\tip-slot\my_tip.dll --json
```

### 3. Inspecting installed TIPs
```powershell
tip list --json
tip list --lang ja-JP --json
tip list --clsid "{YOUR-CLSID}" --json
tip list --enabled-only --include-layouts --json
```

### 4. Cleaning up (Admin once)
Because a user-writable dev TIP can be loaded by any process that activates it (including elevated ones), be mindful of this exposure while it remains registered and run `tip uninstall` once you finish work:

```powershell
# Preview uninstall without elevation
tip uninstall --clsid "{YOUR-CLSID}" --dry-run --json

# Uninstall by manifest or CLSID (auto-discovers registered profiles & categories)
tip uninstall tip.json --elevate --json
tip uninstall --clsid "{YOUR-CLSID}" --elevate --json

# Limit COM cleanup to a specific registry view (all, 64, or 32)
tip uninstall --clsid "{YOUR-CLSID}" --view 64 --elevate --json

# Optionally restore shared input method if the user prefers
tip per-window-input disable --json
```

## Troubleshooting Checklist

- **TIP does not load in UWP / Windows 11 Notepad / Edge**:
  1. Ensure `"immersive"` (`GUID_TFCAT_TIPCAP_IMMERSIVESUPPORT`) is in `categories`.
  2. Do not pass `--no-acl`; AppContainer processes require RX ACL on the destination DLL (and any companion DLLs).
  3. Avoid linking Debug CRT (`vcruntime140d.dll`) unless it is accessible to AppContainer processes.
- **TIP works in 64-bit apps but not 32-bit apps (or vice versa)**:
  - Run `tip install` for both the x64 DLL and the x86 DLL.
- **Exit codes**:
  - `0`: success
  - `1`: Win32/runtime error
  - `2`: invalid arguments or manifest
  - `3`: administrator privileges required (pass `--elevate` or run elevated) or UAC canceled
