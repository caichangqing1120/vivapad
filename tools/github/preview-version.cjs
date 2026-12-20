#!/usr/bin/env node
'use strict';

// Single source of truth reader for the beta preview version defined in
// internal/buildinfo/preview.go. Derives app version, beta number, and Debian
// pre-release version (~betaN) for CI and release workflows.

const fs = require('node:fs');
const path = require('node:path');

const DEFAULT_PREVIEW_FILE = path.resolve(__dirname, '../../internal/buildinfo/preview.go');
const VERSION_ASSIGNMENT_RE = /^\s*Version\s*=\s*"([^"]+)"\s*$/gm;
const BETA_SEMVER_RE = /^(\d+\.\d+\.\d+)-beta\.([1-9]\d*)$/;

function parsePreviewVersionContent(content, sourceLabel = 'internal/buildinfo/preview.go') {
  const normalized = String(content).replace(/\r\n/g, '\n');
  const matches = [...normalized.matchAll(VERSION_ASSIGNMENT_RE)];
  if (matches.length !== 1) {
    throw new Error(
      `Expected exactly one Version assignment in ${sourceLabel}, found ${matches.length}`,
    );
  }
  const previewVersion = matches[0][1];
  const parsed = BETA_SEMVER_RE.exec(previewVersion);
  if (!parsed) {
    throw new Error(
      `Invalid beta preview version in ${sourceLabel}: ${previewVersion} (expected X.Y.Z-beta.N)`,
    );
  }
  const appVersion = parsed[1];
  const betaNumber = Number.parseInt(parsed[2], 10);
  const debVersion = `${appVersion}~beta${betaNumber}`;
  return {
    previewVersion,
    appVersion,
    betaNumber,
    debVersion,
  };
}

function readPreviewVersion(filePath = DEFAULT_PREVIEW_FILE) {
  const content = fs.readFileSync(filePath, 'utf8');
  return parsePreviewVersionContent(content, filePath);
}

function formatGitHubEnv(info) {
  return [
    `PREVIEW_VERSION=${info.previewVersion}`,
    `BETA_VERSION=${info.previewVersion}`,
    `APP_VERSION=${info.appVersion}`,
    `BETA_NUMBER=${info.betaNumber}`,
    `DEB_PREVIEW_VERSION=${info.debVersion}`,
  ].join('\n') + '\n';
}

function main(argv = process.argv.slice(2)) {
  let filePath = DEFAULT_PREVIEW_FILE;
  let githubEnv = false;
  let field = '';

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === '--file') {
      filePath = argv[++i] || '';
      if (!filePath) throw new Error('--file requires a path');
    } else if (arg === '--github-env') {
      githubEnv = true;
    } else if (arg === '--field') {
      field = argv[++i] || '';
      if (!field) throw new Error('--field requires a value');
    } else {
      throw new Error(`Unknown argument: ${arg}`);
    }
  }

  const info = readPreviewVersion(filePath);
  if (githubEnv) {
    process.stdout.write(formatGitHubEnv(info));
    return;
  }
  if (field) {
    const byField = {
      preview: info.previewVersion,
      app: info.appVersion,
      'beta-number': String(info.betaNumber),
      deb: info.debVersion,
    };
    if (!Object.prototype.hasOwnProperty.call(byField, field)) {
      throw new Error(`Unknown field: ${field} (expected preview, app, beta-number, or deb)`);
    }
    process.stdout.write(`${byField[field]}\n`);
    return;
  }
  process.stdout.write(`${JSON.stringify(info)}\n`);
}

if (require.main === module) {
  try {
    main();
  } catch (error) {
    console.error(error && error.message ? error.message : String(error));
    process.exitCode = 1;
  }
}

module.exports = {
  DEFAULT_PREVIEW_FILE,
  formatGitHubEnv,
  parsePreviewVersionContent,
  readPreviewVersion,
};
