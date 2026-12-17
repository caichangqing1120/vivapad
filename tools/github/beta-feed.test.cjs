const assert = require('node:assert/strict');
const test = require('node:test');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const root = path.resolve(__dirname, '../..');

test('beta feed is signed for beta without changing the stable feed contract', (t) => {
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), 'vivapad-beta-feed-'));
  t.after(() => fs.rmSync(directory, { recursive: true, force: true }));
  const privatePath = path.join(directory, 'update.key');
  const publicPath = path.join(directory, 'update.pub');
  const generated = spawnSync('go', ['tool', 'viva', 'update-keygen', '-private', privatePath, '-public', publicPath], { cwd: root, encoding: 'utf8' });
  assert.equal(generated.status, 0, generated.stderr);
  const environment = {
    ...process.env,
    VIVA_UPDATE_KEY: fs.readFileSync(privatePath, 'utf8').trim(),
    VIVAPAD_UPDATE_PUBLIC_KEY: fs.readFileSync(publicPath, 'utf8').trim(),
  };

  for (const [version, channel] of [['0.1.0-beta.2', 'beta'], ['0.1.0', 'stable']]) {
    const release = path.join(directory, channel);
    fs.mkdirSync(release);
    const notes = '# VivaPad ' + version + '\n\n## 中文\n- 自动保存\n\n## English\n- Autosave\n';
    fs.writeFileSync(path.join(release, 'release-notes.md'), notes);
    fs.writeFileSync(path.join(release, `vivapad-${version}-linux-amd64.tar.gz`), 'fixture archive');
    const result = spawnSync('bash', [path.join(root, 'scripts/build-update-feed.sh'), release, version, 'https://example.invalid/preview'], {
      cwd: root, encoding: 'utf8', env: { ...environment, VIVAPAD_UPDATE_CHANNEL: channel },
    });
    assert.equal(result.status, 0, `${channel}: ${result.stdout}\n${result.stderr}`);
    const feed = JSON.parse(fs.readFileSync(path.join(release, 'latest.json'), 'utf8'));
    assert.equal(feed.channel, channel);
    assert.equal(feed.latest.version, version);
    assert.equal(feed.latest.notes_url, 'https://example.invalid/preview/release-notes.md');
    assert.equal(fs.readFileSync(path.join(release, 'release-notes.md'), 'utf8'), notes);
    assert.equal(feed.latest.assets.length, 1);
    assert.ok(fs.existsSync(path.join(release, 'latest.json.sig')));
  }
});
