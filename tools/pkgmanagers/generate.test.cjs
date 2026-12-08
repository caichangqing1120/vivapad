'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { execFileSync } = require('node:child_process');

const { generateManifests, parseSha256Sums } = require('./generate.cjs');
const { syncPackageRepos } = require('./sync-tap.cjs');

test('generateManifests writes Cask, Scoop, Winget, install.sh, and install.ps1', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'vivapad-pkgmgr-'));
  try {
    const version = '1.0.0';
    const sums = [
      `${'1'.repeat(64)}  vivapad-${version}-darwin-arm64.zip`,
      `${'2'.repeat(64)}  vivapad-${version}-darwin-amd64.zip`,
      `${'3'.repeat(64)}  vivapad-${version}-windows-amd64.zip`,
      `${'4'.repeat(64)}  vivapad-${version}-windows-amd64-setup.exe`,
      `${'a'.repeat(64)}  vivapad-${version}-windows-arm64.zip`,
      `${'5'.repeat(64)}  vivapad-${version}-linux-amd64.tar.gz`,
      `${'6'.repeat(64)}  vivapad_${version}_amd64.deb`,
      `${'b'.repeat(64)}  vivapad-${version}-linux-arm64.tar.gz`,
      `${'c'.repeat(64)}  vivapad_${version}_arm64.deb`,
      `${'7'.repeat(64)}  latest.json`,
      `${'8'.repeat(64)}  latest.json.sig`,
    ].join('\n') + '\n';
    fs.writeFileSync(path.join(dir, 'SHA256SUMS'), sums, 'utf8');

    const outputs = generateManifests({
      dir,
      version,
      repo: 'caichangqing1120/vivapad',
    });

    for (const name of ['vivapad.rb', 'vivapad.json', 'vivapad-winget.yaml', 'install.sh', 'install.ps1']) {
      assert.ok(fs.existsSync(path.join(dir, name)), `missing ${name}`);
    }

    assert.match(outputs['vivapad.rb'], /cask "vivapad" do/);
    assert.match(outputs['vivapad.rb'], /depends_on macos: ">= :monterey"/);
    assert.match(outputs['vivapad.rb'], /com\.apple\.quarantine/);
    assert.match(outputs['vivapad.rb'], /target: "vp"/);

    // Ensure Homebrew Cask macOS requirement stays aligned with viva.toml min_system = "12.0".
    const vivaToml = fs.readFileSync(path.resolve(__dirname, '../../viva.toml'), 'utf8');
    assert.match(vivaToml, /min_system\s*=\s*"12\.0"/);

    const scoop = JSON.parse(outputs['vivapad.json']);
    assert.equal(scoop.version, version);
    assert.equal(scoop.architecture['64bit'].hash, '3'.repeat(64));
    assert.equal(scoop.architecture.arm64.hash, 'a'.repeat(64));
    assert.match(scoop.architecture.arm64.url, /windows-arm64\.zip$/);
    assert.match(scoop.autoupdate.architecture.arm64.url, /windows-arm64\.zip$/);
    assert.deepEqual(scoop.bin, [
      ['vivapad.exe', 'vivapad'],
      ['vivapad.exe', 'vp'],
    ]);
    assert.ok(Array.isArray(scoop.post_install) && scoop.post_install.some((line) => line.includes('--register-shell')));
    assert.ok(Array.isArray(scoop.pre_uninstall) && scoop.pre_uninstall.some((line) => line.includes('--unregister-shell')));

    assert.match(outputs['vivapad-winget.yaml'], /InstallerType: nullsoft/);
    assert.match(outputs['vivapad-winget.yaml'], new RegExp('4'.repeat(64)));

    // One-line installers pin SHA-256 digests, remove quarantine / Zone.Identifier,
    // install Linux .desktop entry, and handle Windows process shutdown, Start Menu, and uninstall.ps1.
    assert.match(outputs['install.sh'], /com\.apple\.quarantine/);
    assert.match(outputs['install.sh'], new RegExp('1'.repeat(64)));
    assert.match(outputs['install.sh'], new RegExp('5'.repeat(64)));
    assert.match(outputs['install.sh'], /aarch64\|arm64\)/);
    assert.match(outputs['install.sh'], /linux-arm64\.tar\.gz/);
    assert.match(outputs['install.sh'], new RegExp('b'.repeat(64)));
    assert.match(outputs['install.sh'], /vivapad\.desktop/);
    assert.match(outputs['install.sh'], /\[Desktop Entry\]/);
    if (process.platform !== 'win32') {
      execFileSync('sh', ['-n', path.join(dir, 'install.sh')]);
    }

    assert.match(outputs['install.ps1'], /Unblock-File/);
    assert.match(outputs['install.ps1'], new RegExp('3'.repeat(64)));
    assert.match(outputs['install.ps1'], new RegExp('a'.repeat(64)));
    assert.match(outputs['install.ps1'], /OSArchitecture/);
    assert.match(outputs['install.ps1'], /'ARM64'/);
    assert.match(outputs['install.ps1'], /'AMD64'/);
    assert.match(outputs['install.ps1'], /windows-arm64\.zip/);
    assert.match(outputs['install.ps1'], /windows-amd64\.zip/);
    assert.match(outputs['install.ps1'], /Get-Process -Name 'vivapad'/);
    assert.match(outputs['install.ps1'], /CloseMainWindow/);
    assert.match(outputs['install.ps1'], /Start Menu\\Programs/);
    assert.match(outputs['install.ps1'], /VivaPad\.lnk/);
    assert.match(outputs['install.ps1'], /uninstall\.ps1/);
    assert.match(outputs['install.ps1'], /--register-shell/);
    assert.match(outputs['install.ps1'], /--unregister-shell/);

    // Verify syncPackageRepos pushes Casks/vivapad.rb and bucket/vivapad.json via Contents API.
    const calls = [];
    const mockFetch = async (url, init) => {
      calls.push({ url, method: init.method, body: init.body ? JSON.parse(init.body) : null });
      if (init.method === 'GET') {
        return { status: 200, json: async () => ({ sha: 'oldsha123' }) };
      }
      return { status: 200, json: async () => ({}) };
    };
    const res = await syncPackageRepos({
      dir,
      version,
      token: 'ghs_test_token',
      tapRepo: 'caichangqing1120/homebrew-tap',
      scoopRepo: 'caichangqing1120/scoop-bucket',
      fetchImpl: mockFetch,
    });
    assert.deepEqual(res.synced, [
      'caichangqing1120/homebrew-tap:Casks/vivapad.rb',
      'caichangqing1120/scoop-bucket:bucket/vivapad.json',
    ]);
    assert.equal(calls.length, 4);
    assert.equal(calls[1].body.sha, 'oldsha123');
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test('parseSha256Sums rejects malformed checksum lines', () => {
  assert.throws(() => parseSha256Sums('not-a-valid-sha256  file.zip\n'), /Invalid SHA256SUMS/);
});

test('generateManifests requires linux/arm64 and windows/arm64 digests', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'vivapad-pkgmgr-missing-'));
  try {
    const version = '1.0.0';
    const incomplete = [
      `${'1'.repeat(64)}  vivapad-${version}-darwin-arm64.zip`,
      `${'2'.repeat(64)}  vivapad-${version}-darwin-amd64.zip`,
      `${'3'.repeat(64)}  vivapad-${version}-windows-amd64.zip`,
      `${'4'.repeat(64)}  vivapad-${version}-windows-amd64-setup.exe`,
      `${'5'.repeat(64)}  vivapad-${version}-linux-amd64.tar.gz`,
      `${'6'.repeat(64)}  vivapad_${version}_amd64.deb`,
    ].join('\n') + '\n';
    fs.writeFileSync(path.join(dir, 'SHA256SUMS'), incomplete, 'utf8');
    assert.throws(
      () => generateManifests({ dir, version, repo: 'caichangqing1120/vivapad' }),
      /windows-arm64\.zip/
    );
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});
