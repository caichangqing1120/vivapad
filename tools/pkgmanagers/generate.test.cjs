'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');
const { execFileSync, spawn, spawnSync } = require('node:child_process');

const { generateManifests, parseCliArgs, parseSha256Sums } = require('./generate.cjs');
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
    assert.match(outputs['install.sh'], /MimeType=[^\n]*text\/x-log/);
    assert.match(outputs['install.sh'], /MimeType=[^\n]*application\/json/);
    assert.match(outputs['install.sh'], /Actions=new-window;new-empty-window;/);
    assert.match(outputs['install.sh'], /\[Desktop Action new-window\]/);
    assert.match(outputs['install.sh'], /\[Desktop Action new-empty-window\]/);
    assert.match(outputs['install.sh'], /--new-window %F/);
    assert.match(outputs['install.sh'], /--new-window\nIcon=/);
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

test('parseCliArgs and generateManifests support --cnb-repo and dual-source GitHub/CNB URLs in install.sh and install.ps1', () => {
  const defaultArgs = parseCliArgs(['--dir', '/tmp/rel', '--version', 'v1.1.4', '--repo', 'caichangqing1120/vivapad']);
  assert.equal(defaultArgs.version, '1.1.4');
  assert.equal(defaultArgs.repo, 'caichangqing1120/vivapad');
  assert.equal(defaultArgs.cnbRepo, 'caichangqing1120/vivapad');

  const customArgs = parseCliArgs([
    '--dir',
    '/tmp/rel',
    '--version',
    '1.1.4',
    '--repo',
    'caichangqing1120/vivapad',
    '--cnb-repo',
    'mirror-org/vivapad',
  ]);
  assert.equal(customArgs.cnbRepo, 'mirror-org/vivapad');

  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'vivapad-pkgmgr-cnb-'));
  try {
    const version = '1.1.4';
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
    ].join('\n') + '\n';
    fs.writeFileSync(path.join(dir, 'SHA256SUMS'), sums, 'utf8');

    const outputs = generateManifests({
      dir,
      version,
      repo: 'caichangqing1120/vivapad',
      cnbRepo: 'mirror-org/vivapad',
    });

    assert.match(outputs['install.sh'], /CNB_REPO="mirror-org\/vivapad"/);
    assert.match(outputs['install.sh'], /https:\/\/github\.com\/\$\{REPO\}\/releases\/download\/v\$\{VERSION\}/);
    assert.match(outputs['install.sh'], /GITHUB_BASE_URL="\$\{GITHUB_BASE_URL%\/\}"/);
    assert.match(outputs['install.sh'], /https:\/\/cnb\.cool\/\$\{CNB_REPO\}\/-\/releases\/download\/v\$\{VERSION\}/);
    assert.match(outputs['install.sh'], /CNB_BASE_URL="\$\{CNB_BASE_URL%\/\}"/);
    assert.match(outputs['install.sh'], /VIVAPAD_DOWNLOAD_SOURCE:-github/);
    assert.match(outputs['install.sh'], /tr -d '\[:space:\]'/);
    assert.match(outputs['install.sh'], /--connect-timeout 15 --speed-limit 1024 --speed-time 20/);
    assert.match(outputs['install.sh'], /Tip: Add \$BIN_DIR to your PATH: export PATH=\\"\$BIN_DIR:\\\$PATH\\"/);
    assert.match(outputs['install.sh'], /Falling back to \$\{FALLBACK_NAME\} mirror/);
    assert.match(outputs['install.sh'], /failed to download and verify \$\{asset\} from both/);

    assert.match(outputs['install.ps1'], /\$ProgressPreference = 'SilentlyContinue'/);
    assert.match(
      outputs['install.ps1'],
      /\[Net\.ServicePointManager\]::SecurityProtocol = \[Net\.ServicePointManager\]::SecurityProtocol -bor \[Net\.SecurityProtocolType\]::Tls12/,
    );
    assert.match(outputs['install.ps1'], /Invoke-WebRequest -Uri \$SourceUrl -OutFile \$ZipPath -UseBasicParsing -TimeoutSec 120/);
    assert.match(outputs['install.ps1'], /\$CnbRepo = 'mirror-org\/vivapad'/);
    assert.match(outputs['install.ps1'], /https:\/\/github\.com\/\$Repo\/releases\/download\/v\$Version/);
    assert.match(outputs['install.ps1'], /https:\/\/cnb\.cool\/\$CnbRepo\/-\/releases\/download\/v\$Version/);
    assert.match(outputs['install.ps1'], /\$env:VIVAPAD_DOWNLOAD_SOURCE/);
    assert.match(outputs['install.ps1'], /\$DownloadSource -eq 'cnb'/);
    assert.match(outputs['install.ps1'], /Name = 'CNB'; Url = "\$CnbBaseUrl\/\$Asset"/);
    assert.match(outputs['install.ps1'], /Name = 'GitHub'; Url = "\$GitHubBaseUrl\/\$Asset"/);
    assert.match(outputs['install.ps1'], /Falling back to \$SourceName mirror/);
    assert.match(outputs['install.ps1'], /Failed to download and verify \$Asset from both primary and fallback sources/);

    const pwshCheck = spawnSync('pwsh', ['-NoProfile', '-Command',
      `$tokens = $null; $errors = $null; [void][System.Management.Automation.Language.Parser]::ParseFile('${path.join(dir, 'install.ps1').replace(/'/g, "''")}', [ref]$tokens, [ref]$errors); if ($errors) { throw ($errors -join '; ') }`
    ], { encoding: 'utf8' });
    if (!pwshCheck.error) {
      assert.equal(pwshCheck.status, 0, pwshCheck.stderr);
    }
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test('install.sh executes end-to-end dual-source fallback (github->cnb, cnb->github, SHA-256 mismatch fallback, and dual failure)', { skip: process.platform !== 'darwin' && process.platform !== 'linux' }, async (t) => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'vivapad-install-e2e-'));
  const version = '1.1.4';
  const stageDir = path.join(tmp, 'stage');
  fs.mkdirSync(stageDir, { recursive: true });

  let archiveBytes;
  if (process.platform === 'darwin') {
    const appExeDir = path.join(stageDir, 'VivaPad.app', 'Contents', 'MacOS');
    fs.mkdirSync(appExeDir, { recursive: true });
    const exePath = path.join(appExeDir, 'vivapad');
    fs.writeFileSync(exePath, '#!/bin/sh\necho vivapad-ok\n', { mode: 0o755 });
    const zipOut = path.join(tmp, 'fixture-darwin.zip');
    execFileSync('ditto', ['-c', '-k', '--keepParent', path.join(stageDir, 'VivaPad.app'), zipOut]);
    archiveBytes = fs.readFileSync(zipOut);
  } else {
    const exePath = path.join(stageDir, 'vivapad');
    fs.writeFileSync(exePath, '#!/bin/sh\necho vivapad-ok\n', { mode: 0o755 });
    const tarOut = path.join(tmp, 'fixture-linux.tar.gz');
    execFileSync('tar', ['-czf', tarOut, '-C', stageDir, 'vivapad']);
    archiveBytes = fs.readFileSync(tarOut);
  }
  const realSha = crypto.createHash('sha256').update(archiveBytes).digest('hex');

  const releaseDir = path.join(tmp, 'release');
  fs.mkdirSync(releaseDir, { recursive: true });
  const sums = [
    `${realSha}  vivapad-${version}-darwin-arm64.zip`,
    `${realSha}  vivapad-${version}-darwin-amd64.zip`,
    `${'3'.repeat(64)}  vivapad-${version}-windows-amd64.zip`,
    `${'4'.repeat(64)}  vivapad-${version}-windows-amd64-setup.exe`,
    `${'a'.repeat(64)}  vivapad-${version}-windows-arm64.zip`,
    `${realSha}  vivapad-${version}-linux-amd64.tar.gz`,
    `${'6'.repeat(64)}  vivapad_${version}_amd64.deb`,
    `${realSha}  vivapad-${version}-linux-arm64.tar.gz`,
    `${'c'.repeat(64)}  vivapad_${version}_arm64.deb`,
  ].join('\n') + '\n';
  fs.writeFileSync(path.join(releaseDir, 'SHA256SUMS'), sums, 'utf8');
  generateManifests({ dir: releaseDir, version, repo: 'caichangqing1120/vivapad' });
  const installShPath = path.join(releaseDir, 'install.sh');

  let githubMode = 'ok';
  let cnbMode = 'ok';
  const hitOrder = [];
  const requestedUrls = [];

  const makeServer = (name, getMode) =>
    http.createServer((req, res) => {
      hitOrder.push(name);
      requestedUrls.push(req.url);
      const mode = getMode();
      if (mode === 'error') {
        res.writeHead(502, { 'Content-Type': 'text/plain' });
        res.end('Bad Gateway');
        return;
      }
      if (mode === 'corrupt') {
        res.writeHead(200, { 'Content-Type': 'application/octet-stream' });
        res.end(Buffer.from('corrupted-payload-bytes'));
        return;
      }
      res.writeHead(200, { 'Content-Type': 'application/octet-stream' });
      res.end(archiveBytes);
    });

  const ghServer = makeServer('github', () => githubMode);
  const cnbServer = makeServer('cnb', () => cnbMode);
  await new Promise((resolve) => ghServer.listen(0, '127.0.0.1', resolve));
  await new Promise((resolve) => cnbServer.listen(0, '127.0.0.1', resolve));

  t.after(async () => {
    await new Promise((resolve) => ghServer.close(resolve));
    await new Promise((resolve) => cnbServer.close(resolve));
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  const ghBase = `http://127.0.0.1:${ghServer.address().port}`;
  const cnbBase = `http://127.0.0.1:${cnbServer.address().port}`;

  const runInstaller = async (extraEnv, caseName) => {
    const homeDir = path.join(tmp, `home-${caseName}`);
    const appDir = path.join(homeDir, 'Applications');
    fs.mkdirSync(homeDir, { recursive: true });
    const env = {
      ...process.env,
      HOME: homeDir,
      XDG_DATA_HOME: path.join(homeDir, '.local', 'share'),
      VIVAPAD_APP_DIR: appDir,
      VIVAPAD_GITHUB_BASE_URL: ghBase,
      VIVAPAD_CNB_BASE_URL: cnbBase,
      NO_PROXY: '127.0.0.1,localhost',
      no_proxy: '127.0.0.1,localhost',
      ...extraEnv,
    };
    if (extraEnv.VIVAPAD_DOWNLOAD_SOURCE === undefined) {
      delete env.VIVAPAD_DOWNLOAD_SOURCE;
    }
    const result = await new Promise((resolve, reject) => {
      const child = spawn('sh', [installShPath], { env });
      let stdout = '';
      let stderr = '';
      child.stdout.on('data', (chunk) => {
        stdout += chunk.toString('utf8');
      });
      child.stderr.on('data', (chunk) => {
        stderr += chunk.toString('utf8');
      });
      child.on('error', reject);
      child.on('close', (status) => resolve({ status, stdout, stderr }));
    });
    return { homeDir, result };
  };

  // 1. Default (unset -> github primary) falls back to CNB on HTTP 502
  hitOrder.length = 0;
  githubMode = 'error';
  cnbMode = 'ok';
  const case1 = await runInstaller({}, 'gh-502-fallback-cnb');
  assert.equal(case1.result.status, 0, `${case1.result.stdout}\n${case1.result.stderr}`);
  assert.deepEqual(hitOrder, ['github', 'cnb']);
  assert.match(case1.result.stderr, /Falling back to CNB mirror/);
  assert.ok(fs.existsSync(path.join(case1.homeDir, '.local', 'bin', 'vp')));

  // 2. Default (github primary) falls back to CNB when primary payload fails SHA-256 verification
  hitOrder.length = 0;
  githubMode = 'corrupt';
  cnbMode = 'ok';
  const case2 = await runInstaller({ VIVAPAD_DOWNLOAD_SOURCE: 'github' }, 'gh-corrupt-fallback-cnb');
  assert.equal(case2.result.status, 0, `${case2.result.stdout}\n${case2.result.stderr}`);
  assert.deepEqual(hitOrder, ['github', 'cnb']);
  assert.match(case2.result.stderr, /SHA-256 mismatch/);
  assert.match(case2.result.stderr, /Falling back to CNB mirror/);
  assert.ok(fs.existsSync(path.join(case2.homeDir, '.local', 'bin', 'vp')));

  // 3. VIVAPAD_DOWNLOAD_SOURCE=cnb tries CNB first and falls back to GitHub on failure
  hitOrder.length = 0;
  githubMode = 'ok';
  cnbMode = 'error';
  const case3 = await runInstaller({ VIVAPAD_DOWNLOAD_SOURCE: 'cnb' }, 'cnb-fail-fallback-gh');
  assert.equal(case3.result.status, 0, `${case3.result.stdout}\n${case3.result.stderr}`);
  assert.deepEqual(hitOrder, ['cnb', 'github']);
  assert.match(case3.result.stderr, /Falling back to GitHub mirror/);
  assert.ok(fs.existsSync(path.join(case3.homeDir, '.local', 'bin', 'vp')));

  // 4. Dual failure exits non-zero only after trying both sources
  hitOrder.length = 0;
  githubMode = 'corrupt';
  cnbMode = 'error';
  const case4 = await runInstaller({ VIVAPAD_DOWNLOAD_SOURCE: 'cnb' }, 'both-fail');
  assert.notEqual(case4.result.status, 0);
  assert.deepEqual(hitOrder, ['cnb', 'github']);
  assert.match(case4.result.stderr, /failed to download and verify .* from both CNB and GitHub/);
  assert.ok(!fs.existsSync(path.join(case4.homeDir, '.local', 'bin', 'vp')));

  // 5. Trims whitespace/CRLF in VIVAPAD_DOWNLOAD_SOURCE, strips trailing '/' from base URLs, and prints PATH tip only when missing
  hitOrder.length = 0;
  requestedUrls.length = 0;
  githubMode = 'ok';
  cnbMode = 'ok';
  const case5 = await runInstaller(
    {
      VIVAPAD_DOWNLOAD_SOURCE: '  CNB\r\n ',
      VIVAPAD_CNB_BASE_URL: `${cnbBase}/`,
      VIVAPAD_GITHUB_BASE_URL: `${ghBase}/`,
    },
    'trim-env-and-path-tip',
  );
  assert.equal(case5.result.status, 0, `${case5.result.stdout}\n${case5.result.stderr}`);
  assert.deepEqual(hitOrder, ['cnb']);
  assert.equal(case5.result.stderr, '');
  assert.ok(requestedUrls.length === 1 && !requestedUrls[0].startsWith('//'), `unexpected URL: ${requestedUrls[0]}`);
  const binDir5 = path.join(case5.homeDir, '.local', 'bin');
  assert.ok(
    case5.result.stdout.includes(`Tip: Add ${binDir5} to your PATH: export PATH="${binDir5}:$PATH"`),
    `expected PATH setup tip in stdout, got: ${case5.result.stdout}`,
  );

  // 6. Suppresses PATH tip when $HOME/.local/bin is already present in PATH
  hitOrder.length = 0;
  const preconfiguredHome = path.join(tmp, 'home-path-already-set');
  const preconfiguredBin = path.join(preconfiguredHome, '.local', 'bin');
  const case6 = await runInstaller(
    {
      PATH: `${preconfiguredBin}:${process.env.PATH || '/usr/bin:/bin'}`,
    },
    'path-already-set',
  );
  assert.equal(case6.result.status, 0, `${case6.result.stdout}\n${case6.result.stderr}`);
  assert.ok(!case6.result.stdout.includes('Tip: Add '), `unexpected PATH tip when already in PATH: ${case6.result.stdout}`);
});
