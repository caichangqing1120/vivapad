'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');

const { parseArgs, syncCnbRelease } = require('./sync-cnb-release.cjs');

const silentLogger = {
  log() {},
  warn() {},
};

function sha256Hex(buffer) {
  return crypto.createHash('sha256').update(buffer).digest('hex');
}

function readRequestBuffer(req) {
  return new Promise((resolve, reject) => {
    const chunks = [];
    req.on('data', (chunk) => chunks.push(chunk));
    req.on('end', () => resolve(Buffer.concat(chunks)));
    req.on('error', reject);
  });
}

async function startMockCnbServer(options = {}) {
  const state = {
    expectedToken: options.token || 'cnb_test_secret',
    releasesByTag: new Map(),
    releasesById: new Map(),
    stagedUploads: new Map(),
    confirmedBlobs: new Map(),
    calls: [],
    uploadOrder: [],
    activeUploads: 0,
    maxConcurrentUploads: 0,
    nextId: 1,
    failHook: options.failHook || null,
    uploadDelayMs: options.uploadDelayMs ?? 15,
  };

  let baseUrl = '';
  const server = http.createServer(async (req, res) => {
    try {
      const parsed = new URL(req.url, baseUrl);
      const pathname = parsed.pathname;
      const bodyBuf = await readRequestBuffer(req);
      state.calls.push({
        method: req.method,
        pathname,
        search: parsed.search,
        headers: req.headers,
        bodyText: req.method === 'PUT' ? `<binary:${bodyBuf.length}>` : bodyBuf.toString('utf8'),
      });

      if (state.failHook) {
        const failure = state.failHook({ req, pathname, state });
        if (failure) {
          res.writeHead(failure.status, { 'Content-Type': 'text/plain' });
          res.end(failure.body || 'injected transient error');
          return;
        }
      }

      // PUT /object-storage/<uploadToken> (presigned object upload does not carry CNB API Bearer header)
      const putMatch = /^\/object-storage\/([^/]+)$/.exec(pathname);
      if (req.method === 'PUT' && putMatch) {
        const uploadToken = decodeURIComponent(putMatch[1]);
        const staged = state.stagedUploads.get(uploadToken);
        if (!staged) {
          res.writeHead(404);
          res.end('unknown upload token');
          return;
        }
        state.activeUploads++;
        if (state.activeUploads > state.maxConcurrentUploads) {
          state.maxConcurrentUploads = state.activeUploads;
        }
        try {
          if (state.uploadDelayMs > 0) {
            await new Promise((resolve) => setTimeout(resolve, state.uploadDelayMs));
          }
          if (bodyBuf.length !== staged.size) {
            res.writeHead(400);
            res.end(`size mismatch: expected ${staged.size}, got ${bodyBuf.length}`);
            return;
          }
          staged.bytes = bodyBuf;
          res.writeHead(200);
          res.end();
        } finally {
          state.activeUploads--;
        }
        return;
      }

      // All CNB OpenAPI endpoints require Bearer token + Accept header
      if (req.headers.authorization !== `Bearer ${state.expectedToken}`) {
        res.writeHead(401, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify({ message: 'unauthorized' }));
        return;
      }
      assert.equal(req.headers.accept, 'application/vnd.cnb.api+json');

      // GET /<repo>/-/releases/tags/<tag>
      const getTagMatch = /^\/(.+)\/-\/releases\/tags\/([^/]+)$/.exec(pathname);
      if (req.method === 'GET' && getTagMatch) {
        const repo = getTagMatch[1];
        const tag = decodeURIComponent(getTagMatch[2]);
        const release = state.releasesByTag.get(`${repo}:${tag}`);
        if (!release) {
          res.writeHead(404, { 'Content-Type': 'application/json' });
          res.end(JSON.stringify({ message: 'not found' }));
          return;
        }
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify(release));
        return;
      }

      // POST /<repo>/-/releases
      const createMatch = /^\/(.+)\/-\/releases$/.exec(pathname);
      if (req.method === 'POST' && createMatch) {
        const repo = createMatch[1];
        const payload = JSON.parse(bodyBuf.toString('utf8'));
        const id = `rel-${state.nextId++}`;
        const release = {
          id,
          repo,
          tag_name: payload.tag_name,
          target_commitish: payload.target_commitish,
          name: payload.name,
          body: payload.body,
          prerelease: payload.prerelease,
          make_latest: payload.make_latest || null,
          assets: [],
        };
        state.releasesByTag.set(`${repo}:${payload.tag_name}`, release);
        state.releasesById.set(id, release);
        res.writeHead(201, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify(release));
        return;
      }

      // PATCH /<repo>/-/releases/<id>
      const patchMatch = /^\/(.+)\/-\/releases\/([^/]+)$/.exec(pathname);
      if (req.method === 'PATCH' && patchMatch) {
        const id = patchMatch[2];
        const release = state.releasesById.get(id);
        if (!release) {
          res.writeHead(404);
          res.end('release not found');
          return;
        }
        const payload = JSON.parse(bodyBuf.toString('utf8'));
        release.name = payload.name;
        release.body = payload.body;
        release.prerelease = payload.prerelease;
        release.make_latest = payload.make_latest || null;
        // Simulate CNB acknowledging PATCH with 200 and an empty body
        res.writeHead(200);
        res.end('');
        return;
      }

      // POST /<repo>/-/releases/<id>/asset-upload-url
      const uploadUrlMatch = /^\/(.+)\/-\/releases\/([^/]+)\/asset-upload-url$/.exec(pathname);
      if (req.method === 'POST' && uploadUrlMatch) {
        const id = uploadUrlMatch[2];
        const release = state.releasesById.get(id);
        if (!release) {
          res.writeHead(404);
          res.end('release not found');
          return;
        }
        const payload = JSON.parse(bodyBuf.toString('utf8'));
        const existingAsset = release.assets.find((item) => item.name === payload.asset_name);
        if (existingAsset && !payload.overwrite) {
          res.writeHead(409);
          res.end('asset already exists and overwrite=false');
          return;
        }
        state.uploadOrder.push(payload.asset_name);
        const token = `tok_${state.uploadOrder.length}_${payload.asset_name}`;
        state.stagedUploads.set(token, {
          releaseId: id,
          assetName: payload.asset_name,
          size: payload.size,
          overwrite: Boolean(payload.overwrite),
          bytes: null,
        });
        const verifyRaw = `${baseUrl}/${release.repo}/-/releases/${id}/asset-verify?token=${encodeURIComponent(token)}`;
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(
          JSON.stringify({
            upload_url: `${baseUrl}/object-storage/${encodeURIComponent(token)}`,
            // Percent-encode verify_url to test decodeURIComponent(target.verify_url)
            verify_url: encodeURIComponent(verifyRaw),
          }),
        );
        return;
      }

      // POST /<repo>/-/releases/<id>/asset-verify?token=...
      const verifyMatch = /^\/(.+)\/-\/releases\/([^/]+)\/asset-verify$/.exec(pathname);
      if (req.method === 'POST' && verifyMatch) {
        const token = parsed.searchParams.get('token') || '';
        const staged = state.stagedUploads.get(token);
        if (!staged || !staged.bytes) {
          res.writeHead(400);
          res.end('upload not staged or PUT missing');
          return;
        }
        const release = state.releasesById.get(staged.releaseId);
        release.assets = release.assets.filter((item) => item.name !== staged.assetName);
        release.assets.push({ name: staged.assetName, size: staged.size });
        state.confirmedBlobs.set(`${staged.releaseId}:${staged.assetName}`, staged.bytes);
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify({ ok: true }));
        return;
      }

      res.writeHead(404);
      res.end(`unhandled route: ${req.method} ${pathname}`);
    } catch (error) {
      res.writeHead(500);
      res.end(error.stack || String(error));
    }
  });

  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const address = server.address();
  baseUrl = `http://127.0.0.1:${address.port}`;

  return {
    baseUrl,
    state,
    close: () => new Promise((resolve) => server.close(resolve)),
  };
}

function writeReleaseFixture(dir, tag = 'v1.1.4') {
  const assetsDir = path.join(dir, 'assets');
  fs.mkdirSync(assetsDir, { recursive: true });
  const version = tag.replace(/^v/, '');

  const trackedFiles = {
    [`vivapad-${version}-darwin-arm64.zip`]: Buffer.alloc(4096, 0x41),
    [`vivapad-${version}-windows-amd64-setup.exe`]: Buffer.alloc(8192, 0x42),
    [`vivapad-1.1.3-to-${version}-darwin-arm64.patch`]: Buffer.from('BSDIFF40-delta-payload'),
    'latest.json': Buffer.from(JSON.stringify({ channel: 'stable', latest: { version } })),
    'latest.json.sig': Buffer.from('base64-ed25519-signature'),
  };

  const sumsLines = [];
  for (const [name, content] of Object.entries(trackedFiles)) {
    fs.writeFileSync(path.join(assetsDir, name), content);
    sumsLines.push(`${sha256Hex(content)}  ${name}`);
  }
  fs.writeFileSync(path.join(assetsDir, 'SHA256SUMS'), `${sumsLines.join('\n')}\n`, 'utf8');

  // Post-feed generated assets (like install.sh / install.ps1) are also mirrored alongside SHA256SUMS.
  fs.writeFileSync(path.join(assetsDir, 'install.sh'), '#!/bin/sh\necho install\n', 'utf8');

  const releaseJsonPath = path.join(dir, 'release.json');
  fs.writeFileSync(
    releaseJsonPath,
    JSON.stringify({
      tagName: tag,
      name: `VivaPad ${tag}`,
      body: '## 中文\n- CNB 镜像支持\n',
      targetCommitish: 'a6dab5c',
      isPrerelease: false,
    }),
    'utf8',
  );

  return { assetsDir, releaseJsonPath, trackedFiles };
}

test('creates new CNB release with --make-latest, verifies SHA256SUMS, and uploads assets concurrently largest-first', async (t) => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'vivapad-cnb-new-'));
  const mock = await startMockCnbServer({ uploadDelayMs: 25 });
  t.after(async () => {
    await mock.close();
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  const { assetsDir, releaseJsonPath, trackedFiles } = writeReleaseFixture(tmp, 'v1.1.4');
  const result = await syncCnbRelease({
    githubReleasePath: releaseJsonPath,
    assetsDir,
    repo: 'caichangqing1120/vivapad',
    token: 'cnb_test_secret',
    apiBase: mock.baseUrl,
    concurrency: 3,
    makeLatest: true,
    retryBaseMs: 5,
    logger: silentLogger,
  });

  assert.equal(result.tag, 'v1.1.4');
  assert.equal(result.verifiedCount, 5);
  assert.equal(result.skippedCount, 0);
  assert.equal(result.uploaded.length, 7);

  // Largest 8192-byte .exe starts first, followed by 4096-byte .zip.
  assert.equal(mock.state.uploadOrder[0], 'vivapad-1.1.4-windows-amd64-setup.exe');
  assert.equal(mock.state.uploadOrder[1], 'vivapad-1.1.4-darwin-arm64.zip');

  // Verify 3-worker concurrency actually ran multiple uploads in parallel without exceeding 3.
  assert.ok(mock.state.maxConcurrentUploads >= 2, `expected parallel uploads, got max=${mock.state.maxConcurrentUploads}`);
  assert.ok(mock.state.maxConcurrentUploads <= 3, `expected max <= 3, got max=${mock.state.maxConcurrentUploads}`);

  const release = mock.state.releasesByTag.get('caichangqing1120/vivapad:v1.1.4');
  assert.ok(release);
  assert.equal(release.make_latest, 'true');
  assert.equal(release.target_commitish, 'a6dab5c');
  assert.equal(release.prerelease, false);
  assert.equal(release.assets.length, 7);

  for (const [name, content] of Object.entries(trackedFiles)) {
    const uploadedBytes = mock.state.confirmedBlobs.get(`${release.id}:${name}`);
    assert.ok(uploadedBytes, `missing confirmed upload for ${name}`);
    assert.deepEqual(uploadedBytes, content);
  }
});

test('reruns idempotently skip existing assets, update metadata via PATCH, and support --overwrite-existing', async (t) => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'vivapad-cnb-idem-'));
  const mock = await startMockCnbServer({ uploadDelayMs: 0 });
  t.after(async () => {
    await mock.close();
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  const { assetsDir, releaseJsonPath } = writeReleaseFixture(tmp, 'v1.1.3');
  await syncCnbRelease({
    githubReleasePath: releaseJsonPath,
    assetsDir,
    token: 'cnb_test_secret',
    apiBase: mock.baseUrl,
    makeLatest: false,
    retryBaseMs: 5,
    logger: silentLogger,
  });

  const release = mock.state.releasesByTag.get('caichangqing1120/vivapad:v1.1.3');
  assert.equal(release.make_latest, null);
  assert.equal(mock.state.uploadOrder.length, 7);

  // Add one missing asset (install.ps1) and rerun without --overwrite-existing
  fs.writeFileSync(path.join(assetsDir, 'install.ps1'), '# PowerShell installer\n', 'utf8');
  mock.state.uploadOrder = [];

  const second = await syncCnbRelease({
    githubReleasePath: releaseJsonPath,
    assetsDir,
    token: 'cnb_test_secret',
    apiBase: mock.baseUrl,
    makeLatest: true,
    overwrite: false,
    retryBaseMs: 5,
    logger: silentLogger,
  });

  assert.equal(second.skippedCount, 7);
  assert.deepEqual(second.uploaded, ['install.ps1']);
  assert.deepEqual(mock.state.uploadOrder, ['install.ps1']);
  assert.equal(release.make_latest, 'true');
  assert.ok(mock.state.calls.some((call) => call.method === 'PATCH' && call.pathname.endsWith(`/releases/${release.id}`)));

  // Rerun with overwrite=true re-uploads all 8 assets
  mock.state.uploadOrder = [];
  const third = await syncCnbRelease({
    githubReleasePath: releaseJsonPath,
    assetsDir,
    token: 'cnb_test_secret',
    apiBase: mock.baseUrl,
    overwrite: true,
    retryBaseMs: 5,
    logger: silentLogger,
  });
  assert.equal(third.skippedCount, 0);
  assert.equal(third.uploaded.length, 8);
  assert.equal(mock.state.uploadOrder.length, 8);
});

test('SHA256SUMS verification rejects corrupted or missing files before contacting CNB', async (t) => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'vivapad-cnb-sha-'));
  const mock = await startMockCnbServer({ uploadDelayMs: 0 });
  t.after(async () => {
    await mock.close();
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  const { assetsDir, releaseJsonPath } = writeReleaseFixture(tmp, 'v1.1.4');
  const zipPath = path.join(assetsDir, 'vivapad-1.1.4-darwin-arm64.zip');
  fs.writeFileSync(zipPath, Buffer.from('corrupted-archive-bytes'));

  await assert.rejects(
    syncCnbRelease({
      githubReleasePath: releaseJsonPath,
      assetsDir,
      token: 'cnb_test_secret',
      apiBase: mock.baseUrl,
      retryBaseMs: 5,
      logger: silentLogger,
    }),
    /SHA-256 mismatch for vivapad-1\.1\.4-darwin-arm64\.zip/,
  );
  assert.equal(mock.state.calls.length, 0, 'corrupted package must not issue any CNB API requests');

  fs.unlinkSync(zipPath);
  await assert.rejects(
    syncCnbRelease({
      githubReleasePath: releaseJsonPath,
      assetsDir,
      token: 'cnb_test_secret',
      apiBase: mock.baseUrl,
      retryBaseMs: 5,
      logger: silentLogger,
    }),
    /Missing asset listed in SHA256SUMS: vivapad-1\.1\.4-darwin-arm64\.zip/,
  );
  assert.equal(mock.state.calls.length, 0);
});

test('retries transient 502 failures on object upload and verify callback automatically', async (t) => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'vivapad-cnb-retry-'));
  let transientPutFailures = 1;
  let transientVerifyFailures = 1;

  const mock = await startMockCnbServer({
    uploadDelayMs: 0,
    failHook({ req, pathname }) {
      if (req.method === 'PUT' && pathname.startsWith('/object-storage/') && transientPutFailures > 0) {
        transientPutFailures--;
        return { status: 502, body: 'Bad Gateway on object PUT' };
      }
      if (req.method === 'POST' && pathname.endsWith('/asset-verify') && transientVerifyFailures > 0) {
        transientVerifyFailures--;
        return { status: 502, body: 'Bad Gateway on verify callback' };
      }
      return null;
    },
  });
  t.after(async () => {
    await mock.close();
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  const { assetsDir, releaseJsonPath } = writeReleaseFixture(tmp, 'v1.1.4');
  const result = await syncCnbRelease({
    githubReleasePath: releaseJsonPath,
    assetsDir,
    token: 'cnb_test_secret',
    apiBase: mock.baseUrl,
    concurrency: 1,
    retryBaseMs: 5,
    logger: silentLogger,
  });

  assert.equal(transientPutFailures, 0);
  assert.equal(transientVerifyFailures, 0);
  assert.equal(result.uploaded.length, 7);
  const release = mock.state.releasesByTag.get('caichangqing1120/vivapad:v1.1.4');
  assert.equal(release.assets.length, 7);
});

test('parseArgs validates required arguments, defaults, and environment overrides', () => {
  assert.throws(() => parseArgs(['--github-release', 'r.json', '--assets-dir', 'd'], {}), /CNB_TOKEN is required/);
  assert.throws(() => parseArgs([], { CNB_TOKEN: 'tok' }), /Usage:/);

  const parsed = parseArgs(
    ['--github-release', 'rel.json', '--assets-dir', 'assets', '--make-latest', '--overwrite-existing'],
    { CNB_TOKEN: 'tok_123' },
  );
  assert.equal(parsed.repo, 'caichangqing1120/vivapad');
  assert.equal(parsed.apiBase, 'https://api.cnb.cool');
  assert.equal(parsed.concurrency, 3);
  assert.equal(parsed.makeLatest, true);
  assert.equal(parsed.overwrite, true);
});
