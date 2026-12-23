import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { spawnSync } from 'node:child_process';

const script = readFileSync(new URL('../../get.sh', import.meta.url), 'utf8');
const selector = script.match(/^select_package\(\) \{[\s\S]*?^\}/m)?.[0];
assert.ok(selector);

function resolve(debian, kernel) {
  // Exercise just the production selector. Never run a host install here.
  return spawnSync('bash', ['-c', [
    'set -eu',
    'fail() { exit 17; }',
    selector,
    'select_package "$1" "$2"',
    'printf "%s %s" "$arch" "$digest"',
  ].join('\n'), 'select', debian, kernel], { encoding: 'utf8' });
}

test('bootstrap pairs the Debian ABI with a compatible kernel and release digest', () => {
  for (const [debian, kernel, expected] of [
    ['amd64', 'x86_64', 'amd64'],
    ['arm64', 'aarch64', 'arm64'],
    ['arm64', 'arm64', 'arm64'],
    ['armhf', 'armv7l', 'armv7'],
    ['armhf', 'aarch64', 'armv7'],
    ['armhf', 'armv8l', 'armv7'],
  ]) {
    const result = resolve(debian, kernel);
    assert.equal(result.status, 0, result.stderr);
    const [arch, digest] = result.stdout.split(' ');
    assert.equal(arch, expected);
    assert.match(digest, /^[0-9a-f]{64}$/);
    if (process.env.DUCKOS_ARCHIVE_SUMS) {
      const release = script.match(/\bversion=(v\d+\.\d+\.\d+)\b/)?.[1];
      assert.ok(release, 'bootstrap version');
      const file = 'duckos-' + release + '-linux-' + arch + '.tar.gz';
      const sums = readFileSync(process.env.DUCKOS_ARCHIVE_SUMS, 'utf8').split('\n');
      assert.ok(sums.includes(digest + '  ' + file), file);
    }
  }
});

test('unsupported platforms stop before download', () => {
  for (const [debian, kernel] of [['i386', 'x86_64'], ['armhf', 'armv6l'], ['amd64', 'aarch64'], ['', '']]) {
    assert.equal(resolve(debian, kernel).status, 17);
  }
});

test('help and invalid options never enter the installation flow', () => {
  for (const args of [['--help'], ['--typo'], ['--check', '--yes']]) {
    const result = spawnSync('bash', ['-s', '--', ...args], { input: script, encoding: 'utf8' });
    assert.equal(result.status, args[0] === '--help' ? 0 : 1);
    assert.doesNotMatch(result.stdout + result.stderr, /Downloading/);
  }
});

test('bootstrap waits for all services and sockets, even after API readiness', () => {
  const fn = script.match(/^finish_services\(\) \{[\s\S]*?^\}/m)?.[0];
  assert.ok(fn);
  // Stub the service manager, clock and sockets. Never start a host service.
  for (const mode of ['ready', 'inactive', 'missing']) {
    const run = spawnSync('bash', ['-c', [
      'set -eu',
      'fail() { echo "$*"; exit 17; }',
      'sleep() { SECONDS=100; }',
      'systemctl() { if [[ $1 == start ]]; then echo "$*"; return; fi; [[ $mode != inactive || $3 != duck-wg-launcher.service ]]; }',
      'test_socket() { [[ $mode != missing || $1 != *wg-launcher.sock ]]; }',
      fn.replace('[[ -S /run/duckos-agent/$socket.sock ]]', 'test_socket "$socket.sock"'),
      'mode=$1; SECONDS=0; finish_services',
    ].join('\n'), 'finish', mode], { encoding: 'utf8' });
    assert.equal(run.status, mode === 'ready' ? 0 : 17, run.stderr);
    assert.doesNotMatch(run.stdout, /start duck-/);
    if (mode === 'ready') assert.match(run.stdout, /DuckOS is ready/);
    else assert.match(run.stdout, /waiting for: .*wg-launcher/);
  }
});
