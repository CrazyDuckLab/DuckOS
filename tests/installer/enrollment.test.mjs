import test from 'node:test';
import assert from 'node:assert/strict';
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { spawnSync } from 'node:child_process';

const text = name => readFileSync(new URL('../../' + name, import.meta.url), 'utf8');
const installer = text('scripts/install.sh');
const bootstrap = text('get.sh');
const preflight = installer.match(/^network_enrollment\(\) \{[\s\S]*?^enroll_payload=\$\(network_enrollment\).*$/m)?.[0];
const guard = bootstrap.match(/^require_network_interface\(\) \{[\s\S]*?^\}$/m)?.[0];
assert.ok(preflight && guard);

const lo = { ifname: 'lo', link_type: 'loopback', address: '00:00:00:00:00:00' };
const nic = { ifname: 'enp1s0', link_type: 'ether', address: '52:54:00:AA:BB:01' };
const excluded = [
  lo,
  { ...nic, ifname: 'ducklab-1' },
  { ...nic, ifname: 'eth8', address: '00:00:00:00:00:00' },
  { ...nic, ifname: 'eth9', address: '01:00:5e:00:00:01' },
];

function tempDir(t) {
  const dir = mkdtempSync(join(tmpdir(), 'duckos-links-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  return dir;
}

// Run only the production read-only probe, replacing ip and the DHCP lease directory.
function inspect(rows, status = 0, leases = '/dev/null') {
  return spawnSync('bash', ['-c', [
    'set -euo pipefail',
    'fail() { echo "$*" >&2; exit 17; }',
    'ip() { [[ "$*" == "-j link show" ]] || return 1; cat; return "$ip_status"; }',
    'ip_status=$1; export LEASES=$2',
    preflight.replace('"/var/lib/dhcpcd"', 'os.environ["LEASES"]'),
    'printf "%s" "$enroll_payload"',
  ].join('\n'), 'probe', String(status), leases], {
    input: typeof rows === 'string' ? rows : JSON.stringify(rows), encoding: 'utf8',
  });
}

test('direct installation refuses empty, loopback-only and excluded links before --check succeeds', () => {
  assert.ok(installer.indexOf(preflight) < installer.indexOf('if [[ "$mode" == check ]]; then'));
  assert.ok(installer.indexOf(preflight) < installer.indexOf('agent_attempted=false'));
  for (const links of [[], [lo], excluded, [{ ...nic, link_type: 'loopback' }]]) {
    const result = inspect(links);
    assert.equal(result.status, 17, result.stderr);
    assert.match(result.stderr, /No eligible network interface/);
    assert.equal(result.stdout, '');
  }
});

test('direct installation refuses failed discovery, malformed JSON and ambiguous bindings', () => {
  for (const result of [
    inspect([nic], 1), inspect('{'), inspect({}),
    inspect([nic, { ...nic, ifname: 'eth1' }]),
    inspect([nic, { ...nic, address: '52:54:00:aa:bb:02' }]),
    inspect(Array.from({ length: 65 }, (_, i) => ({
      ifname: 'eth' + i, address: '52:54:00:aa:bb:' + i.toString(16).padStart(2, '0'),
    }))),
  ]) {
    assert.equal(result.status, 17, result.stderr);
    assert.equal(result.stdout, '');
  }
});

test('enrollment keeps every eligible link and preserves an existing dhcpcd lease', t => {
  const leases = tempDir(t);
  writeFileSync(join(leases, 'enp1s0.lease'), '');
  const result = inspect([...excluded, nic, { ifname: 'eth1', address: '02:00:00:00:00:01' }], 0, leases);
  assert.equal(result.status, 0, result.stderr);
  const doc = JSON.parse(result.stdout);
  assert.equal(doc.version, 1);
  assert.match(doc.createdAt, /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$/);
  assert.deepEqual(doc.physical, [
    { id: 'enp1s0', name: 'enp1s0', mac: '52:54:00:aa:bb:01', externallyManaged: true },
    { id: 'eth1', name: 'eth1', mac: '02:00:00:00:00:01' },
  ]);
});

test('bootstrap checks for an eligible adapter before downloading or installing packages', t => {
  assert.match(bootstrap, /^fresh_host\(\) \{[^}]*?\n  require_network_interface\n/m);
  const preflightIndex = bootstrap.indexOf('\n    fresh_host\n');
  assert.ok(preflightIndex >= 0);
  assert.ok(preflightIndex < bootstrap.indexOf('  curl -q '));
  assert.ok(preflightIndex < bootstrap.indexOf('    apt-get update'));
  for (const links of [[], [lo], excluded, [lo, nic]]) {
    const dir = tempDir(t);
    for (const { ifname, address } of links) {
      mkdirSync(join(dir, ifname));
      writeFileSync(join(dir, ifname, 'address'), address + '\n');
    }
    const result = spawnSync('bash', ['-c', [
      'set -euo pipefail',
      'fail() { echo "$*" >&2; exit 17; }',
      guard.replace('/sys/class/net/', '"$1"/'),
      'require_network_interface "$1"',
    ].join('\n'), 'probe', dir], { encoding: 'utf8' });
    assert.equal(result.status, links.includes(nic) ? 0 : 17, result.stderr);
    if (!links.includes(nic)) assert.match(result.stderr, /No eligible network interface/);
  }
});
