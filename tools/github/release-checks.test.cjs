'use strict';

const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const path = require('node:path');
const test = require('node:test');
const { verifyReleaseChecks } = require('./release-checks.cjs');

const repo = 'example/vivapad';
const sha = 'a'.repeat(40);
const workflows = {
  'ci.yml': ['CI'],
  'perf.yml': ['Perf (ubuntu-24.04)', 'Perf (macos-latest)', 'Perf (windows-latest)'],
  'npp-compat.yml': ['Windows Native Desktop Regression'],
  'package-check.yml': ['ubuntu-24.04', 'windows-latest', 'macos-15', 'macos-15-intel'].map(os => 'Package & Beta Delta (' + os + ')'),
};

function fixture() {
  const runs = {};
  const jobs = {};
  let id = 10;
  for (const [file, names] of Object.entries(workflows)) {
    const run = {
      id: ++id, run_number: 10, run_attempt: 1, path: '.github/workflows/' + file,
      head_repository: { full_name: repo }, head_branch: 'main', head_sha: sha,
      event: 'push', status: 'completed', conclusion: 'success',
    };
    runs[file] = [run];
    jobs[id] = names.map(name => ({ name, status: 'completed', conclusion: 'success' }));
  }
  jobs[runs['npp-compat.yml'][0].id].push({ name: 'Notepad++ Reference Compatibility (Manual / Frozen)', conclusion: 'skipped' });
  function api(endpoint) {
    const u = new URL('https://example.invalid/' + endpoint);
    assert.ok(u.pathname.startsWith('/repos/' + repo + '/actions/'));
    if (u.pathname.endsWith('/runs')) {
      assert.equal(u.searchParams.get('branch'), 'main');
      assert.equal(u.searchParams.get('head_sha'), sha);
      return runs[u.pathname.split('/').at(-2)];
    }
    const match = u.pathname.match(/\/runs\/(\d+)\/attempts\/(\d+)\/jobs$/);
    assert.ok(match, endpoint);
    if (match[2] === '2') return jobs[match[1]].slice(-1);
    return jobs[match[1]];
  }
  return { runs, jobs, check: () => verifyReleaseChecks(repo, sha, api) };
}

test('a successful main push covers every platform and the optional reference job may be skipped', () => {
  const f = fixture();
  assert.equal(f.check().length, 4);
});

test('one missing, canceled, unsuccessful or still-running workflow blocks a release', () => {
  for (const file of Object.keys(workflows)) {
    for (const change of [null, {status:'queued', conclusion:null}, {status:'in_progress'}, {conclusion:'failure'},
      {conclusion:'cancelled'}, {conclusion:'skipped'}, {event:'pull_request'}, {head_sha:'b'.repeat(40)},
      {head_branch:'other'}, {path:'.github/workflows/other.yml'}, {head_repository:{full_name:'fork/vivapad'}}]) {
      const f = fixture();
      if (!change) f.runs[file] = [];
      else Object.assign(f.runs[file][0], change);
      assert.throws(f.check, new RegExp(file));
    }
  }
});

test('an old pass cannot hide a failed desktop schedule or a pending rerun', () => {
  for (const event of ['schedule', 'workflow_dispatch', 'push']) {
    const f = fixture();
    const list = f.runs['npp-compat.yml'];
    list.push({ ...list[0], id: 44, run_number: 11, event, conclusion: 'failure' });
    assert.throws(f.check, /npp-compat/);
    list.reverse();
    Object.assign(list[0], { status: 'in_progress', conclusion: null, run_attempt: 2 });
    assert.throws(f.check, /npp-compat/);
  }
});

test('a successful manual comparison cannot replace a failed push against its real base', () => {
  const f = fixture();
  const list = f.runs['perf.yml'];
  list.unshift({ ...list[0], id: 111, run_number: 11, event: 'workflow_dispatch' });
  f.jobs[111] = f.jobs[list[1].id];
  list[1].conclusion = 'failure';
  assert.throws(f.check, /perf.yml/);
});

test('missing or skipped required jobs and API failures fail closed', () => {
  for (const [file, names] of Object.entries(workflows)) {
    for (const name of names) {
      const f = fixture();
      const list = f.jobs[f.runs[file][0].id];
      const job = list.find(x => x.name === name);
      job.conclusion = 'skipped';
      assert.throws(f.check, new RegExp(file));
      list.splice(list.indexOf(job), 1);
      assert.throws(f.check, new RegExp(file));
    }
  }
  assert.throws(() => verifyReleaseChecks(repo, sha, () => { throw Error('unavailable'); }), /unavailable/);
});

test('main produces the evidence and both stable release paths check it', () => {
  const read = file => readFileSync(path.join(__dirname, '../../.github/workflows', file), 'utf8');
  for (const file of Object.keys(workflows)) {
    const triggers = read(file).split('\npermissions:')[0];
    assert.match(triggers, /\n  push:\n    branches: \[main\]\n(?!    paths)/, file);
  }
  assert.match(read('npp-compat.yml'), /\n  pull_request:/);
  assert.match(read('npp-compat.yml'), /windows-npp-compat:[\s\S]*?if: github.event_name == 'workflow_dispatch'/);
  const release = read('release.yml');
  const verify = release.slice(release.indexOf('  verify:'), release.indexOf('  packages:'));
  assert.match(verify, /node tools\/github\/release-checks\.cjs/);
  assert.match(release, /packages:[\s\S]*?needs: \[verify\]/);
  const publish = release.slice(release.indexOf('  publish:'));
  assert.match(publish, /actions: read/);
  assert.match(publish, /node tools\/github\/release-checks\.cjs[\s\S]*gh release create/);
});

test('a partial rerun keeps successful platforms and rejects a new failure', () => {
  const f = fixture();
  const run = f.runs['perf.yml'][0];
  run.run_attempt = 2;
  assert.equal(f.check().length, 4);
  f.jobs[run.id].at(-1).conclusion = 'failure';
  assert.throws(f.check, /windows-latest/);
});

test('a fresh manual run cannot mask a failing scheduled native check', () => {
  const f = fixture();
  const list = f.runs['npp-compat.yml'];
  list.push({ ...list[0], id: 44, run_number: 11, event: 'schedule', conclusion: 'failure' });
  list.push({ ...list[0], id: 45, run_number: 12, event: 'workflow_dispatch' });
  f.jobs[45] = f.jobs[list[0].id];
  assert.throws(f.check, /npp-compat/);
  list.push({ ...list[0], id: 46, run_number: 13, event: 'schedule' });
  f.jobs[46] = f.jobs[list[0].id];
  assert.equal(f.check().length, 6);
});
