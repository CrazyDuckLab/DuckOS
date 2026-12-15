import test from 'node:test';
import assert from 'node:assert/strict';
import { promises as fs } from 'node:fs';
import path from 'node:path';
import os from 'node:os';
import { createHash } from 'node:crypto';
import { spawnSync } from 'node:child_process';

for (const [arch, name] of Object.entries({amd64: 'Xray-linux-64', arm64: 'Xray-linux-arm64-v8a', armv7: 'Xray-linux-arm32-v7a'})) {
  test(`offline Xray ${arch}: pin, license, version and manifest`, async (t) => {
    const root = await fs.mkdtemp(path.join(os.tmpdir(), 'duckos-offline-xray-'));
    t.after(() => fs.rm(root, {recursive: true, force: true}));
    const scripts = path.join(root, 'scripts');
    const source = path.join(root, 'source');
    const destination = path.join(root, `duckos-linux-${arch}`);
    for (const directory of [scripts, source, destination]) await fs.mkdir(directory);
    const bytes = Buffer.from(`synthetic-test-only-xray-${arch}`);
    const digest = createHash('sha256').update(bytes).digest('hex');
    await fs.copyFile('scripts/stage_xray.sh', path.join(scripts, 'stage_xray.sh'));
    const installer = (await fs.readFile('scripts/install.sh', 'utf8')).replace(
      new RegExp(`${arch}:${name}:[0-9a-f]{64}`, 'g'), `${arch}:${name}:${digest}`,
    );
    await fs.writeFile(path.join(scripts, 'install.sh'), installer);
    await fs.writeFile(path.join(source, name), bytes);
    await fs.writeFile(path.join(source, 'XRAY_CORE_LICENSE'), 'synthetic license fixture');
    await fs.writeFile(path.join(source, 'XRAY_CORE_VERSION'), '26.3.27\n');
    const run = () => spawnSync('bash', [path.join(scripts, 'stage_xray.sh'), destination], {
      encoding: 'utf8', env: {...process.env, XRAY_CORE_STAGE_DIR: source, XRAY_CORE_VERSION: '26.3.27'},
    });
    const valid = run();
    assert.equal(valid.status, 0, valid.stderr);
    assert.equal(await fs.readFile(path.join(destination, 'xray-core/XRAY_CORE_SHA256SUMS'), 'utf8'), `${digest}  ${name}\n`);
    await fs.appendFile(path.join(source, name), 'tampered');
    const tampered = run();
    assert.notEqual(tampered.status, 0); assert.match(tampered.stderr, /pin mismatch/);
    await fs.writeFile(path.join(source, name), bytes);
    await fs.writeFile(path.join(source, 'XRAY_CORE_VERSION'), 'different\n');
    assert.notEqual(run().status, 0);
    await fs.writeFile(path.join(source, 'XRAY_CORE_VERSION'), '26.3.27\n');
    await fs.rm(path.join(source, 'XRAY_CORE_LICENSE'));
    assert.notEqual(run().status, 0);
  });
}
