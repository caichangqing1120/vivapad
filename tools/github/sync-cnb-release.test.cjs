'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');

const { CnbClient, parseArgs, planUploadPhases, syncCnbRelease } = require('./sync-cnb-release.cjs');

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
    confirmedOrder: [],
    events: [],
    activeUploads: 0,
    maxConcurrentUploads: 0,
    nextId: 1,
    failHook: options.failHook || null,
    verifyUrlBuilder: options.verifyUrlBuilder || null,
    uploadDelayMs: options.uploadDelayMs ?? 15,
    apiDelayMs: options.apiDelayMs ?? 0,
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
        const failure = await state.failHook({ req, res, parsed, pathname, bodyBuf, state, baseUrl });
        if (failure === 'handled') {
          return;
        }
        if (failure) {
          res.writeHead(failure.status, failure.headers || { 'Content-Type': 'text/plain' });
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

      if (state.apiDelayMs > 0) {
        await new Promise((resolve) => setTimeout(resolve, state.apiDelayMs));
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
          make_latest: Object.prototype.hasOwnProperty.call(payload, 'make_latest') ? payload.make_latest : null,
          assets: [],
        };
        state.releasesByTag.set(`${repo}:${payload.tag_name}`, release);
        state.releasesById.set(id, release);
        state.events.push({ type: 'create', make_latest: release.make_latest });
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
        if (Object.prototype.hasOwnProperty.call(payload, 'make_latest')) {
          release.make_latest = payload.make_latest;
        }
        state.events.push({
          type: 'patch',
          make_latest: release.make_latest,
          assetCount: release.assets.length,
        });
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
        state.events.push({
          type: 'upload-start',
          assetName: payload.asset_name,
          overwrite: Boolean(payload.overwrite),
          make_latest: release.make_latest,
        });
        const token = `tok_${state.uploadOrder.length}_${payload.asset_name}`;
        state.stagedUploads.set(token, {
          releaseId: id,
          assetName: payload.asset_name,
          size: payload.size,
          overwrite: Boolean(payload.overwrite),
          bytes: null,
        });
        const defaultVerifyRaw = `${baseUrl}/${release.repo}/-/releases/${id}/asset-verify?token=${encodeURIComponent(token)}`;
        const verifyUrl = state.verifyUrlBuilder
          ? state.verifyUrlBuilder({ baseUrl, release, id, token, assetName: payload.asset_name, defaultVerifyRaw })
          : encodeURIComponent(defaultVerifyRaw);
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(
          JSON.stringify({
            upload_url: `${baseUrl}/object-storage/${encodeURIComponent(token)}`,
            verify_url: verifyUrl,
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
        state.confirmedOrder.push(staged.assetName);
        state.events.push({
          type: 'upload-confirmed',
          assetName: staged.assetName,
          make_latest: release.make_latest,
          querySig: parsed.searchParams.get('sig'),
        });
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

function writeReleaseFixture(dir, tag = 'v1.1.5') {
  const assetsDir = path.join(dir, 'assets');
  fs.mkdirSync(assetsDir, { recursive: true });
  const version = tag.replace(/^v/, '');

  // Deliberately make latest.json (2048 B) larger than latest.json.sig (64 B) and install.* (512 B)
  // to verify 3-phase barrier ordering overrides naive largest-first ordering!
  const trackedFiles = {
    [`vivapad-${version}-darwin-arm64.zip`]: Buffer.alloc(4096, 0x41),
    [`vivapad-${version}-windows-amd64-setup.exe`]: Buffer.alloc(8192, 0x42),
    [`vivapad-1.1.4-to-${version}-darwin-arm64.patch`]: Buffer.from('BSDIFF40-delta-payload'),
    'release-notes.md': Buffer.from(`# VivaPad ${tag}\n`),
    'vivapad.rb': Buffer.from('cask "vivapad" do\nend\n'),
    'vivapad.json': Buffer.from('{"version":"' + version + '"}\n'),
    'vivapad-winget.yaml': Buffer.from('PackageIdentifier: caichangqing1120.VivaPad\n'),
    'install.sh': Buffer.alloc(512, 0x23),
    'install.ps1': Buffer.alloc(600, 0x23),
    'latest.json': Buffer.from(
      JSON.stringify({ channel: 'stable', latest: { version }, padding: 'x'.repeat(2000) }),
    ),
    'latest.json.sig': Buffer.from('base64-ed25519-signature'),
  };

  const sumsLines = [];
  for (const name of Object.keys(trackedFiles).sort()) {
    const content = trackedFiles[name];
    fs.writeFileSync(path.join(assetsDir, name), content);
    sumsLines.push(`${sha256Hex(content)}  ${name}`);
  }
  fs.writeFileSync(path.join(assetsDir, 'SHA256SUMS'), `${sumsLines.join('\n')}\n`, 'utf8');
  fs.writeFileSync(path.join(assetsDir, 'group-announcement.txt'), `VivaPad ${tag}\n`, 'utf8');

  const releaseJsonPath = path.join(dir, 'release.json');
  fs.writeFileSync(
    releaseJsonPath,
    JSON.stringify({
      tagName: tag,
      name: `VivaPad ${tag}`,
      body: '## 中文\n- CNB 镜像支持\n',
      targetCommitish: '8e96258',
      isPrerelease: false,
    }),
    'utf8',
  );

  return { assetsDir, releaseJsonPath, trackedFiles };
}

test('enforces 3-phase upload barrier (payload -> install.* -> latest.json.sig -> latest.json) and flips make_latest="true" atomically at the end', async (t) => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'vivapad-cnb-atomic-'));
  const mock = await startMockCnbServer({ uploadDelayMs: 25 });
  t.after(async () => {
    await mock.close();
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  const { assetsDir, releaseJsonPath, trackedFiles } = writeReleaseFixture(tmp, 'v1.1.5');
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

  assert.equal(result.tag, 'v1.1.5');
  assert.equal(result.verifiedCount, 11);
  assert.equal(result.skippedCount, 0);
  assert.equal(result.uploaded.length, 13);

  // 1. Release was initially created with explicit make_latest="false".
  assert.equal(mock.state.events[0].type, 'create');
  assert.equal(mock.state.events[0].make_latest, 'false');

  // 2. Phase 1 starts with largest binary packages and runs with bounded 3-way concurrency.
  assert.equal(mock.state.uploadOrder[0], 'vivapad-1.1.5-windows-amd64-setup.exe');
  assert.equal(mock.state.uploadOrder[1], 'vivapad-1.1.5-darwin-arm64.zip');
  assert.ok(mock.state.maxConcurrentUploads >= 2, `expected parallel uploads, got max=${mock.state.maxConcurrentUploads}`);
  assert.ok(mock.state.maxConcurrentUploads <= 3, `expected max <= 3, got max=${mock.state.maxConcurrentUploads}`);

  // 3. Barrier assertions on event timeline:
  //    - Every Phase 1 asset is confirmed BEFORE install.sh or install.ps1 even requests asset-upload-url.
  //    - Both install.sh and install.ps1 are confirmed BEFORE latest.json.sig requests asset-upload-url.
  //    - latest.json.sig is confirmed BEFORE latest.json requests asset-upload-url.
  //    - Throughout ALL upload-start and upload-confirmed events, release.make_latest remained "false"!
  const phase1Names = new Set([
    'vivapad-1.1.5-windows-amd64-setup.exe',
    'vivapad-1.1.5-darwin-arm64.zip',
    'vivapad-1.1.4-to-1.1.5-darwin-arm64.patch',
    'release-notes.md',
    'vivapad.rb',
    'vivapad.json',
    'vivapad-winget.yaml',
    'SHA256SUMS',
    'group-announcement.txt',
  ]);
  const eventIndex = (type, assetName) =>
    mock.state.events.findIndex((ev) => ev.type === type && ev.assetName === assetName);

  const lastPhase1Confirmed = Math.max(...[...phase1Names].map((name) => eventIndex('upload-confirmed', name)));
  const firstPhase2Start = Math.min(
    eventIndex('upload-start', 'install.sh'),
    eventIndex('upload-start', 'install.ps1'),
  );
  const lastPhase2Confirmed = Math.max(
    eventIndex('upload-confirmed', 'install.sh'),
    eventIndex('upload-confirmed', 'install.ps1'),
  );
  const sigStart = eventIndex('upload-start', 'latest.json.sig');
  const sigConfirmed = eventIndex('upload-confirmed', 'latest.json.sig');
  const feedStart = eventIndex('upload-start', 'latest.json');
  const feedConfirmed = eventIndex('upload-confirmed', 'latest.json');

  assert.ok(lastPhase1Confirmed < firstPhase2Start, 'Phase 1 must complete before Phase 2 installers start');
  assert.ok(lastPhase2Confirmed < sigStart, 'Phase 2 installers must complete before Phase 3 latest.json.sig starts');
  assert.ok(sigConfirmed < feedStart, 'latest.json.sig must be confirmed before latest.json starts');

  for (const ev of mock.state.events) {
    if (ev.type === 'upload-start' || ev.type === 'upload-confirmed') {
      assert.equal(ev.make_latest, 'false', `release became latest prematurely during ${ev.type} of ${ev.assetName}`);
    }
  }

  // 4. Final event is PATCH flipping make_latest="true" with all 13 assets already confirmed.
  const finalEvent = mock.state.events[mock.state.events.length - 1];
  assert.deepEqual(finalEvent, {
    type: 'patch',
    make_latest: 'true',
    assetCount: 13,
  });
  assert.ok(feedConfirmed < mock.state.events.length - 1);

  const release = mock.state.releasesByTag.get('caichangqing1120/vivapad:v1.1.5');
  assert.equal(release.make_latest, 'true');
  assert.equal(release.assets.length, 13);
  for (const [name, content] of Object.entries(trackedFiles)) {
    assert.deepEqual(mock.state.confirmedBlobs.get(`${release.id}:${name}`), content);
  }
});

test('aborted upload never promotes partial CNB release to latest', async (t) => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'vivapad-cnb-partial-'));
  const mock = await startMockCnbServer({
    uploadDelayMs: 0,
    failHook({ req, pathname, bodyBuf }) {
      if (req.method === 'POST' && pathname.endsWith('/asset-upload-url')) {
        const payload = JSON.parse(bodyBuf.toString('utf8'));
        if (payload.asset_name === 'latest.json') {
          return { status: 500, body: 'simulated permanent storage failure' };
        }
      }
      return null;
    },
  });
  t.after(async () => {
    await mock.close();
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  const { assetsDir, releaseJsonPath } = writeReleaseFixture(tmp, 'v1.1.5');
  await assert.rejects(
    syncCnbRelease({
      githubReleasePath: releaseJsonPath,
      assetsDir,
      token: 'cnb_test_secret',
      apiBase: mock.baseUrl,
      makeLatest: true,
      retryBaseMs: 1,
      logger: silentLogger,
    }),
    /simulated permanent storage failure/,
  );

  const release = mock.state.releasesByTag.get('caichangqing1120/vivapad:v1.1.5');
  assert.ok(release);
  assert.equal(release.make_latest, 'false', 'failed sync must never flip make_latest to true');
});

test('historical backfill explicitly sends make_latest="false", reruns idempotently skip existing assets, and support --overwrite-existing', async (t) => {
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
  assert.equal(release.make_latest, 'false');
  assert.equal(mock.state.uploadOrder.length, 13);

  // Add one extra asset and rerun as historical backfill (makeLatest=false): pre-upload PATCH also keeps make_latest="false".
  fs.writeFileSync(path.join(assetsDir, 'extra-notes.txt'), 'extra\n', 'utf8');
  mock.state.uploadOrder = [];

  const second = await syncCnbRelease({
    githubReleasePath: releaseJsonPath,
    assetsDir,
    token: 'cnb_test_secret',
    apiBase: mock.baseUrl,
    makeLatest: false,
    overwrite: false,
    retryBaseMs: 5,
    logger: silentLogger,
  });

  assert.equal(second.skippedCount, 13);
  assert.deepEqual(second.uploaded, ['extra-notes.txt']);
  assert.equal(release.make_latest, 'false');

  // Rerun with makeLatest=true and overwrite=true re-uploads all 14 assets in 3 phases and flips make_latest="true" at end.
  mock.state.uploadOrder = [];
  const third = await syncCnbRelease({
    githubReleasePath: releaseJsonPath,
    assetsDir,
    token: 'cnb_test_secret',
    apiBase: mock.baseUrl,
    makeLatest: true,
    overwrite: true,
    retryBaseMs: 5,
    logger: silentLogger,
  });
  assert.equal(third.skippedCount, 0);
  assert.equal(third.uploaded.length, 14);
  assert.deepEqual(third.uploaded.slice(-2), ['latest.json.sig', 'latest.json']);
  assert.equal(release.make_latest, 'true');
});

test('beta-channel refreshes the signed feed and bilingual body without promoting a stable release', async (t) => {
  const assetsDir = fs.mkdtempSync(path.join(os.tmpdir(), 'vivapad-beta-mirror-'));
  const mock = await startMockCnbServer({ uploadDelayMs: 0 });
  t.after(async () => {
    await mock.close();
    fs.rmSync(assetsDir, { recursive: true, force: true });
  });
  const githubReleaseData = { tagName: 'beta-channel', isPrerelease: true, name: 'VivaPad beta update channel' };
  const options = { githubReleaseData, assetsDir, token: mock.state.expectedToken, apiBase: mock.baseUrl, logger: silentLogger };
  for (const version of ['1.2.0-beta.2', '1.2.0-beta.3']) {
    githubReleaseData.body = '# VivaPad ' + version + '\n\n## 中文\n- 更新\n\n## English\n- Update\n';
    const feed = JSON.stringify({ channel: 'beta', latest: { version } });
    const signature = 'signature-' + version;
    fs.writeFileSync(path.join(assetsDir, 'latest.json'), feed);
    fs.writeFileSync(path.join(assetsDir, 'latest.json.sig'), signature);
    fs.writeFileSync(path.join(assetsDir, 'SHA256SUMS'),
      sha256Hex(feed) + '  latest.json\n' + sha256Hex(signature) + '  latest.json.sig\n');
    const result = await syncCnbRelease(options);
    const release = mock.state.releasesById.get(result.releaseId);
    assert.equal(release.body, githubReleaseData.body);
    assert.equal(release.prerelease, true);
    assert.equal(release.make_latest, 'false');
    assert.deepEqual(result.uploaded.slice(-2), ['latest.json.sig', 'latest.json']);
    assert.equal(mock.state.confirmedBlobs.get(release.id + ':latest.json').toString(), feed);
    assert.equal(mock.state.confirmedBlobs.get(release.id + ':latest.json.sig').toString(), signature);
  }
  await assert.rejects(syncCnbRelease({ ...options, makeLatest: true }), /beta-channel/);
});

test('SHA256SUMS is required by default (unless --allow-missing-checksums) and rejects corrupted or missing files before contacting CNB', async (t) => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'vivapad-cnb-sha-'));
  const mock = await startMockCnbServer({ uploadDelayMs: 0 });
  t.after(async () => {
    await mock.close();
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  const { assetsDir, releaseJsonPath } = writeReleaseFixture(tmp, 'v1.1.5');
  const sumsPath = path.join(assetsDir, 'SHA256SUMS');
  const savedSums = fs.readFileSync(sumsPath, 'utf8');

  // 1. Missing SHA256SUMS is rejected by default
  fs.unlinkSync(sumsPath);
  await assert.rejects(
    syncCnbRelease({
      githubReleasePath: releaseJsonPath,
      assetsDir,
      token: 'cnb_test_secret',
      apiBase: mock.baseUrl,
      retryBaseMs: 5,
      logger: silentLogger,
    }),
    /Missing required SHA256SUMS/,
  );
  assert.equal(mock.state.calls.length, 0, 'missing SHA256SUMS must not issue any CNB API requests');

  // 2. Corrupted archive is rejected
  fs.writeFileSync(sumsPath, savedSums, 'utf8');
  const zipPath = path.join(assetsDir, 'vivapad-1.1.5-darwin-arm64.zip');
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
    /SHA-256 mismatch for vivapad-1\.1\.5-darwin-arm64\.zip/,
  );
  assert.equal(mock.state.calls.length, 0);

  // 3. Missing listed file is rejected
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
    /Missing asset listed in SHA256SUMS: vivapad-1\.1\.5-darwin-arm64\.zip/,
  );
  assert.equal(mock.state.calls.length, 0);

  // 4. Explicit allowMissingChecksums=true permits legacy archive backfill without SHA256SUMS
  fs.unlinkSync(sumsPath);
  const legacyResult = await syncCnbRelease({
    githubReleasePath: releaseJsonPath,
    assetsDir,
    token: 'cnb_test_secret',
    apiBase: mock.baseUrl,
    allowMissingChecksums: true,
    retryBaseMs: 5,
    logger: silentLogger,
  });
  assert.equal(legacyResult.verifiedCount, 0);
  assert.ok(legacyResult.uploaded.length > 0);
});

test('retries automatically escalate overwrite=true to prevent 409 Conflict deadlock after lost verify response', async (t) => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'vivapad-cnb-retry-409-'));
  let transientPutFailures = 1;
  let lostVerifyResponseOnce = true;

  const mock = await startMockCnbServer({
    uploadDelayMs: 0,
    failHook({ req, parsed, pathname, state }) {
      if (req.method === 'PUT' && pathname.startsWith('/object-storage/') && transientPutFailures > 0) {
        transientPutFailures--;
        return { status: 502, body: 'Bad Gateway on object PUT' };
      }
      if (req.method === 'POST' && pathname.endsWith('/asset-verify') && lostVerifyResponseOnce) {
        lostVerifyResponseOnce = false;
        // Simulate server committing the asset before the gateway drops the HTTP response with 502!
        const token = parsed.searchParams.get('token') || '';
        const staged = state.stagedUploads.get(token);
        if (staged && staged.bytes) {
          const release = state.releasesById.get(staged.releaseId);
          release.assets.push({ name: staged.assetName, size: staged.size });
        }
        return { status: 502, body: 'Gateway dropped response after server committed verify' };
      }
      return null;
    },
  });
  t.after(async () => {
    await mock.close();
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  const { assetsDir, releaseJsonPath } = writeReleaseFixture(tmp, 'v1.1.5');
  const result = await syncCnbRelease({
    githubReleasePath: releaseJsonPath,
    assetsDir,
    token: 'cnb_test_secret',
    apiBase: mock.baseUrl,
    concurrency: 1,
    overwrite: false,
    retryBaseMs: 2,
    logger: silentLogger,
  });

  assert.equal(transientPutFailures, 0);
  assert.equal(lostVerifyResponseOnce, false);
  assert.equal(result.uploaded.length, 13);

  const retryStarts = mock.state.events.filter((ev) => ev.type === 'upload-start' && ev.overwrite === true);
  assert.ok(retryStarts.length >= 2, 'retry attempts must pass overwrite=true to avoid 409 Conflict');
});

test('verify_url preserves encoded query signatures, blocks cross-origin token leakage, and blocks HTTP redirects', async (t) => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'vivapad-cnb-verify-sec-'));

  let foreignHits = 0;
  const foreignServer = http.createServer((req, res) => {
    foreignHits++;
    res.writeHead(200);
    res.end('foreign');
  });
  await new Promise((resolve) => foreignServer.listen(0, '127.0.0.1', resolve));
  const foreignUrl = `http://127.0.0.1:${foreignServer.address().port}`;

  let verifyMode = 'raw-with-encoded-query';
  const mock = await startMockCnbServer({
    uploadDelayMs: 0,
    verifyUrlBuilder({ defaultVerifyRaw }) {
      if (verifyMode === 'raw-with-encoded-query') {
        // Already decoded http:// URL whose query parameter contains %2B and %26
        return `${defaultVerifyRaw}&sig=abc%2Bdef%26v%3D1`;
      }
      if (verifyMode === 'cross-origin') {
        return `${foreignUrl}/caichangqing1120/vivapad/-/releases/rel-1/asset-verify`;
      }
      if (verifyMode === 'cross-origin-encoded') {
        return encodeURIComponent(`${foreignUrl}/caichangqing1120/vivapad/-/releases/rel-1/asset-verify`);
      }
      return defaultVerifyRaw;
    },
    failHook({ req, pathname }) {
      if (verifyMode === 'redirect-to-foreign' && req.method === 'POST' && pathname.endsWith('/asset-verify')) {
        return {
          status: 302,
          headers: { Location: `${foreignUrl}/steal` },
          body: '',
        };
      }
      return null;
    },
  });

  t.after(async () => {
    await mock.close();
    await new Promise((resolve) => foreignServer.close(resolve));
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  const sampleFile = path.join(tmp, 'sample.bin');
  fs.writeFileSync(sampleFile, Buffer.from('hello-cnb'));

  const client = new CnbClient({
    apiBase: mock.baseUrl,
    repository: 'caichangqing1120/vivapad',
    token: 'cnb_test_secret',
  });
  const release = await client.ensureRelease('v1.1.5', { name: 'v1.1.5', body: '', isPrerelease: false });

  // 1. Already-decoded verify_url preserves %2B and %26 in query string without double-decoding
  await client.uploadAsset(release.id, sampleFile, true);
  const confirmedEv = mock.state.events.find((ev) => ev.type === 'upload-confirmed');
  assert.equal(confirmedEv.querySig, 'abc+def&v=1');

  // 2. Cross-origin verify_url (both plain and percent-encoded) is blocked BEFORE sending Bearer token
  for (const mode of ['cross-origin', 'cross-origin-encoded']) {
    verifyMode = mode;
    await assert.rejects(
      client.uploadAsset(release.id, sampleFile, true),
      /Refusing to send CNB credentials to cross-origin verify_url/,
    );
    assert.equal(foreignHits, 0, `CNB_TOKEN must never be sent to foreign origin (${mode})`);
  }

  // 3. Same-origin verify_url returning 3xx redirect is aborted with redirect='error' before following
  verifyMode = 'redirect-to-foreign';
  await assert.rejects(client.uploadAsset(release.id, sampleFile, true));
  assert.equal(foreignHits, 0, 'redirect from verify_url must never be followed');
});

test('enforces apiTimeoutMs and uploadTimeoutMs via AbortSignal.timeout and destroys read stream on failure', async (t) => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'vivapad-cnb-timeout-'));
  let stallApi = true;
  let stallPut = false;

  const mock = await startMockCnbServer({
    uploadDelayMs: 0,
    async failHook({ req, pathname }) {
      if (stallApi && pathname.includes('/releases/tags/')) {
        await new Promise((resolve) => setTimeout(resolve, 180));
      }
      if (stallPut && req.method === 'PUT' && pathname.startsWith('/object-storage/')) {
        await new Promise((resolve) => setTimeout(resolve, 180));
      }
      return null;
    },
  });

  const origCreateReadStream = fs.createReadStream;
  const createdStreams = [];
  fs.createReadStream = function patchedCreateReadStream(...args) {
    const stream = origCreateReadStream.apply(this, args);
    createdStreams.push(stream);
    return stream;
  };

  t.after(async () => {
    fs.createReadStream = origCreateReadStream;
    await mock.close();
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  const sampleFile = path.join(tmp, 'large.bin');
  fs.writeFileSync(sampleFile, Buffer.alloc(16384, 0x5a));

  // 1. API timeout aborts stalled metadata request in ~40ms
  const fastApiClient = new CnbClient({
    apiBase: mock.baseUrl,
    repository: 'caichangqing1120/vivapad',
    token: 'cnb_test_secret',
    apiTimeoutMs: 35,
    uploadTimeoutMs: 500,
  });
  await assert.rejects(
    fastApiClient.ensureRelease('v1.1.5', { name: 'v1.1.5' }),
    (err) => err.name === 'TimeoutError' || /timeout|aborted/i.test(String(err)),
  );

  // 2a. Default in-memory Buffer upload (<= 128 MiB) avoids createReadStream/half-duplex flow stalls and still enforces uploadTimeoutMs
  stallApi = false;
  stallPut = true;
  const fastBufferClient = new CnbClient({
    apiBase: mock.baseUrl,
    repository: 'caichangqing1120/vivapad',
    token: 'cnb_test_secret',
    apiTimeoutMs: 500,
    uploadTimeoutMs: 35,
  });
  const release = await fastBufferClient.ensureRelease('v1.1.5', { name: 'v1.1.5' });
  createdStreams.length = 0;

  await assert.rejects(
    fastBufferClient.uploadAsset(release.id, sampleFile, true),
    (err) => err.name === 'TimeoutError' || /timeout|aborted/i.test(String(err)),
  );
  assert.equal(createdStreams.length, 0, 'files <= 128 MiB must upload directly from Buffer without createReadStream');

  // 2b. Oversized payloads (> inMemoryUploadMaxBytes) fall back to 4 MiB chunked stream and destroy it in finally
  const fastStreamClient = new CnbClient({
    apiBase: mock.baseUrl,
    repository: 'caichangqing1120/vivapad',
    token: 'cnb_test_secret',
    apiTimeoutMs: 500,
    uploadTimeoutMs: 35,
    inMemoryUploadMaxBytes: 4096,
  });
  await assert.rejects(
    fastStreamClient.uploadAsset(release.id, sampleFile, true),
    (err) => err.name === 'TimeoutError' || /timeout|aborted/i.test(String(err)),
  );
  assert.equal(createdStreams.length, 1);
  assert.equal(createdStreams[0].destroyed, true, 'uploadAsset finally block must destroy fallback read stream');
});

test('planUploadPhases and parseArgs validate flags, timeouts, and phase ordering', () => {
  const phases = planUploadPhases([
    '/rel/vivapad-1.1.5-windows-amd64-setup.exe',
    '/rel/latest.json',
    '/rel/install.ps1',
    '/rel/install.sh',
    '/rel/SHA256SUMS',
    '/rel/latest.json.sig',
  ]);
  assert.deepEqual(
    phases.phase1.map((p) => path.basename(p)),
    ['vivapad-1.1.5-windows-amd64-setup.exe', 'SHA256SUMS'],
  );
  assert.deepEqual(
    phases.phase2.map((p) => path.basename(p)),
    ['install.ps1', 'install.sh'],
  );
  assert.deepEqual(
    phases.phase3.map((p) => path.basename(p)),
    ['latest.json.sig', 'latest.json'],
  );

  assert.throws(() => parseArgs(['--github-release', 'r.json', '--assets-dir', 'd'], {}), /CNB_TOKEN is required/);
  assert.throws(() => parseArgs([], { CNB_TOKEN: 'tok' }), /Usage:/);

  const parsed = parseArgs(
    [
      '--github-release',
      'rel.json',
      '--assets-dir',
      'assets',
      '--make-latest',
      '--overwrite-existing',
      '--allow-missing-checksums',
    ],
    {
      CNB_TOKEN: 'tok_123',
      CNB_API_TIMEOUT_MS: '15000',
      CNB_UPLOAD_TIMEOUT_MS: '120000',
    },
  );
  assert.equal(parsed.repo, 'caichangqing1120/vivapad');
  assert.equal(parsed.apiBase, 'https://api.cnb.cool');
  assert.equal(parsed.concurrency, 3);
  assert.equal(parsed.makeLatest, true);
  assert.equal(parsed.overwrite, true);
  assert.equal(parsed.allowMissingChecksums, true);
  assert.equal(parsed.apiTimeoutMs, 15000);
  assert.equal(parsed.uploadTimeoutMs, 120000);
});
