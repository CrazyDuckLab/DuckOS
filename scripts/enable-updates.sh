#!/usr/bin/env bash
# One-time enrollment of a fresh DuckOS installation. Obtain this script from
# a trusted source independently of the .duck package it authenticates.
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin LC_ALL=C
umask 077
PUBLIC_KEY=d78daada2b0d3fb1dd652a75e86b7b1e1a26cd153f76861c28af57701aebb181

if [[ $# != 1 || $1 == --help || $1 == -h ]]; then
  echo 'Usage: sudo bash enable-updates.sh /path/to/duckos-v1.0.3-linux-amd64.duck'
  [[ $# == 1 ]] && exit 0
  exit 2
fi
[[ $EUID == 0 ]] || { echo 'Run as root on the installed DuckOS host.' >&2; exit 1; }
exec env -i PATH="$PATH" LC_ALL=C GOMEMLIMIT=192MiB python3 -I -S - "$PUBLIC_KEY" "$1" <<'PY'
import fcntl
import hashlib
import http.client
import json
import os
from pathlib import Path
import re
import socket
import stat
import struct
import subprocess
import sys
import tarfile
import tempfile
import time

ROOT = Path("/")
INSTALL = ROOT / "opt/duckos"
CONFIG = ROOT / "etc/duckos"
STORE = ROOT / "var/lib/duckos-updater"
TRUST = CONFIG / "update-keys"
UPDATER = ROOT / "usr/libexec/duckos/duck-updater"
UNIT = "duck-updater.service"
UNIT_FILE = ROOT / "etc/systemd/system" / UNIT
SOCKET = ROOT / "run/duckos-updater/updater.sock"
LIMIT = 64 << 20


def require(ok, message):
    if not ok:
        raise SystemExit("DuckOS: " + message)


def regular(path, mode):
    info = path.lstat()
    require(stat.S_ISREG(info.st_mode) and info.st_uid == 0 and info.st_gid == 0
            and info.st_nlink == 1 and stat.S_IMODE(info.st_mode) == mode,
            f"Unexpected owner, file type or permissions: {path}")
    return info


def directory(path, mode=None):
    info = path.lstat()
    require(stat.S_ISDIR(info.st_mode) and info.st_uid == 0 and not info.st_mode & 0o022
            and (mode is None or (stat.S_IMODE(info.st_mode) == mode and info.st_gid == 0)),
            f"Unsafe directory: {path}")


def unused():
    require(not os.path.lexists(TRUST) and not any(STORE.iterdir())
            and not os.path.lexists(SOCKET),
            "Updater trust or state already exists. Keep it intact and check the updater status.")


def host():
    require(sys.platform == "linux" and (ROOT / "proc/1/comm").read_text().strip() == "systemd",
            "A booted Debian 13 systemd host is required.")
    os_release = (ROOT / "etc/os-release").read_text()
    require(re.search(r'^ID="?debian"?$', os_release, re.M)
            and re.search(r'^VERSION_ID="?13"?$', os_release, re.M), "Expected Debian 13.")
    arch = subprocess.check_output(["dpkg", "--print-architecture"], text=True).strip()
    targets = {"amd64": ("amd64", "amd64"), "arm64": ("arm64", "arm64"), "armhf": ("armv7", "arm")}
    require(arch in targets, "Unsupported Debian architecture.")
    for path in (INSTALL, CONFIG, STORE, UPDATER.parent, UNIT_FILE.parent):
        for parent in (path, *path.parents):
            directory(parent)
    directory(STORE, 0o700)
    directory(INSTALL, 0o755)
    directory(INSTALL / "releases", 0o755)
    current = INSTALL / "current"
    require(current.is_symlink() and current.lstat().st_uid == 0, "Invalid release selection.")
    selected = os.readlink(current)
    match = re.fullmatch(r"releases/v1\.0\.([1-9][0-9]{0,8})", selected)
    require(match and int(match[1]) >= 2, "Expected an installed DuckOS v1.0.2 or newer v1.0 patch.")
    version = selected.split("/")[1]
    status = ROOT / "var/lib/duckos/install-status"
    directory(status.parent)
    info = status.lstat()
    require(stat.S_ISREG(info.st_mode) and info.st_uid == 0 and info.st_nlink == 1
            and stat.S_IMODE(info.st_mode) == 0o640 and info.st_size < 128
            and status.read_text() == f"ready {version}\n",
            "Installation is incomplete or already managed by another updater.")
    regular(CONFIG / "updater-health.key", 0o600)
    regular(CONFIG / "updater-health.pub", 0o644)
    unused()
    fields = subprocess.check_output(["systemctl", "show", UNIT,
        "--property=LoadState,ActiveState,UnitFileState,FragmentPath,DropInPaths,NeedDaemonReload"], text=True)
    state = dict(line.split("=", 1) for line in fields.splitlines() if "=" in line)
    require(state.get("LoadState") == "loaded" and state.get("ActiveState") == "inactive"
            and state.get("UnitFileState") == "disabled" and state.get("FragmentPath") == str(UNIT_FILE)
            and not state.get("DropInPaths") and state.get("NeedDaemonReload") == "no",
            "Expected the original, inactive and disabled duck-updater.service without overrides.")
    for service in ("duck-agent.service", "duck-api.service"):
        subprocess.run(["systemctl", "is-active", "--quiet", service], check=True)
    return version, *targets[arch]


def digest(stream):
    sha = hashlib.sha256()
    for block in iter(lambda: stream.read(1024 * 1024), b""):
        sha.update(block)
    return sha.hexdigest()


def verify_envelope(package, work, public_key, version, arch):
    magic, fmt, size = struct.unpack(">8sIQ", package.read(20))
    require(magic == b"DUCK1ARC" and fmt == 1 and 64 < size <= 64 + (256 << 10),
            "Unsupported or truncated .duck header.")
    sig, manifest, key = work / "signature", work / "manifest", work / "public.der"
    sig.write_bytes(package.read(64))
    manifest.write_bytes(package.read(size - 64))
    # Ed25519 SubjectPublicKeyInfo header followed by the pinned raw public key.
    key.write_bytes(bytes.fromhex("302a300506032b6570032100" + public_key))
    result = subprocess.run(["openssl", "pkeyutl", "-verify", "-pubin", "-keyform", "DER",
        "-inkey", key, "-rawin", "-in", manifest, "-sigfile", sig], stdout=subprocess.DEVNULL)
    require(result.returncode == 0, "Signature verification failed. Check the package and OpenSSL 3.")
    doc = json.loads(manifest.read_bytes())
    previous = "v1.0." + str(int(version.split(".")[-1]) - 1)
    require(doc["format"] == 1 and doc["architecture"] == arch
            and doc["targetVersion"] == version and doc["sourceVersion"] in (version, previous)
            and doc["inputSchema"] == doc["outputSchema"] == 1 and not doc.get("dependencies"),
            "The signed package does not match the installed version, architecture or schema.")
    offset = package.tell()
    require(doc["payloadAlgorithm"] == "sha256" and digest(package) == doc["payloadDigest"]
            and package.tell() - offset == doc["payloadBytes"], "Package payload verification failed.")
    package.seek(offset)


def verify_tree(package, version, target):
    release = INSTALL / "releases" / version
    directory(release, 0o755)
    files, dirs = {}, set()
    for base, children, names in os.walk(release, onerror=lambda err: sys.exit(str(err))):
        for child in children:
            path = Path(base) / child
            directory(path, 0o755)
            dirs.add(str(path.relative_to(release)))
        for name in names:
            path = Path(base) / name
            files[str(path.relative_to(release))] = path

    # Compare every signed regular file against disk without extracting any
    # paths. Explicit tar directory headers are optional. Extra files and
    # empty subdirectories in the installed tree are not allowed.
    signed, parents, seen = {}, set(), set()
    with tarfile.open(fileobj=package, mode="r|*") as archive:
        for member in archive:
            name = member.name
            require(name not in seen and len(seen) < 10000 and member.offset_data + member.size <= 2 << 30,
                    "Duplicate or oversized package entry.")
            seen.add(name)
            if member.isdir():
                require(name in dirs and member.mode == 0o755, "Unexpected package directory.")
                continue
            require(member.type in (tarfile.REGTYPE, tarfile.AREGTYPE) and name in files
                    and 0 <= member.size <= LIMIT, "Unexpected package file or type.")
            path = files[name]
            mode = 0o755 if name.startswith(("bin/", "xray-core/Xray-linux-")) or name == "install.sh" else 0o644
            require(member.mode == mode and regular(path, mode).st_size == member.size,
                    f"File mode or size mismatch: {name}")
            with archive.extractfile(member) as source, path.open("rb") as installed:
                signed[name] = digest(source)
                require(signed[name] == digest(installed), f"Installed file differs: {name}")
            parents.update(str(p) for p in Path(name).parents if p != Path("."))
    require(signed.keys() == files.keys() and parents == dirs, "Installed and signed file lists differ.")
    require({"VERSION", "BUILD-INFO.json", "SHA256SUMS", "install.sh", "bin/duck-api",
             "bin/duck-agent", "bin/duck-updater", "systemd/" + UNIT, "web/index.html"} <= signed.keys(),
            "Incomplete release.")
    build = json.loads(files["BUILD-INFO.json"].read_bytes())
    require(files["VERSION"].read_text() == version + "\n" and build["version"] == version
            and build["kind"] == "release" and build["dirty"] is False
            and build["target"] == "linux/" + target and re.fullmatch("[0-9a-f]{40}", build["commit"]),
            "Unexpected build identity.")
    for path, name, mode in ((UPDATER, "bin/duck-updater", 0o755), (UNIT_FILE, "systemd/" + UNIT, 0o644)):
        regular(path, mode)
        with path.open("rb") as current:
            require(digest(current) == signed[name], f"Independent updater differs from the original: {path}")
    # Reuse the signed release's read-only verifier for its exact inventory,
    # platform ELF checks, SHA256SUMS and vendored runtime pin.
    subprocess.run(["/bin/bash", files["install.sh"], "--artifact", release, "--verify-artifact"], check=True)


def sync_dir(path):
    fd = os.open(path, os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def enroll(source, public_key, version, target, arch):
    # Use the supervisor already installed with this release. Its health
    # challenge checks the live Agent and API. All writes until success are
    # private, so a failed enrollment cannot poison the real workflow.
    with tempfile.TemporaryDirectory(dir=STORE.parent) as tmp, tempfile.TemporaryDirectory(dir=CONFIG) as cfg:
        work = Path(tmp)
        stage = work / "store"
        stage.mkdir(mode=0o700)
        key = Path(cfg) / "update-keys"
        with key.open("x") as f:
            f.write(public_key + "\n")
            f.flush()
            os.fsync(f.fileno())
        baseline = stage / "bootstrap.duck"
        with os.fdopen(os.open(source, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK), "rb") as src:
            info = os.fstat(src.fileno())
            require(stat.S_ISREG(info.st_mode) and 84 < info.st_size <= LIMIT, "Invalid baseline file.")
            with baseline.open("xb") as dst:
                remaining = info.st_size
                while remaining:
                    block = src.read(min(remaining, 1024 * 1024))
                    require(block, "Truncated package.")
                    dst.write(block)
                    remaining -= len(block)
                require(not src.read(1), "Package changed while reading.")
        with baseline.open("rb") as package:
            verify_envelope(package, work, public_key, version, arch)
            verify_tree(package, version, target)
        subprocess.run([UPDATER, "--enroll-installed", "--store-dir", stage, "--keys-file", key], check=True)
        regular(stage / "workflow.json", 0o600)
        state = json.loads((stage / "workflow.json").read_bytes())
        history = state["state"]["history"]
        require(state["version"] == 1 and state["pending"] is False
                and state["state"]["active"] == version and not state["state"].get("recoveryRequired")
                and history and history[-1]["to"] == version and history[-1]["result"] == "health-passed"
                and os.readlink(stage / "active") == version
                and {p for p in stage.rglob("*") if p.is_symlink()} == {stage / "active"},
                "Could not confirm a portable, healthy baseline.")
        saved = stage / version / "payload"
        directory(saved.parent, 0o700)
        require(regular(saved, 0o600).st_size == info.st_size, "Incomplete rollback package.")
        with baseline.open("rb") as original, saved.open("rb") as copy:
            require(digest(copy) == digest(original), "Rollback package differs from the signed baseline.")
        baseline.unlink()
        sync_dir(stage)
        unused()
        require(os.readlink(INSTALL / "current") == "releases/" + version, "Release changed during enrollment.")
        os.link(key, TRUST)
        try:
            os.replace(stage, STORE)  # Atomic, fails if another writer populated the store.
        except OSError:
            if os.path.samefile(key, TRUST):
                TRUST.unlink()
            raise
        sync_dir(STORE.parent)
        sync_dir(CONFIG)


def start(version):
    subprocess.run(["systemctl", "enable", "--now", UNIT], check=True)
    deadline = time.monotonic() + 100
    while time.monotonic() < deadline:
        try:
            with socket.socket(socket.AF_UNIX) as conn:
                conn.settimeout(3)
                conn.connect(str(SOCKET))
                conn.sendall(b"GET /v1/status HTTP/1.0\r\nHost: localhost\r\n\r\n")
                response = http.client.HTTPResponse(conn)
                response.begin()
                status = json.loads(response.read(65536))
                require(response.status == 200 and status["currentRelease"] == version and status["healthy"] is True,
                        "Check the updater status. The verified baseline was preserved.")
                print(f"DuckOS {version}: signed updates enabled and rollback baseline verified.")
                return
        except OSError:
            time.sleep(1)
    raise SystemExit("Updater did not become ready. Keep the baseline and inspect duck-updater.service.")


if __name__ == "__main__":
    try:
        require(re.fullmatch("[0-9a-f]{64}", sys.argv[1]), "Missing release signing key pin.")
        version, target, arch = host()
        lock = os.open(CONFIG, os.O_DIRECTORY)
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        unused()
        enroll(sys.argv[2], sys.argv[1], version, target, arch)
        start(version)
    except (OSError, ValueError, KeyError, TypeError, struct.error, tarfile.TarError,
            subprocess.CalledProcessError, http.client.HTTPException) as exc:
        sys.exit(f"DuckOS: {exc}. Keep existing updater state and inspect duck-updater.service.")
PY
