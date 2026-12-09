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
const MAX_ATTEMPTS = 4;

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

async function verifySha256SumsIfPresent(assetsDir) {
  const sumsPath = path.join(assetsDir, 'SHA256SUMS');
  if (!fs.existsSync(sumsPath)) {
    return 0;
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

class CnbClient {
  constructor({ apiBase = DEFAULT_API_BASE, repository = DEFAULT_REPOSITORY, token, fetchImpl = globalThis.fetch }) {
    if (!token) {
      throw new Error('CNB_TOKEN is required');
    }
    this.apiBase = String(apiBase).replace(/\/+$/, '');
    this.repository = repository;
    this.token = token;
    this.fetchImpl = fetchImpl;
  }

  async ensureRelease(tag, githubRelease, { makeLatest = false } = {}) {
    const metadata = {
      name: githubRelease.name || tag,
      body: githubRelease.body || '',
      prerelease: Boolean(githubRelease.isPrerelease),
      ...(makeLatest ? { make_latest: 'true' } : {}),
    };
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
    const uploadInit = {
      method: 'PUT',
      headers: {
        'Content-Type': 'application/octet-stream',
        'Content-Length': `${size}`,
      },
      body: size === 0 ? Buffer.alloc(0) : fs.createReadStream(filePath),
    };
    if (size > 0) {
      uploadInit.duplex = 'half';
    }
    const upload = await this.fetchImpl(target.upload_url, uploadInit);
    if (!upload.ok) {
      throw new Error(`CNB object upload failed with ${upload.status}: ${await upload.text()}`);
    }
    const verify = await this.fetchImpl(decodeURIComponent(target.verify_url), {
      method: 'POST',
      headers: this.headers(),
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
  for (let attempt = 1; attempt <= maxAttempts; attempt++) {
    try {
      logger.log(`${name}: uploading (attempt ${attempt}/${maxAttempts})`);
      await client.uploadAsset(releaseId, filePath, overwrite);
      logger.log(`${name}: uploaded`);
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
    githubRelease: '',
    assetsDir: '',
    repo: env.CNB_REPO || DEFAULT_REPOSITORY,
    overwrite: false,
    makeLatest: false,
  };
  for (let index = 0; index < argv.length; index++) {
    const arg = argv[index];
    if (arg === '--github-release') args.githubRelease = argv[++index] || '';
    else if (arg === '--assets-dir') args.assetsDir = argv[++index] || '';
    else if (arg === '--repo') args.repo = argv[++index] || '';
    else if (arg === '--overwrite-existing') args.overwrite = true;
    else if (arg === '--make-latest') args.makeLatest = true;
    else throw new Error(`Unknown argument: ${arg}`);
  }
  if (!args.token) {
    throw new Error('CNB_TOKEN is required');
  }
  if (!args.githubRelease || !args.assetsDir) {
    throw new Error(
      'Usage: node tools/github/sync-cnb-release.cjs --github-release <release.json> --assets-dir <dir> [--repo caichangqing1120/vivapad] [--make-latest] [--overwrite-existing]',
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
  retryBaseMs = DEFAULT_RETRY_BASE_MS,
  fetchImpl = globalThis.fetch,
  logger = console,
}) {
  const githubRelease = githubReleaseData || JSON.parse(fs.readFileSync(githubReleasePath, 'utf8'));
  const tag = githubRelease.tagName;
  if (!tag) {
    throw new Error('GitHub release JSON contains no tagName');
  }

  const verifiedCount = await verifySha256SumsIfPresent(assetsDir);
  if (verifiedCount > 0) {
    logger.log(`Verified ${verifiedCount} asset digest(s) against SHA256SUMS.`);
  }

  const client = new CnbClient({
    apiBase,
    repository: repo,
    token,
    fetchImpl,
  });
  const release = await client.ensureRelease(tag, githubRelease, { makeLatest });
  if (!release || !release.id) {
    throw new Error(`CNB release response for ${tag} is missing id`);
  }

  const mirrored = new Set((release.assets || []).map((asset) => asset.name));
  const local = localAssets(assetsDir);
  const toUpload = overwrite
    ? local
    : local.filter((filePath) => !mirrored.has(path.basename(filePath)));

  logger.log(
    `CNB release ${tag}: ${mirrored.size} asset(s) already on mirror, ${toUpload.length} to upload.`,
  );
  await mapWithConcurrency(toUpload, concurrency, (filePath) =>
    uploadWithRetry(client, release.id, filePath, overwrite, {
      baseDelayMs: retryBaseMs,
      logger,
    }),
  );

  return {
    tag,
    releaseId: release.id,
    verifiedCount,
    skippedCount: local.length - toUpload.length,
    uploaded: toUpload.map((filePath) => path.basename(filePath)),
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
    retryBaseMs: args.retryBaseMs,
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
  computeFileSha256,
  localAssets,
  mapWithConcurrency,
  parseArgs,
  parseSha256Sums,
  syncCnbRelease,
  uploadWithRetry,
  verifySha256SumsIfPresent,
};
