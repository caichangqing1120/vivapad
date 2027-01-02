'use strict';

const { execFileSync } = require('node:child_process');

// The normal main push establishes the baseline. A manual A/B with an
// arbitrary base cannot replace it. A later desktop run can expose a failure
// even if the original push passed.
const gates = {
  'ci.yml': ['CI'],
  'perf.yml': ['Perf (ubuntu-24.04)', 'Perf (macos-latest)', 'Perf (windows-latest)'],
  'npp-compat.yml': ['Windows Native Desktop Regression'],
  'package-check.yml': ['ubuntu-24.04', 'windows-latest', 'macos-15', 'macos-15-intel']
    .map(os => 'Package & Beta Delta (' + os + ')'),
};

function readPages(endpoint) {
  const data = execFileSync('gh', ['api', '--paginate', '--slurp', endpoint], {
    encoding: 'utf8', maxBuffer: 16 * 1024 * 1024,
  });
  const field = endpoint.includes('/jobs?') ? 'jobs' : 'workflow_runs';
  return JSON.parse(data).flatMap(page => page[field]);
}

function verifyReleaseChecks(repo, sha, api = readPages) {
  if (!repo || !/^[0-9a-f]{40}$/.test(sha)) throw Error('Missing release repository or commit');
  const root = 'repos/' + repo + '/actions';
  const evidence = [];
  for (const [file, names] of Object.entries(gates)) {
    const runs = api(root + '/workflows/' + file + '/runs?branch=main&head_sha=' + sha + '&per_page=100')
      .filter(run => run.head_sha === sha && run.head_branch === 'main' &&
        run.head_repository?.full_name === repo && run.path === '.github/workflows/' + file &&
        ['push', 'schedule', 'workflow_dispatch'].includes(run.event))
      .sort((a, b) => b.run_number - a.run_number);
    // Evaluate each trigger separately. A manual run with different inputs
    // cannot supersede a native schedule or the normal push comparison.
    if (!runs.some(run => run.event === 'push')) throw Error(file + ' has no main push for ' + sha);
    const seen = new Set();
    for (const run of runs) {
      if (seen.has(run.event)) continue;
      seen.add(run.event);
      const label = file + ' run ' + run.id + ' attempt ' + run.run_attempt;
      if (run.status !== 'completed' || run.conclusion !== 'success') {
        throw Error(label + ' is ' + (run.conclusion || run.status) + ' for ' + sha);
      }
      // A partial rerun may omit successful jobs. Only look back for jobs
      // absent from newer attempts of this same run, never for a better result.
      const missing = new Set(names);
      for (let attempt = run.run_attempt; attempt > 0 && missing.size; attempt--) {
        const jobs = api(root + '/runs/' + run.id + '/attempts/' + attempt + '/jobs?per_page=100');
        for (const job of jobs) {
          if (!missing.has(job.name)) continue;
          if (job.status !== 'completed' || job.conclusion !== 'success') {
            throw Error(label + ' requires a successful ' + job.name);
          }
          missing.delete(job.name);
        }
      }
      if (missing.size) throw Error(label + ' missing ' + [...missing].join(', '));
      evidence.push(label);
    }
  }
  return evidence;
}

if (require.main === module) {
  const { GITHUB_REPOSITORY, GITHUB_SHA } = process.env;
  const verified = verifyReleaseChecks(GITHUB_REPOSITORY, GITHUB_SHA);
  console.log('Verified main at ' + GITHUB_SHA + '\n' + verified.join('\n'));
}

module.exports = { verifyReleaseChecks };
