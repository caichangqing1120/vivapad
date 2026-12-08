'use strict';

const fs = require('node:fs');
const path = require('node:path');

function parseSha256Sums(content) {
  const sums = new Map();
  for (const rawLine of String(content).split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line) continue;
    const match = /^([0-9a-fA-F]{64})\s+\*?([^\s/\\]+)$/.exec(line);
    if (!match) {
      throw new Error(`Invalid SHA256SUMS entry: ${line}`);
    }
    sums.set(match[2], match[1].toLowerCase());
  }
  return sums;
}

function requireDigest(sums, assetName) {
  const digest = sums.get(assetName);
  if (!digest) {
    throw new Error(`Missing SHA-256 digest for release asset: ${assetName}`);
  }
  return digest;
}

function generateHomebrewCask({ version, repo, darwinArm64Sha, darwinAmd64Sha }) {
  return `cask "vivapad" do
  version "${version}"

  on_arm do
    sha256 "${darwinArm64Sha}"
    url "https://github.com/${repo}/releases/download/v#{version}/vivapad-#{version}-darwin-arm64.zip"
  end
  on_intel do
    sha256 "${darwinAmd64Sha}"
    url "https://github.com/${repo}/releases/download/v#{version}/vivapad-#{version}-darwin-amd64.zip"
  end

  name "VivaPad"
  desc "Fast, lightweight cross-platform native text and log editor"
  homepage "https://github.com/${repo}"

  depends_on macos: ">= :monterey"

  app "VivaPad.app"
  binary "#{appdir}/VivaPad.app/Contents/MacOS/vivapad", target: "vp"

  postflight do
    system_command "/usr/bin/xattr",
                   args: ["-dr", "com.apple.quarantine", "#{appdir}/VivaPad.app"],
                   sudo: false
  end

  zap trash: [
    "~/Library/Application Support/VivaPad",
    "~/Library/Preferences/dev.vivapad.app.plist",
  ]
end
`;
}

function generateScoopManifest({ version, repo, windowsZipSha, windowsArm64ZipSha }) {
  const architecture = {
    '64bit': {
      url: `https://github.com/${repo}/releases/download/v${version}/vivapad-${version}-windows-amd64.zip`,
      hash: windowsZipSha,
    },
  };
  const autoupdateArch = {
    '64bit': {
      url: `https://github.com/${repo}/releases/download/v$version/vivapad-$version-windows-amd64.zip`,
    },
  };
  if (windowsArm64ZipSha) {
    architecture.arm64 = {
      url: `https://github.com/${repo}/releases/download/v${version}/vivapad-${version}-windows-arm64.zip`,
      hash: windowsArm64ZipSha,
    };
    autoupdateArch.arm64 = {
      url: `https://github.com/${repo}/releases/download/v$version/vivapad-$version-windows-arm64.zip`,
    };
  }
  const manifest = {
    version,
    description: 'Fast, lightweight cross-platform native text and log editor',
    homepage: `https://github.com/${repo}`,
    license: 'Apache-2.0',
    architecture,
    bin: [
      ['vivapad.exe', 'vivapad'],
      ['vivapad.exe', 'vp'],
    ],
    shortcuts: [['vivapad.exe', 'VivaPad']],
    post_install: [
      'Write-Host "Tip: Run \'vivapad --register-shell\' to enable the Windows Explorer \'Edit with VivaPad\' context menu." -ForegroundColor Cyan',
    ],
    pre_uninstall: [
      'if ($cmd -ne \'update\' -and (Test-Path "$dir\\vivapad.exe")) { & "$dir\\vivapad.exe" --unregister-shell }',
    ],
    checkver: 'github',
    autoupdate: {
      architecture: autoupdateArch,
    },
  };
  return JSON.stringify(manifest, null, 2) + '\n';
}

function generateWingetManifest({ version, repo, windowsSetupSha }) {
  const publisher = repo.split('/')[0] || 'VivaPad';
  return `# yaml-language-server: $schema=https://aka.ms/winget-manifest.singleton.1.6.0.schema.json
PackageIdentifier: ${publisher}.VivaPad
PackageVersion: ${version}
PackageLocale: en-US
Publisher: ${publisher}
PackageName: VivaPad
PackageUrl: https://github.com/${repo}
License: Apache-2.0
ShortDescription: Fast, lightweight cross-platform native text and log editor
Commands:
  - vivapad
  - vp
Installers:
  - Architecture: x64
    InstallerType: nullsoft
    InstallerUrl: https://github.com/${repo}/releases/download/v${version}/vivapad-${version}-windows-amd64-setup.exe
    InstallerSha256: ${windowsSetupSha.toUpperCase()}
ManifestType: singleton
ManifestVersion: 1.6.0
`;
}

function generateInstallSh({ version, repo, darwinArm64Sha, darwinAmd64Sha, linuxTarSha, linuxArm64TarSha }) {
  return `#!/bin/sh
# VivaPad v${version} one-line certificate-free installer (macOS & Linux)
set -eu

VERSION="${version}"
REPO="${repo}"
BASE_URL="https://github.com/\${REPO}/releases/download/v\${VERSION}"

OS="$(uname -s)"
ARCH="$(uname -m)"

verify_sha256() {
  file="$1"
  expected="$2"
  if command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "$file" | awk '{print $1}')"
  elif command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "$file" | awk '{print $1}')"
  else
    echo "Error: neither shasum nor sha256sum is installed." >&2
    exit 1
  fi
  if [ "$actual" != "$expected" ]; then
    echo "Error: SHA-256 mismatch for $file (expected $expected, got $actual)" >&2
    exit 1
  fi
}

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

case "$OS" in
  Darwin)
    case "$ARCH" in
      arm64|aarch64)
        ASSET="vivapad-\${VERSION}-darwin-arm64.zip"
        EXPECTED_SHA="${darwinArm64Sha}"
        ;;
      x86_64|amd64)
        ASSET="vivapad-\${VERSION}-darwin-amd64.zip"
        EXPECTED_SHA="${darwinAmd64Sha}"
        ;;
      *)
        echo "Unsupported macOS architecture: $ARCH" >&2
        exit 1
        ;;
    esac
    echo "Downloading VivaPad v\${VERSION} for macOS (\${ARCH})..."
    curl -fsSL "\${BASE_URL}/\${ASSET}" -o "\${TMP_DIR}/\${ASSET}"
    verify_sha256 "\${TMP_DIR}/\${ASSET}" "$EXPECTED_SHA"
    ditto -x -k "\${TMP_DIR}/\${ASSET}" "\${TMP_DIR}/extracted"
    DEST_DIR="/Applications"
    if [ ! -w "/Applications" ]; then
      DEST_DIR="\${HOME}/Applications"
      mkdir -p "$DEST_DIR"
    fi
    rm -rf "\${DEST_DIR}/VivaPad.app"
    mv "\${TMP_DIR}/extracted/VivaPad.app" "\${DEST_DIR}/VivaPad.app"
    /usr/bin/xattr -dr com.apple.quarantine "\${DEST_DIR}/VivaPad.app" 2>/dev/null || true
    BIN_DIR="\${HOME}/.local/bin"
    mkdir -p "$BIN_DIR"
    ln -sf "\${DEST_DIR}/VivaPad.app/Contents/MacOS/vivapad" "\${BIN_DIR}/vp"
    ln -sf "\${DEST_DIR}/VivaPad.app/Contents/MacOS/vivapad" "\${BIN_DIR}/vivapad"
    echo "Installed VivaPad.app to \${DEST_DIR}/VivaPad.app and linked 'vp' in \${BIN_DIR}."
    ;;
  Linux)
    case "$ARCH" in
      x86_64|amd64)
        ASSET="vivapad-\${VERSION}-linux-amd64.tar.gz"
        EXPECTED_SHA="${linuxTarSha}"
        ;;
      aarch64|arm64)
        ASSET="vivapad-\${VERSION}-linux-arm64.tar.gz"
        EXPECTED_SHA="${linuxArm64TarSha}"
        ;;
      *)
        echo "Unsupported Linux architecture: $ARCH" >&2
        exit 1
        ;;
    esac
    echo "Downloading VivaPad v\${VERSION} for Linux (\${ARCH})..."
    curl -fsSL "\${BASE_URL}/\${ASSET}" -o "\${TMP_DIR}/\${ASSET}"
    verify_sha256 "\${TMP_DIR}/\${ASSET}" "$EXPECTED_SHA"
    mkdir -p "\${TMP_DIR}/extracted"
    tar -xzf "\${TMP_DIR}/\${ASSET}" -C "\${TMP_DIR}/extracted"
    BIN_PATH="$(find "\${TMP_DIR}/extracted" -type f -name vivapad | head -n 1)"
    if [ -z "$BIN_PATH" ]; then
      echo "Error: vivapad executable not found in archive" >&2
      exit 1
    fi
    BIN_DIR="\${HOME}/.local/bin"
    mkdir -p "$BIN_DIR"
    install -m 0755 "$BIN_PATH" "\${BIN_DIR}/vivapad"
    ln -sf "\${BIN_DIR}/vivapad" "\${BIN_DIR}/vp"
    APPS_DIR="\${XDG_DATA_HOME:-\${HOME}/.local/share}/applications"
    mkdir -p "$APPS_DIR"
    ICON_NAME="accessories-text-editor"
    ICON_SRC="$(find "\${TMP_DIR}/extracted" -type f \\( -name 'vivapad.png' -o -name 'vivapad-icon.png' \\) | head -n 1 || true)"
    if [ -n "$ICON_SRC" ]; then
      ICON_DIR="\${XDG_DATA_HOME:-\${HOME}/.local/share}/icons/hicolor/256x256/apps"
      mkdir -p "$ICON_DIR"
      install -m 0644 "$ICON_SRC" "\${ICON_DIR}/vivapad.png"
      ICON_NAME="vivapad"
    fi
    cat > "\${APPS_DIR}/vivapad.desktop" <<EOF
[Desktop Entry]
Type=Application
Name=VivaPad
GenericName=Text Editor
Comment=Fast, lightweight cross-platform native text and log editor
Exec="\${BIN_DIR}/vivapad" %F
Icon=\${ICON_NAME}
Terminal=false
Categories=Utility;TextEditor;Development;
MimeType=text/plain;text/markdown;application/json;application/xml;text/csv;
StartupWMClass=VivaPad
EOF
    if command -v update-desktop-database >/dev/null 2>&1; then
      update-desktop-database "$APPS_DIR" 2>/dev/null || true
    fi
    echo "Installed VivaPad v\${VERSION} to \${BIN_DIR}/vivapad (alias: vp) and desktop entry \${APPS_DIR}/vivapad.desktop."
    ;;
  *)
    echo "Unsupported OS: $OS (use install.ps1 on Windows)" >&2
    exit 1
    ;;
esac
`;
}

function generateInstallPs1({ version, repo, windowsZipSha, windowsArm64ZipSha }) {
  return `# VivaPad v${version} one-line certificate-free installer for Windows (PowerShell)
$ErrorActionPreference = 'Stop'

$Version = '${version}'
$Repo = '${repo}'
$Arch = ''
try {
  $Arch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
} catch {}
if (-not $Arch) {
  $Arch = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
}
switch ($Arch.ToUpperInvariant()) {
  'ARM64' {
    $Asset = "vivapad-$Version-windows-arm64.zip"
    $ExpectedSha = '${windowsArm64ZipSha}'
  }
  { $_ -in @('X64', 'AMD64') } {
    $Asset = "vivapad-$Version-windows-amd64.zip"
    $ExpectedSha = '${windowsZipSha}'
  }
  default {
    throw "Unsupported Windows architecture: $Arch"
  }
}
$Url = "https://github.com/$Repo/releases/download/v$Version/$Asset"

$TempDir = Join-Path ([System.IO.Path]::GetTempPath()) ("vivapad-install-" + [System.Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $TempDir -Force | Out-Null

try {
  $ZipPath = Join-Path $TempDir $Asset
  Write-Host "Downloading VivaPad v$Version..."
  Invoke-WebRequest -Uri $Url -OutFile $ZipPath -UseBasicParsing

  $ActualSha = (Get-FileHash -Path $ZipPath -Algorithm SHA256).Hash.ToLowerInvariant()
  if ($ActualSha -ne $ExpectedSha) {
    throw "SHA-256 mismatch for $Asset (expected $ExpectedSha, got $ActualSha)"
  }

  $InstallDir = Join-Path $env:LOCALAPPDATA 'Programs\\VivaPad'
  $Running = @(Get-Process -Name 'vivapad' -ErrorAction SilentlyContinue)
  if ($Running.Count -gt 0) {
    Write-Host "VivaPad is currently running ($($Running.Count) process(es)); requesting graceful shutdown..."
    foreach ($Proc in $Running) {
      try {
        if ($Proc.MainWindowHandle -ne 0) {
          $null = $Proc.CloseMainWindow()
        }
      } catch {}
    }
    $Deadline = (Get-Date).AddSeconds(5)
    while ((Get-Date) -lt $Deadline) {
      if (@(Get-Process -Name 'vivapad' -ErrorAction SilentlyContinue).Count -eq 0) { break }
      Start-Sleep -Milliseconds 250
    }
    $Remaining = @(Get-Process -Name 'vivapad' -ErrorAction SilentlyContinue)
    if ($Remaining.Count -gt 0) {
      Write-Host "Stopping remaining VivaPad process(es)..."
      $Remaining | Stop-Process -Force -ErrorAction SilentlyContinue
      Start-Sleep -Milliseconds 300
    }
  }

  if (Test-Path $InstallDir) {
    Remove-Item -Path $InstallDir -Recurse -Force
  }
  New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
  Expand-Archive -Path $ZipPath -DestinationPath $InstallDir -Force

  Get-ChildItem -Path $InstallDir -Recurse -File | ForEach-Object {
    Unblock-File -Path $_.FullName -ErrorAction SilentlyContinue
  }

  $ExePath = Join-Path $InstallDir 'vivapad.exe'
  $VpShim = Join-Path $InstallDir 'vp.cmd'
  Set-Content -Path $VpShim -Value ("@echo off` + "`r`n" + `" + '"%~dp0vivapad.exe" %*' + "` + "`r`n" + `") -Encoding ASCII

  $StartMenuDir = Join-Path $env:APPDATA 'Microsoft\\Windows\\Start Menu\\Programs'
  $StartMenuShortcut = Join-Path $StartMenuDir 'VivaPad.lnk'
  try {
    New-Item -ItemType Directory -Path $StartMenuDir -Force | Out-Null
    $WshShell = New-Object -ComObject WScript.Shell
    $Shortcut = $WshShell.CreateShortcut($StartMenuShortcut)
    $Shortcut.TargetPath = $ExePath
    $Shortcut.WorkingDirectory = $InstallDir
    $Shortcut.IconLocation = "$ExePath,0"
    $Shortcut.Description = 'VivaPad - Fast, lightweight cross-platform native text and log editor'
    $Shortcut.Save()
  } catch {
    Write-Warning "Could not create Start Menu shortcut: $_"
  }

  try {
    if (Test-Path $ExePath) {
      & $ExePath --register-shell
    }
  } catch {
    Write-Warning "Could not register Explorer shell integration: $_"
  }

  $UninstallScript = Join-Path $InstallDir 'uninstall.ps1'
  $UninstallContent = @'
# VivaPad uninstaller for Windows (PowerShell)
$ErrorActionPreference = 'Stop'

$InstallDir = Join-Path $env:LOCALAPPDATA 'Programs\\VivaPad'
$ExePath = Join-Path $InstallDir 'vivapad.exe'
$StartMenuShortcut = Join-Path $env:APPDATA 'Microsoft\\Windows\\Start Menu\\Programs\\VivaPad.lnk'

$Running = @(Get-Process -Name 'vivapad' -ErrorAction SilentlyContinue)
if ($Running.Count -gt 0) {
  Write-Host "Stopping running VivaPad process(es)..."
  foreach ($Proc in $Running) {
    try {
      if ($Proc.MainWindowHandle -ne 0) {
        $null = $Proc.CloseMainWindow()
      }
    } catch {}
  }
  $Deadline = (Get-Date).AddSeconds(5)
  while ((Get-Date) -lt $Deadline) {
    if (@(Get-Process -Name 'vivapad' -ErrorAction SilentlyContinue).Count -eq 0) { break }
    Start-Sleep -Milliseconds 250
  }
  $Remaining = @(Get-Process -Name 'vivapad' -ErrorAction SilentlyContinue)
  if ($Remaining.Count -gt 0) {
    $Remaining | Stop-Process -Force -ErrorAction SilentlyContinue
    Start-Sleep -Milliseconds 300
  }
}

if (Test-Path $ExePath) {
  try {
    & $ExePath --unregister-shell
  } catch {
    Write-Warning "Could not unregister Explorer shell integration: $_"
  }
}

if (Test-Path $StartMenuShortcut) {
  Remove-Item -Path $StartMenuShortcut -Force -ErrorAction SilentlyContinue
}

$UserPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if ($UserPath) {
  $Parts = @($UserPath -split ';' | Where-Object { $_ -ne '' -and $_ -ne $InstallDir })
  [Environment]::SetEnvironmentVariable('Path', ($Parts -join ';'), 'User')
}

if ((Get-Location).Path -like "$InstallDir*") {
  Set-Location ([System.IO.Path]::GetTempPath())
}

if (Test-Path $InstallDir) {
  Remove-Item -Path $InstallDir -Recurse -Force
}

Write-Host "Uninstalled VivaPad from $InstallDir."
'@
  Set-Content -Path $UninstallScript -Value $UninstallContent -Encoding UTF8

  $UserPath = [Environment]::GetEnvironmentVariable('Path', 'User')
  $Parts = @()
  if ($UserPath) { $Parts = $UserPath -split ';' | Where-Object { $_ -ne '' } }
  if ($Parts -notcontains $InstallDir) {
    $NewPath = (($Parts + $InstallDir) -join ';')
    [Environment]::SetEnvironmentVariable('Path', $NewPath, 'User')
    $env:Path = "$env:Path;$InstallDir"
  }

  Write-Host "Installed VivaPad v$Version to $InstallDir ('vivapad' and 'vp' are ready; run '$UninstallScript' to uninstall)."
} finally {
  Remove-Item -Path $TempDir -Recurse -Force -ErrorAction SilentlyContinue
}
`;
}

function generateManifests({ dir, version, repo }) {
  if (!/^[0-9]+\.[0-9]+\.[0-9]+$/.test(version)) {
    throw new Error(`Expected stable semver X.Y.Z, got: ${version}`);
  }
  if (!/^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(repo)) {
    throw new Error(`Expected owner/repo slug, got: ${repo}`);
  }
  const sumsPath = path.join(dir, 'SHA256SUMS');
  const sums = parseSha256Sums(fs.readFileSync(sumsPath, 'utf8'));

  const darwinArm64Sha = requireDigest(sums, `vivapad-${version}-darwin-arm64.zip`);
  const darwinAmd64Sha = requireDigest(sums, `vivapad-${version}-darwin-amd64.zip`);
  const windowsZipSha = requireDigest(sums, `vivapad-${version}-windows-amd64.zip`);
  const windowsSetupSha = requireDigest(sums, `vivapad-${version}-windows-amd64-setup.exe`);
  const windowsArm64ZipSha = requireDigest(sums, `vivapad-${version}-windows-arm64.zip`);
  const linuxTarSha = requireDigest(sums, `vivapad-${version}-linux-amd64.tar.gz`);
  requireDigest(sums, `vivapad_${version}_amd64.deb`);
  const linuxArm64TarSha = requireDigest(sums, `vivapad-${version}-linux-arm64.tar.gz`);
  requireDigest(sums, `vivapad_${version}_arm64.deb`);

  const outputs = {
    'vivapad.rb': generateHomebrewCask({ version, repo, darwinArm64Sha, darwinAmd64Sha }),
    'vivapad.json': generateScoopManifest({ version, repo, windowsZipSha, windowsArm64ZipSha }),
    'vivapad-winget.yaml': generateWingetManifest({ version, repo, windowsSetupSha }),
    'install.sh': generateInstallSh({ version, repo, darwinArm64Sha, darwinAmd64Sha, linuxTarSha, linuxArm64TarSha }),
    'install.ps1': generateInstallPs1({ version, repo, windowsZipSha, windowsArm64ZipSha }),
  };

  for (const [filename, content] of Object.entries(outputs)) {
    const outPath = path.join(dir, filename);
    fs.writeFileSync(outPath, content, 'utf8');
    if (filename === 'install.sh') {
      fs.chmodSync(outPath, 0o755);
    }
  }
  return outputs;
}

function parseCliArgs(argv) {
  const opts = { dir: '', version: '', repo: '' };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === '--dir') opts.dir = argv[++i] || '';
    else if (arg === '--version') opts.version = (argv[++i] || '').replace(/^v/, '');
    else if (arg === '--repo') opts.repo = argv[++i] || '';
    else throw new Error(`Unknown argument: ${arg}`);
  }
  if (!opts.dir || !opts.version || !opts.repo) {
    throw new Error('Usage: node tools/pkgmanagers/generate.cjs --dir <releaseDir> --version <X.Y.Z> --repo <owner/repo>');
  }
  return opts;
}

if (require.main === module) {
  try {
    const opts = parseCliArgs(process.argv.slice(2));
    generateManifests(opts);
  } catch (err) {
    console.error(err.message);
    process.exitCode = 1;
  }
}

module.exports = {
  parseSha256Sums,
  generateHomebrewCask,
  generateScoopManifest,
  generateWingetManifest,
  generateInstallSh,
  generateInstallPs1,
  generateManifests,
};
