'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const test = require('node:test');

const {
  formatGitHubEnv,
  parsePreviewVersionContent,
  readPreviewVersion,
} = require('./preview-version.cjs');

const repoRoot = path.resolve(__dirname, '../..');

test('readPreviewVersion reads internal/buildinfo/preview.go and derives Debian ~betaN version', () => {
  const info = readPreviewVersion();
  assert.match(info.previewVersion, /^\d+\.\d+\.\d+-beta\.[1-9]\d*$/);
  assert.equal(info.previewVersion, `${info.appVersion}-beta.${info.betaNumber}`);
  assert.equal(info.debVersion, `${info.appVersion}~beta${info.betaNumber}`);

  const envBlock = formatGitHubEnv(info);
  assert.match(envBlock, new RegExp(`^PREVIEW_VERSION=${info.previewVersion}$`, 'm'));
  assert.match(envBlock, new RegExp(`^BETA_VERSION=${info.previewVersion}$`, 'm'));
  assert.match(envBlock, new RegExp(`^APP_VERSION=${info.appVersion}$`, 'm'));
  assert.match(envBlock, new RegExp(`^BETA_NUMBER=${info.betaNumber}$`, 'm'));
  assert.match(envBlock, new RegExp(`^DEB_PREVIEW_VERSION=${info.debVersion}$`, 'm'));
});

test('parsePreviewVersionContent handles CRLF and rejects malformed or duplicate Version lines', () => {
  const parsed = parsePreviewVersionContent(
    '//go:build vivapad_preview\r\npackage buildinfo\r\nfunc init() {\r\n\tVersion = "2.4.0-beta.12"\r\n}\r\n',
  );
  assert.deepEqual(parsed, {
    previewVersion: '2.4.0-beta.12',
    appVersion: '2.4.0',
    betaNumber: 12,
    debVersion: '2.4.0~beta12',
  });

  assert.throws(() => parsePreviewVersionContent('package buildinfo\n'), /Expected exactly one/);
  assert.throws(
    () => parsePreviewVersionContent('Version = "1.2.0-beta.1"\nVersion = "1.2.0-beta.2"\n'),
    /Expected exactly one/,
  );
  assert.throws(() => parsePreviewVersionContent('Version = "1.2.0"\n'), /Invalid beta preview version/);
  assert.throws(() => parsePreviewVersionContent('Version = "1.2.0-beta.0"\n'), /Invalid beta preview version/);
});

test('package-check.yml and beta-preview.yml derive beta versions from preview.go without hardcoding', () => {
  const pkgCheck = fs.readFileSync(path.join(repoRoot, '.github/workflows/package-check.yml'), 'utf8');
  const betaPreview = fs.readFileSync(path.join(repoRoot, '.github/workflows/beta-preview.yml'), 'utf8');

  assert.doesNotMatch(pkgCheck, /^\s*PREVIEW_VERSION:/m);
  assert.doesNotMatch(pkgCheck, /1\.2\.0~beta/);
  assert.match(pkgCheck, /node tools\/github\/preview-version\.cjs --github-env/);

  assert.doesNotMatch(betaPreview, /^\s*BETA_VERSION:/m);
  assert.match(betaPreview, /node tools\/github\/preview-version\.cjs --github-env/);
});

test('release.yml keeps group-announcement.txt out of release assets and never re-enables --require-soak', () => {
  const releaseYml = fs.readFileSync(path.join(repoRoot, '.github/workflows/release.yml'), 'utf8');
  assert.doesNotMatch(releaseYml, /--require-soak/);
  assert.doesNotMatch(releaseYml, /build\/release\/current\/group-announcement\.txt/);
  assert.match(releaseYml, /GITHUB_STEP_SUMMARY/);
});
