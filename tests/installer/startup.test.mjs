import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { spawnSync } from 'node:child_process';

const text = name => readFileSync(new URL('../../' + name, import.meta.url), 'utf8');
const installer = text('scripts/install.sh');
const unit = name => text('packaging/systemd/duck-' + name + '.service');

test('systemd prepares the shared directory before it starts WireGuard', () => {
  const agent = unit('agent');
  const wg = unit('wg-launcher');
  assert.match(agent, /^RuntimeDirectory=duckos-agent$/m);
  assert.match(agent, /^ExecStartPre=\/opt\/duckos\/current\/bin\/duck-agent --prepare-runtime$/m);
  assert.match(wg, /^After=duck-agent.service$/m);
  assert.match(wg, /^ReadWritePaths=.* \/run\/duckos-agent\/secret$/m);
  assert.doesNotMatch(wg, /^RuntimeDirectory=duckos-agent/m);
  assert.match(text('cmd/duck-agent/main.go'), /flag.Bool\("prepare-runtime"/);
});

test('direct installation starts all launchers before readiness, cleans up failures', () => {
  for (const name of ['route', 'tc', 'link']) {
    const service = 'duck-' + name + '-launcher.service';
    const line = installer.split('\n').find(l => l.startsWith('systemctl start ') && l.includes(service));
    assert.ok(line, 'start ' + service);
    assert.ok(installer.indexOf(line) < installer.indexOf('ready=false'));
    for (const action of ['stop', 'disable']) {
      assert.ok(installer.split('\n').some(l => l.includes('systemctl ' + action + ' ') && l.includes(service)));
    }
  }
  assert.match(installer, /if services_ready &&\s+authenticated_probe/);
});

test('direct readiness rejects each missing service or socket independently', () => {
  const fn = installer.match(/^services_ready\(\) \{[\s\S]*?^\}/m)?.[0];
  assert.ok(fn);
  const script = [
    'set -eu',
    'systemctl() { [[ $1 == is-active && $2 == --quiet && $3 != "$missing" ]]; }',
    'socket_ready() { [[ $1 != "$missing" ]]; }',
    fn.replace('[[ -S /run/duckos-agent/$socket.sock ]]', 'socket_ready "$socket.sock"'),
    'missing=; services_ready || exit 10',
    'for missing in duck-api.service duck-agent.service duck-{frr,wg,nft,route,tc,link}-launcher.service {frr,wg,nft,route,tc,brport}-launcher.sock; do',
    '  if services_ready; then echo "$missing"; exit 11; fi',
    'done',
  ].join('\n');
  const result = spawnSync('bash', ['-c', script], { encoding: 'utf8' });
  assert.equal(result.status, 0, result.stdout + result.stderr);
});
