# tip

A lightweight Windows CLI for developing, installing, and deploying **TSF (Text Services Framework)** Text Input Processor (TIP) DLLs—designed for both humans and coding agents.

```mermaid
---
config:
  flowchart:
    wrappingWidth: 400
---
flowchart TD
  subgraph setup["1. One-time Setup"]
    direction LR
    pwi["tip per-window-input enable"] --> inst["tip install --elevate"]
  end

  subgraph loop["2. Inner Dev Loop (Zero UAC)"]
    direction LR
    build["Edit & build TIP DLL"] --> upd["tip replace"]
    upd --> test["Test in fresh window"]
    test --> build
  end

  subgraph teardown["3. Teardown"]
    uninst["tip uninstall --elevate"]
  end

  setup --> loop --> teardown
```

## Features

- **No more `regsvr32`** — `tip` handles COM `InprocServer32`, TSF profiles, and categories externally from a minimal JSON manifest, automatically matching 64-bit or 32-bit WOW64 registry views to each DLL's PE architecture.
- **Deploy anywhere, not just `Program Files`** — Automatically grants `ALL APPLICATION PACKAGES` (`S-1-15-2-1`) read/execute permission on the installed DLL so UWP and sandboxed apps (such as Windows 11 Notepad and Edge) can load it.
- **Safe in-use DLL replacement** — Renames locked DLLs aside (Windows Installer style), cleans up stale `.old` files, and reports locking processes via Restart Manager.
- **Zero-UAC inner dev loop** — Combines per-window input isolation with unprivileged `replace` so administrator rights are only needed at initial install and final uninstall.
- **Built for coding agents** — `--json`, `--dry-run`, deterministic exit codes, opt-in `--elevate` with stdout/stderr forwarding, and an Agent Skills `SKILL.md`.

## Commands

| Command | Elevation | Summary |
| :--- | :--- | :--- |
| `tip install` | Required | Deploy a TIP DLL (or install in-place), set AppContainer ACL, and register COM + TSF |
| `tip uninstall` | Required | Remove TSF profiles, categories, and COM `InprocServer32` keys |
| `tip list` | Not required | List installed TSF TIPs and their DLL paths (like `adb shell ime list`) |
| `tip replace` | Conditional | Replace a deployed DLL safely, renaming aside if currently in use |
| `tip holders` | Not required | List processes currently locking/loading a DLL (via Restart Manager) |
| `tip per-window-input` | Not required | Query or toggle Windows "different input method for each app window" |

> [!NOTE]
> Commands that require elevation must be run from an elevated terminal or with the `--elevate` flag (opt-in UAC). For `tip replace`, elevation is only required when the destination directory is not writable by the current user (for example under `C:\Program Files`).

## Installation

### Prebuilt Binaries

Download `tip-vX.Y.Z-windows-amd64.zip` or `tip-vX.Y.Z-windows-arm64.zip` from [GitHub Releases](https://github.com/ciceroaware/tip/releases) and extract `tip.exe` into a directory on your `PATH`.

### Go Install

```powershell
go install github.com/ciceroaware/tip/cmd/tip@latest
```

### Building from Source

Requires Go 1.26+ on Windows (or cross-compile from Linux/macOS with `GOOS=windows GOARCH=amd64`):

```powershell
go build -trimpath -ldflags="-s -w" -o tip.exe ./cmd/tip
```

Run tests on Windows:

```powershell
go test -v ./...
```

## Usage

### Manifest (`tip.json`)

The manifest describes only the TIP's metadata—DLL and icon paths are determined from the destination path passed to `tip install`:

```json
{
  "clsid": "{11111111-2222-3333-4444-555555555555}",
  "description": "My Sample TIP",
  "threading_model": "Apartment",
  "app_container_acl": true,
  "categories": [
    "keyboard",
    "immersive",
    "systray",
    "ui-element-enabled",
    "display-attribute-provider"
  ],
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

For multi-architecture TIPs, run `tip install` once per DLL (`x64`, `x86`, `arm64`). `tip` inspects each DLL's PE header automatically to write `InprocServer32` to the matching 64-bit or 32-bit WOW64 registry view.

Supported `categories` aliases (raw GUID strings are also accepted):
`keyboard`, `speech`, `handwriting`, `display-attribute-provider`, `secure-mode`, `ui-element-enabled`, `input-mode-compartment`, `comless`, `wow16`, `immersive`, `immersive-only`, `local-server`, `tsf3`, `dual-mode`, `systray`.

### Examples

```powershell
# Preview in-place installation without elevation
tip install tip.json build/x64/Debug/my_tip.dll --dry-run --json

# Install in-place (destination omitted => destination == source)
tip install tip.json build/x64/Debug/my_tip.dll --elevate

# Copy to a destination path (or directory) and install
tip install tip.json build/x64/Release/my_tip.dll "C:\Program Files\MyTip\my_tip.dll" --elevate
tip install tip.json build/x64/Release/my_tip.dll "C:\Program Files\MyTip\" --elevate

# Install from stdin JSON manifest
Get-Content tip.json | tip install - build/x64/Debug/my_tip.dll --elevate

# List registered TIPs (optionally filtered by language or CLSID)
tip list --lang ja-JP --json

# Replace a deployed DLL in a user-writable folder (no elevation needed;
# --clsid auto-resolves the deployed path from HKLM by PE arch)
tip replace --clsid "{11111111-2222-3333-4444-555555555555}" build/x64/Debug/my_tip.dll
tip replace build/x64/Debug/my_tip.dll C:\dev\deployed\my_tip.dll

# Replace a deployed DLL under Program Files (pass --elevate)
tip replace build/x64/Release/my_tip.dll "C:\Program Files\MyTip\my_tip.dll" --elevate

# Inspect which processes currently hold a DLL
tip holders C:\dev\deployed\my_tip.dll --json

# Query or toggle Windows "different input method for each app window" (no elevation needed)
tip per-window-input --json
tip per-window-input enable
tip per-window-input disable

# Uninstall by manifest or CLSID
tip uninstall tip.json --elevate
tip uninstall --clsid "{11111111-2222-3333-4444-555555555555}" --elevate
```

### Unprivileged Development Loop (Admin Only at Start & End)

You do not need to run your coding agent or build loop as Administrator. Administrator privileges are only required once at setup (`tip install`) and once at teardown (`tip uninstall`).

#### 1. One-time setup (Admin once)

Enable per-window input isolation (standard user preference; no elevation required) so switching to your dev TIP in a test window does not affect your editor, browser, or terminal:

```powershell
tip per-window-input enable
```

> [!NOTE]
> `SPI_SETTHREADLOCALINPUTSETTINGS` is a **session-wide user preference**, not a per-thread toggle. Always check `tip per-window-input` first and confirm before changing it.

Install the TIP once into a **user-writable** directory (with `"enabled_by_default": false` in `tip.json`):

```powershell
tip install tip.json build/x64/Debug/my_tip.dll C:\dev\tip-slot\my_tip.dll --elevate
```

`tip install` registers HKLM COM + TSF metadata and grants `ALL APPLICATION PACKAGES` (`S-1-15-2-1`) Read+Execute ACL on `C:\dev\tip-slot\my_tip.dll`.

#### 2. Inner development loop (User privileges only, zero UAC)

Rebuild `build/x64/Debug/my_tip.dll`, then update the deployed DLL without `--elevate`:

```powershell
tip replace --clsid "{11111111-2222-3333-4444-555555555555}" build/x64/Debug/my_tip.dll --json
```

- If an existing process still holds the old DLL, `replace` renames the old file aside (`*.old.<timestamp>`), deploys the new DLL, and re-applies the AppContainer ACL. (Without elevation, reboot-time deletion cannot be scheduled, so stale `*.old.*` files are cleaned up automatically on the next `replace` run once the old processes exit.)
- Launch a **fresh** test window and switch to your dev TIP there (use `tip holders` to check which processes still hold the previous binary).

#### 3. Optional: programmatic activation in a test host

In any Win32 test application, you can activate the installed TIP programmatically inside the test process without enabling it globally in the user's taskbar. Registering a temporary `TF_RP_LOCALPROCESS` profile for the installed CLSID requires no administrator privileges and writes nothing to the registry:

```cpp
#include <windows.h>
#include <msctf.h>
#include <wrl/client.h>

using Microsoft::WRL::ComPtr;

// Must match the CLSID installed via `tip install` (with `enabled_by_default: false`).
constexpr CLSID kTipClsid = {
    0x11111111, 0x2222, 0x3333, {0x44, 0x44, 0x55, 0x55, 0x55, 0x55, 0x55, 0x55}};
constexpr GUID kLocalProfileGuid = {
    0xbbbbbbbb, 0xcccc, 0xdddd, {0xee, 0xee, 0x11, 0x11, 0x22, 0x22, 0x33, 0x33}};
constexpr LANGID kLangId = 0x0411;  // ja-JP

struct LocalDevTipSession {
  ComPtr<ITfThreadMgr> thread_mgr;
  ComPtr<ITfInputProcessorProfileMgr> profile_mgr;
  TfClientId client_id = TF_CLIENTID_NULL;
  bool profile_registered = false;
};

void UninitializeLocalDevTip(LocalDevTipSession* session);

// Call on the STA thread that owns your test window (after COM initialization).
HRESULT InitializeLocalDevTip(LocalDevTipSession* session) {
  // Refuse to switch profiles unless per-window input isolation is enabled
  // (`tip per-window-input enable`), so other desktop windows are unaffected.
  BOOL per_window = FALSE;
  if (!SystemParametersInfoW(SPI_GETTHREADLOCALINPUTSETTINGS, 0, &per_window, 0) ||
      !per_window) {
    return E_ABORT;
  }

  HRESULT hr = CoCreateInstance(CLSID_TF_ThreadMgr, nullptr,
                                CLSCTX_INPROC_SERVER,
                                IID_PPV_ARGS(&session->thread_mgr));
  if (SUCCEEDED(hr)) hr = session->thread_mgr->Activate(&session->client_id);
  if (SUCCEEDED(hr)) {
    hr = CoCreateInstance(CLSID_TF_InputProcessorProfiles, nullptr,
                          CLSCTX_INPROC_SERVER,
                          IID_PPV_ARGS(&session->profile_mgr));
  }

  // Register an ephemeral, process-local enabled profile for the installed CLSID
  // and activate it only inside this process.
  const wchar_t kDesc[] = L"Dev TIP (Local Test)";
  if (SUCCEEDED(hr)) {
    hr = session->profile_mgr->RegisterProfile(
        kTipClsid, kLangId, kLocalProfileGuid, kDesc, ARRAYSIZE(kDesc) - 1,
        nullptr, 0, 0, nullptr, 0, /*bEnabledByDefault=*/TRUE,
        TF_RP_LOCALPROCESS);
    session->profile_registered = SUCCEEDED(hr);
  }
  if (SUCCEEDED(hr)) {
    hr = session->profile_mgr->ActivateProfile(
        TF_PROFILETYPE_INPUTPROCESSOR, kLangId, kTipClsid, kLocalProfileGuid,
        nullptr, TF_IPPMF_FORPROCESS);
  }

  if (FAILED(hr)) UninitializeLocalDevTip(session);
  return hr;
}

void UninitializeLocalDevTip(LocalDevTipSession* session) {
  if (session->profile_registered && session->profile_mgr) {
    session->profile_mgr->DeactivateProfile(TF_PROFILETYPE_INPUTPROCESSOR,
                                            kLangId, kTipClsid,
                                            kLocalProfileGuid, nullptr, 0);
    session->profile_mgr->UnregisterProfile(kTipClsid, kLangId,
                                            kLocalProfileGuid,
                                            TF_URP_LOCALPROCESS);
    session->profile_registered = false;
  }
  session->profile_mgr.Reset();

  if (session->thread_mgr && session->client_id != TF_CLIENTID_NULL) {
    session->thread_mgr->Deactivate();
    session->client_id = TF_CLIENTID_NULL;
  }
  session->thread_mgr.Reset();
}
```

> [!NOTE]
> If the TIP profile registered via `tip install` is already enabled for your user, you can skip `RegisterProfile(..., TF_RP_LOCALPROCESS)` and call `ActivateProfile` directly with the registered profile GUID and `TF_IPPMF_FORPROCESS`.

#### 4. Teardown (Admin once)

Remove the HKLM COM and TSF registrations when done:

```powershell
tip uninstall --clsid "{11111111-2222-3333-4444-555555555555}" --elevate
```

Optionally revert per-window input with `tip per-window-input disable`.

> [!WARNING]
> A machine-registered COM `InprocServer32` pointing to a user-writable directory can be loaded by any process that activates the TIP—including elevated ones. Be mindful of this exposure while the TIP remains registered, run `tip uninstall` when you finish developing, and keep `"enabled_by_default": false` to avoid unintended activation.

### Global Flags & Exit Codes

| Flag | Description |
| :--- | :--- |
| `--json` | Emit machine-readable JSON output |
| `--dry-run` | Plan mutating actions without modifying the system or requiring elevation |
| `--elevate` | Opt in to UAC self-elevation when administrator privileges are required |

| Exit Code | Meaning |
| :--- | :--- |
| `0` | Success |
| `1` | Runtime / Win32 error |
| `2` | Invalid arguments or manifest |
| `3` | Administrator privileges required (re-run elevated or pass `--elevate`) or UAC canceled |

## Agent Skill (`SKILL.md`)

An Agent Skills-compatible guide is included at [`skills/tip/SKILL.md`](skills/tip/SKILL.md) for use with coding agents.

## License

[MIT](LICENSE)
