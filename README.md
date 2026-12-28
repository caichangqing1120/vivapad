<div align="center">

<img src="assets/vivapad-icon.png" width="96" height="96" alt="VivaPad Logo" />

# VivaPad

**The fastest way to open any text.**  
From a quick scratch note to a 10 GB production log — native on macOS, Windows, and Linux. Zero wait, zero data loss, zero telemetry.

English | [简体中文](README.zh-CN.md)

[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Platform](https://img.shields.io/badge/Platform-macOS%20%7C%20Windows%20%7C%20Linux-lightgrey)](#installation)
[![Zero Telemetry](https://img.shields.io/badge/Privacy-Zero%20Telemetry-brightgreen)](#what-it-is-built-for)

</div>

---

## Preview

<p align="center">
  <img src="assets/media/preview-light.png" width="92%" alt="VivaPad Main Window" />
</p>

<details>
<summary><b>Command Palette & Preferences</b></summary>
<p align="center">
  <img src="assets/media/preview-palette.png" width="48%" alt="VivaPad Command Palette" />
  <img src="assets/media/preview-settings.png" width="48%" alt="VivaPad Preferences" />
</p>
</details>

## Who It Is For / Non-Goals

| Great fit for VivaPad | Better served by VS Code / Zed / IDEs |
| :--- | :--- |
| Paste JSON, SQL, JWT, or stack traces and format/inspect instantly | LSP go-to-definition, step debugging, project refactoring |
| Open multi-hundred-MB to multi-GB logs, CSV, NDJSON, `.gz`/`.zip`/`.tar.gz` instantly | Integrated terminal and multiplayer editing |
| Merge multiple pod/service logs into a single timestamped timeline | — |
| Edit GB18030, UTF-16, and mixed line-ending files losslessly | — |

## What It Is Built For

### 1. Instant Scratchpad (Zero Friction, Zero Loss)
- **Crash-guarded drafts**: Unsaved drafts auto-title and snapshot in ≤ 1 s; optional scratch-space archive keeps active drafts quiet without interrupting work, while top-level panic protection synchronously flushes recovery data and presents a one-click restore & sanitized report banner on relaunch.
- **Three-layer storage with safe multi-window state**: Settings, local state, and runtime/session data are isolated into separate directories. Cross-process locks and merge-on-write transactions keep multiple windows from overwriting each other.
- **Quick Notes** — Open **File → Quick Notes**, type a name and choose Create note, or select an existing note. Each tab saves to a local plain-text file after a short pause. With a note active, reopen Quick Notes and choose **Hide Window to Tray** to keep the window running. Click the tray icon to return. This requires a desktop with a system tray or menu bar.
- **Global hotkeys you can choose**: Configure the scratchpad hotkey from Preferences while keeping the platform-native macOS, Windows, and Linux implementations.
- **Smart Paste & Scratch Diff**: Pasting JSON, escaped log JSON, XML, Base64, JWT, or URL-encoded text offers a non-blocking one-click format/decode action with single-step undo; launch **New Scratch Diff** from the empty state or command palette for instant dual-pane editable comparison (up to 64 MiB with unified hunk copy & atomic apply-all).
- **3-OS Global Hotkey, Tab Tear-Off & Clipboard Ring**: Summon a scratchpad anytime on macOS (Carbon), Windows (`RegisterHotKey`), and Linux (pure-Go X11); drag any tab outside the window or choose **Move Tab to New Window** for lossless handoff (preserving unsaved edits, encoding, BOM, and line endings); `Primary + Shift + V` keeps clipboard history strictly in RAM.

### 2. Giant Text & Log Workbench
- **Native chrome & one consistent editor at every file size**: Cross-platform custom titlebar (merged macOS tab bar + Windows/Linux 2-layer studio header with instant Compact Tabs / Minimal Menu switching), smooth discrete-wheel damping, font ligatures toggle, non-blocking async incremental highlighting for 16–64 MiB files, viewport soft-wrap for > 64 MiB files, line-oriented PCRE regex, and a transparent status-bar mode indicator.
- **Search all open documents**  Choose **Find in All Open** in the Find bar to include unsaved edits. Results are grouped by file with up to 4,096 matches per page. F4 and Shift+F4 move across pages. Filtering, copying, and exporting apply to the current page.
- **Streaming multi-core search & Search Results 2.0**: Chunked parallel search across giant open `> 64 MiB` tabs and up to `2 GiB` disk files (`.gitignore`-aware); results panel features collapsible file-grouped tree mode, inline match-span highlights, live secondary filtering, and 1-click copy lines/paths.
- **Log Mode 2.0 & Archive Explorer**: Auto-detects logback/nginx/syslog/k8s JSON; a dedicated **log timeline** entry exposes density and time-range extraction; large `.log` files get a smart floating bar; **Archive Explorer** handles multi-entry `.zip` / `.tar.gz` diagnostic bundles; **multi-file timestamp merge** (`vp --merge a.log b.log.gz`) keeps multi-line stack traces attached.
- **Log Filter handoff**: Filter rules can pass results into the Text Pipeline or NDJSON views, with shareable JSON rule sets and a single workflow for filtering, transforming, and inspecting logs.
- **Live Text Pipeline (`Primary + \`)**: Pure-Go `grep | jq | cut | extract | replace | sort | uniq -c | unescape | pretty` with instant preview and single-step undo writeback. Log Filter can hand off directly to Pipeline or NDJSON.
- **Scrollable JSON Diff**: Compare large JSON documents in an independently scrollable diff view with readable semantic changes and bounded rendering.
- **Streaming Virtual Structured Data**: `O(viewport)` virtual CSV/TSV & **NDJSON table view** for `16–64 MiB` and `> 64 MiB` files with draggable column resize (East-Asian CJK display-width aware), **Freeze 1st Column**, right-side **Record Inspector** drawer (nested JSON pretty-print & field copy), HyperLogLog column statistics, and a **streaming JSON tree outline** with JSONPath & subtree copy.
- **Live stdin follow**: `kubectl logs -f <pod> | vp -` streams live chunks straight into an auto-following read-only tab.

### 3. Smooth Migration & Sharing
- **Streamlined 7 top-level menus**: `File / Edit / Selection / Search / View / Tools / Help` plus an MRU/high-frequency Command Palette.
- **4 keymap presets & VS Code theme import**: Switch between Notepad++, VS Code, Sublime Text, and JetBrains keymaps; import VS Code `.json` themes.
- **Single-file Share Packs**: Export/import themes, log filter rule sets, and snippets as one JSON file for easy sharing.
- **Pure-Go Language Packs & Extensions**: Load Chroma `.xml` lexers and NDJSON out-of-process extensions (commands, menus, decorations, panels).
- **Serverless config sync**: Point the settings directory to iCloud, OneDrive, or any Git folder while local window state and runtime data remain isolated.
- **Opt-in local smart redaction**: Detect and mask common secrets locally when enabled in Preferences. It is disabled by default and never sends content to a service.
- **Public extension contract**: Read `EXTENSIONS.md` for the supported out-of-process extension manifest, permissions, commands, menus, decorations, and panels.

## Installation

One-line installers default to GitHub Releases and automatically fall back to the [CNB mirror](https://cnb.cool/caichangqing1120/vivapad/-/releases) (and vice versa when `VIVAPAD_DOWNLOAD_SOURCE=cnb`), verifying the same pinned SHA-256 digest. You can also switch the in-app update download source (`GitHub` / `CNB`) under **Preferences → About & Updates**.

```sh
# macOS / Linux — x64 & ARM64 (verifies SHA-256 and installs `vp`)
curl -fsSL https://github.com/caichangqing1120/vivapad/releases/latest/download/install.sh | sh

# Mainland China mirror (CNB primary, automatic GitHub fallback)
curl -fsSL https://cnb.cool/caichangqing1120/vivapad/-/releases/latest/download/install.sh | VIVAPAD_DOWNLOAD_SOURCE=cnb sh

# macOS (Homebrew Cask)
mkdir -p "$(brew --repository)/Library/Taps/caichangqing1120/homebrew-local/Casks" && \
  curl -fsSL https://github.com/caichangqing1120/vivapad/releases/latest/download/vivapad.rb \
    -o "$(brew --repository)/Library/Taps/caichangqing1120/homebrew-local/Casks/vivapad.rb" && \
  brew install --cask caichangqing1120/local/vivapad
```

```powershell
# Windows — x64 & ARM64 (PowerShell / Scoop)
irm https://github.com/caichangqing1120/vivapad/releases/latest/download/install.ps1 | iex
scoop install https://github.com/caichangqing1120/vivapad/releases/latest/download/vivapad.json

# Mainland China mirror (PowerShell: CNB primary, automatic GitHub fallback)
$env:VIVAPAD_DOWNLOAD_SOURCE='cnb'; irm https://cnb.cool/caichangqing1120/vivapad/-/releases/latest/download/install.ps1 | iex
```

<details>
<summary><b>First launch on unsigned builds</b></summary>

- **macOS**: Prefer `install.sh` or Homebrew above (clears quarantine automatically). For manual `.zip` installs:
  ```sh
  xattr -dr com.apple.quarantine /Applications/VivaPad.app
  open /Applications/VivaPad.app
  ```
- **Windows**: On SmartScreen, click **More info** → **Run anyway**.

</details>

## CLI (`vp`)

```sh
vp main.go:42:10                # open and jump to line 42, column 10
vp --wait main.go              # return when the opened tab closes
vp .                           # open the current directory in the running instance
vp --new-file notes.txt        # create a new file
vp --diff old.json new.json
vp --merge pod-a.log pod-b.gz
kubectl logs -f api-pod | vp -
vp --json payload.json
vp --register-shell            # Windows: register Explorer context menu (--unregister-shell to remove)
```

## Build & Performance Gate

```sh
go run ./cmd/vivapad
go test ./... -count=1
go run ./tools/perfbench -quick -markdown
```

## Community

[![LINUX DO Community](assets/badge-linuxdo.svg)](https://linux.do/)

We recognize and support the [LINUX DO community](https://linux.do/). Thank you for providing a place to share and discuss open-source projects.

## License

[Apache License 2.0](LICENSE)
