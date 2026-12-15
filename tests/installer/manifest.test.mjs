// manifest.test.mjs: CA-003 — the producer's integrity manifest must
// cover every payload file of every supported artifact with digests
// that verify. Requires a freshly built dist (bash scripts/build.sh
// all), the same build prerequisite the installer suite documents.
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { promises as fs } from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');

for (const arch of ['amd64', 'arm64', 'armv7']) {
  test(`SHA256SUMS covers the whole ${arch} payload and verifies`, async () => {
    const artifact = path.join(root, 'dist', `duckos-linux-${arch}`);
    const manifest = await fs.readFile(path.join(artifact, 'SHA256SUMS'), 'utf8');
    const listed = new Map();
    for (const line of manifest.split('\n')) {
      if (line === '') continue;
      assert.match(line, /^[0-9a-f]{64}  [^\n]+$/);
      const digest = line.slice(0, 64);
      const rel = line.slice(66);
      assert.ok(!rel.startsWith('/') && !rel.includes('../') && !rel.includes('//'), `unsafe manifest path ${rel}`);
      assert.ok(!listed.has(rel), `duplicate manifest path ${rel}`);
      listed.set(rel, digest);
    }
    assert.ok(listed.size > 0, 'the manifest must list the payload');
    assert.ok(!listed.has('SHA256SUMS'), 'SHA256SUMS must not hash itself');

    // Every regular file in the artifact is listed, and every listed
    // digest matches the bytes on disk.
    const walk = async (dir) => {
      for (const entry of await fs.readdir(dir, { withFileTypes: true })) {
        const full = path.join(dir, entry.name);
        if (entry.isDirectory()) {
          await walk(full);
          continue;
        }
        const rel = path.relative(artifact, full).split(path.sep).join('/');
        if (rel === 'SHA256SUMS') continue;
        const actual = createHash('sha256').update(await fs.readFile(full)).digest('hex');
        assert.equal(listed.get(rel), actual, `digest mismatch for ${rel}`);
        listed.delete(rel);
      }
    };
    await walk(artifact);
    assert.deepEqual([...listed.keys()], [], 'every artifact file must be listed in SHA256SUMS');
  });
}
