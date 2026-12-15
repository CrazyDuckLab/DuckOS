// manifest.mjs: writes BUILD-INFO.json and the full SHA256SUMS
// integrity manifest into a staged artifact (CA-003). The producer
// emits exactly the manifest the installer's verify_artifact requires:
// every payload file listed with its SHA-256 digest, canonical safe
// relative paths, no self-entry, sorted output for determinism. The Go
// version is passed in by build.sh from the live toolchain — the file
// must never claim a compiler version it was not built with.
import { createHash } from 'node:crypto';
import { readdir, readFile, writeFile } from 'node:fs/promises';
import { join, relative, sep } from 'node:path';

const [dir, version, commit, dirty, arch, epoch, goVersion] = process.argv.slice(2);
if (!dir || !version || !commit || !dirty || !arch || !epoch || !goVersion) {
  console.error('usage: manifest.mjs <dir> <version> <commit> <dirty> <arch> <epoch> <goVersion>');
  process.exit(1);
}
await writeFile(join(dir, 'BUILD-INFO.json'), JSON.stringify({ version, commit, dirty: dirty === 'true', target: `linux/${arch}`, goVersion, nodeVersion: process.version, sourceDateEpoch: Number(epoch), kind: version.startsWith('v') ? (version.includes('-') ? 'prerelease' : 'release') : 'internal-development' }, null, 2) + '\n');

// Walk the staged tree and reject anything the installer refuses
// anyway: symlinks and special files must never enter an artifact.
async function collect(dir, root, out) {
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    const full = join(dir, entry.name);
    if (entry.isSymbolicLink()) throw new Error(`symlink in artifact: ${full}`);
    if (entry.isDirectory()) {
      await collect(full, root, out);
    } else if (entry.isFile()) {
      out.push(full);
    } else {
      throw new Error(`special file in artifact: ${full}`);
    }
  }
}
const files = [];
await collect(dir, dir, files);
const lines = [];
for (const full of files.sort()) {
  const rel = relative(dir, full).split(sep).join('/');
  if (rel === 'SHA256SUMS') continue; // no self-entry, no circular hash
  // Defense in depth: macOS Finder / AppleDouble metadata must never
  // enter the manifest, even when a previous build step leaked it
  // into the payload (a tar packed on Darwin would otherwise smuggle
  // it through and the installer would refuse the artifact as an
  // unlisted file).
  const base = rel.split('/').pop();
  if (base === '.DS_Store' || base.startsWith('._')) continue;
  // The same canonical-path rule verify_artifact applies: a manifest
  // path must be safe, or the artifact is malformed by construction.
  if (!/^[A-Za-z0-9][A-Za-z0-9._/-]*$/.test(rel) || rel.includes('//') || rel.includes('/../') || rel.includes('/./')) {
    throw new Error(`unsafe artifact path: ${rel}`);
  }
  const digest = createHash('sha256').update(await readFile(full)).digest('hex');
  lines.push(`${digest}  ${rel}`);
}
lines.sort();
if (lines.length > 512) {
  throw new Error(`artifact carries too many files for the manifest: ${lines.length}`);
}
await writeFile(join(dir, 'SHA256SUMS'), lines.join('\n') + '\n');
