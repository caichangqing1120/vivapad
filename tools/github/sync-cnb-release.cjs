#!/usr/bin/env node
'use strict';

// Mirrors a published GitHub Release and all its assets to CNB Releases
// (https://cnb.cool/caichangqing1120/vivapad/-/releases). GitHub remains the
// source of record. Existing assets on CNB are skipped by default so reruns
// finish partial copies idempotently without re-uploading completed packages.

const crypto = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');

const DEFAULT_API_BASE = 'https://api.cnb.cool';
const DEFAULT_REPOSITORY = 'caichangqing1120/vivapad';
const DEFAULT_CONCURRENCY = 3;
const DEFAULT_RETRY_BASE_MS = 5000;
const DEFAULT_API_TIMEOUT_MS = 30_000;
const DEFAULT_UPLOAD_TIMEOUT_MS = 600_000;
const DEFAULT_IN_MEMORY_UPLOAD_MAX_BYTES = 128 * 1024 * 1024;
const STREAM_HIGH_WATER_MARK = 4 * 1024 * 1024;
const MAX_ATTEMPTS = 4;

function formatBytes(bytes) {
  if (bytes >= 1024 * 1024) {
    return `${(bytes / (1024 * 1024)).toFixed(1)} MiB`;
  }
  if (bytes >= 1024) {
    return `${(bytes / 1024).toFixed(1)} KiB`;
  }
  return `${bytes} B`;
}

const INSTALLER_ENTRY_NAMES = new Set(['install.sh', 'install.ps1']);
const FEED_SERIAL_ORDER = ['latest.json.sig', 'latest.json'];
const FEED_ENTRY_NAMES = new Set(FEED_SERIAL_ORDER);

function parseSha256Sums(content) {
  const sums = new Map();
  for (const rawLine of String(content).split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line) continue;
    const match = /^([0-9a-fA-F]{64})\s+\*?([^\s/\\]+)$/.exec(line);
    if (!match || match[2] === '.' || match[2] === '..') {
      throw new Error(`Invalid SHA256SUMS entry: ${line}`);
    }
    sums.set(match[2], match[1].toLowerCase());
  }
  return sums;
}

async function computeFileSha256(filePath) {
  const hash = crypto.createHash('sha256');
  for await (const chunk of fs.createReadStream(filePath)) {
    hash.update(chunk);
  }
  return hash.digest('hex');
}

async function verifySha256Sums(assetsDir, { allowMissing = false } = {}) {
  const sumsPath = path.join(assetsDir, 'SHA256SUMS');
  if (!fs.existsSync(sumsPath)) {
    if (allowMissing) {
      return 0;
    }
    throw new Error(
      'Missing required SHA256SUMS in assets directory (pass --allow-missing-checksums only for legacy archives without checksums)',
    );
  }
  const sums = parseSha256Sums(fs.readFileSync(sumsPath, 'utf8'));
  if (sums.size === 0) {
    throw new Error('SHA256SUMS exists but contains no checksum entries');
  }
  for (const [assetName, expectedSha] of sums.entries()) {
    const assetPath = path.join(assetsDir, assetName);
    if (!fs.existsSync(assetPath) || !fs.statSync(assetPath).isFile()) {
      throw new Error(`Missing asset listed in SHA256SUMS: ${assetName}`);
    }
    const actualSha = await computeFileSha256(assetPath);
    if (actualSha !== expectedSha) {
      throw new Error(`SHA-256 mismatch for ${assetName}: expected ${expectedSha}, got ${actualSha}`);
    }
  }
  return sums.size;
}

async function verifySha256SumsIfPresent(assetsDir) {
  return verifySha256Sums(assetsDir, { allowMissing: true });
}

class CnbClient {
  constructor({
    apiBase = DEFAULT_API_BASE,
    repository = DEFAULT_REPOSITORY,
    token,
    fetchImpl = globalThis.fetch,
    apiTimeoutMs = DEFAULT_API_TIMEOUT_MS,
    uploadTimeoutMs = DEFAULT_UPLOAD_TIMEOUT_MS,
    inMemoryUploadMaxBytes = DEFAULT_IN_MEMORY_UPLOAD_MAX_BYTES,
  }) {
    if (!token) {
      throw new Error('CNB_TOKEN is required');
    }
    if (!Number.isFinite(apiTimeoutMs) || apiTimeoutMs <= 0) {
      throw new Error('apiTimeoutMs must be a positive number');
    }
    if (!Number.isFinite(uploadTimeoutMs) || uploadTimeoutMs <= 0) {
      throw new Error('uploadTimeoutMs must be a positive number');
    }
    this.apiBase = String(apiBase).replace(/\/+$/, '');
    this.apiOrigin = new URL(this.apiBase).origin;
    this.repository = repository;
    this.token = token;
    this.fetchImpl = fetchImpl;
    this.apiTimeoutMs = apiTimeoutMs;
    this.uploadTimeoutMs = uploadTimeoutMs;
    this.inMemoryUploadMaxBytes = inMemoryUploadMaxBytes;
  }

  releaseMetadata(tag, githubRelease, makeLatest = false) {
    return {
      name: githubRelease.name || tag,
      body: githubRelease.body || '',
      prerelease: Boolean(githubRelease.isPrerelease),
      make_latest: makeLatest ? 'true' : 'false',
    };
  }

  async ensureRelease(tag, githubRelease) {
    // Always stage or update metadata with make_latest="false" prior to asset uploads
    // so an empty/partial release never hijacks CNB's latest alias and historical
    // backfills cannot accidentally become latest via server-side defaults.
    const metadata = this.releaseMetadata(tag, githubRelease, false);
    const existing = await this.request(
      'GET',
      `/${this.repository}/-/releases/tags/${encodeURIComponent(tag)}`,
      null,
      true,
    );
    if (!existing) {
      return this.request('POST', `/${this.repository}/-/releases`, {
        tag_name: tag,
        target_commitish: githubRelease.targetCommitish || '',
        ...metadata,
      });
    }
    await this.request('PATCH', `/${this.repository}/-/releases/${existing.id}`, metadata);
    return existing;
  }

  async promoteReleaseToLatest(releaseId, tag, githubRelease) {
    const metadata = this.releaseMetadata(tag, githubRelease, true);
    await this.request('PATCH', `/${this.repository}/-/releases/${releaseId}`, metadata);
  }

  resolveVerifyUrl(rawVerifyUrl) {
    const raw = String(rawVerifyUrl || '').trim();
    if (!raw) {
      throw new Error('CNB verify_url is empty');
    }
    const verifyUrl = /^https?:\/\//i.test(raw) ? raw : decodeURIComponent(raw);
    let parsed;
    try {
      parsed = new URL(verifyUrl);
    } catch {
      throw new Error(`Invalid CNB verify_url: ${raw}`);
    }
    if (parsed.origin !== this.apiOrigin) {
      throw new Error(
        `Refusing to send CNB credentials to cross-origin verify_url (${parsed.origin} !== ${this.apiOrigin})`,
      );
    }
    return verifyUrl;
  }

  async uploadAsset(releaseId, filePath, overwrite = false) {
    const size = fs.statSync(filePath).size;
    const assetName = path.basename(filePath);
    const target = await this.request(
      'POST',
      `/${this.repository}/-/releases/${releaseId}/asset-upload-url`,
      {
        asset_name: assetName,
        size,
        overwrite: Boolean(overwrite),
      },
    );
    if (!target || !target.upload_url || !target.verify_url) {
      throw new Error(`CNB asset-upload-url response missing upload_url or verify_url for ${assetName}`);
    }
    const verifyUrl = this.resolveVerifyUrl(target.verify_url);

    let stream = null;
    try {
      let body;
      if (size === 0) {
        body = Buffer.alloc(0);
      } else if (size <= this.inMemoryUploadMaxBytes) {
        body = await fs.promises.readFile(filePath);
      } else {
        stream = fs.createReadStream(filePath, { highWaterMark: STREAM_HIGH_WATER_MARK });
        body = stream;
      }
      const uploadInit = {
        method: 'PUT',
        headers: {
          'Content-Type': 'application/octet-stream',
          'Content-Length': `${size}`,
        },
        body,
        signal: AbortSignal.timeout(this.uploadTimeoutMs),
      };
      if (stream) {
        uploadInit.duplex = 'half';
      }
      const upload = await this.fetchImpl(target.upload_url, uploadInit);
      if (!upload.ok) {
        throw new Error(`CNB object upload failed with ${upload.status}: ${await upload.text()}`);
      }
    } finally {
      if (stream && !stream.destroyed) {
        stream.destroy();
      }
    }

    const verify = await this.fetchImpl(verifyUrl, {
      method: 'POST',
      headers: this.headers(),
      redirect: 'error',
      signal: AbortSignal.timeout(this.apiTimeoutMs),
    });
    if (!verify.ok) {
      throw new Error(`CNB upload confirmation failed with ${verify.status}: ${await verify.text()}`);
    }
  }

  async request(method, requestPath, body = null, allow404 = false) {
    const response = await this.fetchImpl(`${this.apiBase}${requestPath}`, {
      method,
      headers: this.headers(body !== null),
      body: body === null ? undefined : JSON.stringify(body),
      redirect: 'error',
      signal: AbortSignal.timeout(this.apiTimeoutMs),
    });
    if (allow404 && response.status === 404) {
      return null;
    }
    if (!response.ok) {
      throw new Error(`CNB API ${method} ${requestPath} failed with ${response.status}: ${await response.text()}`);
    }
    const text = await response.text();
    if (!text.trim()) {
      return null;
    }
    return JSON.parse(text);
  }

  headers(json = false) {
    return {
      Accept: 'application/vnd.cnb.api+json',
      Authorization: `Bearer ${this.token}`,
      ...(json ? { 'Content-Type': 'application/json' } : {}),
    };
  }
}

function localAssets(dir) {
  return fs
    .readdirSync(dir)
    .filter((name) => !name.startsWith('.'))
    .map((name) => path.join(dir, name))
    .filter((fullPath) => fs.statSync(fullPath).isFile())
    .sort((left, right) => {
      const diff = fs.statSync(right).size - fs.statSync(left).size;
      return diff !== 0 ? diff : path.basename(left).localeCompare(path.basename(right));
    });
}

function planUploadPhases(filePaths) {
  const phase1 = [];
  const phase2 = [];
  const feedByName = new Map();

  for (const filePath of filePaths) {
    const name = path.basename(filePath);
    if (FEED_ENTRY_NAMES.has(name)) {
      feedByName.set(name, filePath);
    } else if (INSTALLER_ENTRY_NAMES.has(name)) {
      phase2.push(filePath);
    } else {
      phase1.push(filePath);
    }
  }

  const phase3 = [];
  for (const feedName of FEED_SERIAL_ORDER) {
    const feedPath = feedByName.get(feedName);
    if (feedPath) {
      phase3.push(feedPath);
    }
  }

  return { phase1, phase2, phase3 };
}

async function mapWithConcurrency(items, concurrency, worker) {
  if (items.length === 0) return;
  let next = 0;
  async function run() {
    while (next < items.length) {
      const index = next++;
      await worker(items[index]);
    }
  }
  await Promise.all(Array.from({ length: Math.min(concurrency, items.length) }, run));
}

async function uploadWithRetry(client, releaseId, filePath, overwrite, options = {}) {
  const maxAttempts = options.maxAttempts ?? MAX_ATTEMPTS;
  const baseDelayMs = options.baseDelayMs ?? DEFAULT_RETRY_BASE_MS;
  const logger = options.logger ?? console;
  const name = path.basename(filePath);
  const size = fs.statSync(filePath).size;
  const sizeLabel = formatBytes(size);
  for (let attempt = 1; attempt <= maxAttempts; attempt++) {
    const startedAt = Date.now();
    try {
      logger.log(`${name}: uploading (${sizeLabel}, attempt ${attempt}/${maxAttempts})`);
      const attemptOverwrite = Boolean(overwrite || attempt > 1);
      await client.uploadAsset(releaseId, filePath, attemptOverwrite);
      const elapsedSec = ((Date.now() - startedAt) / 1000).toFixed(1);
      logger.log(`${name}: uploaded (${sizeLabel} in ${elapsedSec}s)`);
      return;
    } catch (error) {
      if (attempt === maxAttempts) {
        throw error;
      }
      const delay = (2 ** (attempt - 1)) * baseDelayMs;
      logger.warn(`${name}: ${error.message}; retrying in ${(delay / 1000).toFixed(2)}s`);
      await new Promise((resolve) => setTimeout(resolve, delay));
    }
  }
}

function parseArgs(argv, env = process.env) {
  const args = {
    token: env.CNB_TOKEN || '',
    apiBase: env.CNB_API_BASE || DEFAULT_API_BASE,
    concurrency: Number.parseInt(env.CNB_UPLOAD_CONCURRENCY || `${DEFAULT_CONCURRENCY}`, 10),
    retryBaseMs: Number.parseInt(env.CNB_RETRY_BASE_MS || `${DEFAULT_RETRY_BASE_MS}`, 10),
    apiTimeoutMs: Number.parseInt(env.CNB_API_TIMEOUT_MS || `${DEFAULT_API_TIMEOUT_MS}`, 10),
    uploadTimeoutMs: Number.parseInt(env.CNB_UPLOAD_TIMEOUT_MS || `${DEFAULT_UPLOAD_TIMEOUT_MS}`, 10),
    githubRelease: '',
    assetsDir: '',
    repo: env.CNB_REPO || DEFAULT_REPOSITORY,
    overwrite: false,
    makeLatest: false,
    allowMissingChecksums: false,
  };
  for (let index = 0; index < argv.length; index++) {
    const arg = argv[index];
    if (arg === '--github-release') args.githubRelease = argv[++index] || '';
    else if (arg === '--assets-dir') args.assetsDir = argv[++index] || '';
    else if (arg === '--repo') args.repo = argv[++index] || '';
    else if (arg === '--overwrite-existing') args.overwrite = true;
    else if (arg === '--make-latest') args.makeLatest = true;
    else if (arg === '--allow-missing-checksums') args.allowMissingChecksums = true;
    else throw new Error(`Unknown argument: ${arg}`);
  }
  if (!args.token) {
    throw new Error('CNB_TOKEN is required');
  }
  if (!args.githubRelease || !args.assetsDir) {
    throw new Error(
      'Usage: node tools/github/sync-cnb-release.cjs --github-release <release.json> --assets-dir <dir> [--repo caichangqing1120/vivapad] [--make-latest] [--overwrite-existing] [--allow-missing-checksums]',
    );
  }
  if (!/^[A-Za-z0-9_.-]+(?:\/[A-Za-z0-9_.-]+)+$/.test(args.repo)) {
    throw new Error(`Invalid CNB repository path: ${args.repo}`);
  }
  if (!Number.isInteger(args.concurrency) || args.concurrency < 1) {
    throw new Error('CNB_UPLOAD_CONCURRENCY must be a positive integer');
  }
  if (!Number.isInteger(args.retryBaseMs) || args.retryBaseMs < 0) {
    throw new Error('CNB_RETRY_BASE_MS must be a non-negative integer');
  }
  if (!Number.isInteger(args.apiTimeoutMs) || args.apiTimeoutMs < 1) {
    throw new Error('CNB_API_TIMEOUT_MS must be a positive integer');
  }
  if (!Number.isInteger(args.uploadTimeoutMs) || args.uploadTimeoutMs < 1) {
    throw new Error('CNB_UPLOAD_TIMEOUT_MS must be a positive integer');
  }
  return args;
}

async function syncCnbRelease({
  githubReleasePath,
  githubReleaseData,
  assetsDir,
  repo = DEFAULT_REPOSITORY,
  token,
  apiBase = DEFAULT_API_BASE,
  concurrency = DEFAULT_CONCURRENCY,
  makeLatest = false,
  overwrite = false,
  allowMissingChecksums = false,
  retryBaseMs = DEFAULT_RETRY_BASE_MS,
  apiTimeoutMs = DEFAULT_API_TIMEOUT_MS,
  uploadTimeoutMs = DEFAULT_UPLOAD_TIMEOUT_MS,
  fetchImpl = globalThis.fetch,
  logger = console,
}) {
  const githubRelease = githubReleaseData || JSON.parse(fs.readFileSync(githubReleasePath, 'utf8'));
  const tag = githubRelease.tagName;
  if (!tag) {
    throw new Error('GitHub release JSON contains no tagName');
  }

  // Versioned releases are immutable. The beta alias reuses the same asset names.
  if (tag === 'beta-channel') {
    if (!githubRelease.isPrerelease || makeLatest) {
      throw new Error('beta-channel must stay a prerelease outside the stable latest alias');
    }
    overwrite = true;
  }

  const verifiedCount = await verifySha256Sums(assetsDir, {
    allowMissing: allowMissingChecksums,
  });
  if (verifiedCount > 0) {
    logger.log(`Verified ${verifiedCount} asset digest(s) against SHA256SUMS.`);
  }

  const client = new CnbClient({
    apiBase,
    repository: repo,
    token,
    fetchImpl,
    apiTimeoutMs,
    uploadTimeoutMs,
  });
  const release = await client.ensureRelease(tag, githubRelease);
  if (!release || !release.id) {
    throw new Error(`CNB release response for ${tag} is missing id`);
  }

  const mirrored = new Set((release.assets || []).map((asset) => asset.name));
  const local = localAssets(assetsDir);
  const toUpload = overwrite
    ? local
    : local.filter((filePath) => !mirrored.has(path.basename(filePath)));

  const phases = planUploadPhases(toUpload);
  const orderedUploads = [...phases.phase1, ...phases.phase2, ...phases.phase3];

  logger.log(
    `CNB release ${tag} (Node ${process.version}, concurrency=${concurrency}): ` +
      `${mirrored.size} asset(s) already on mirror, ${orderedUploads.length} to upload ` +
      `(phase1=${phases.phase1.length}, phase2=${phases.phase2.length}, phase3=${phases.phase3.length}).`,
  );

  const confirmedUploads = new Set();
  const runUpload = async (filePath) => {
    await uploadWithRetry(client, release.id, filePath, overwrite, {
      baseDelayMs: retryBaseMs,
      logger,
    });
    confirmedUploads.add(path.basename(filePath));
  };

  // Phase 1: Binary packages, delta patches, checksums, release notes, and package manifests (largest-first)
  await mapWithConcurrency(phases.phase1, concurrency, runUpload);
  // Phase 2: One-line installer entrypoints (only after all referenced binary packages are ready)
  await mapWithConcurrency(phases.phase2, concurrency, runUpload);
  // Phase 3: Auto-update feed (strictly serial: latest.json.sig MUST be confirmed before latest.json)
  for (const feedPath of phases.phase3) {
    await runUpload(feedPath);
  }

  const missingAfterUpload = local
    .map((filePath) => path.basename(filePath))
    .filter((name) => !(confirmedUploads.has(name) || (!overwrite && mirrored.has(name))));
  if (missingAfterUpload.length > 0) {
    throw new Error(`Refusing to finalize CNB release ${tag}; missing asset(s): ${missingAfterUpload.join(', ')}`);
  }

  if (makeLatest) {
    await client.promoteReleaseToLatest(release.id, tag, githubRelease);
    logger.log(`CNB release ${tag}: atomically promoted to latest.`);
  }

  return {
    tag,
    releaseId: release.id,
    verifiedCount,
    skippedCount: local.length - orderedUploads.length,
    uploaded: orderedUploads.map((filePath) => path.basename(filePath)),
  };
}

async function main() {
  const args = parseArgs(process.argv.slice(2));
  await syncCnbRelease({
    githubReleasePath: args.githubRelease,
    assetsDir: args.assetsDir,
    repo: args.repo,
    token: args.token,
    apiBase: args.apiBase,
    concurrency: args.concurrency,
    makeLatest: args.makeLatest,
    overwrite: args.overwrite,
    allowMissingChecksums: args.allowMissingChecksums,
    retryBaseMs: args.retryBaseMs,
    apiTimeoutMs: args.apiTimeoutMs,
    uploadTimeoutMs: args.uploadTimeoutMs,
  });
}

if (require.main === module) {
  main().catch((error) => {
    console.error(error && error.message ? error.message : error);
    process.exitCode = 1;
  });
}

module.exports = {
  CnbClient,
  DEFAULT_API_TIMEOUT_MS,
  DEFAULT_IN_MEMORY_UPLOAD_MAX_BYTES,
  DEFAULT_UPLOAD_TIMEOUT_MS,
  STREAM_HIGH_WATER_MARK,
  computeFileSha256,
  formatBytes,
  localAssets,
  mapWithConcurrency,
  parseArgs,
  parseSha256Sums,
  planUploadPhases,
  syncCnbRelease,
  uploadWithRetry,
  verifySha256Sums,
  verifySha256SumsIfPresent,
};
