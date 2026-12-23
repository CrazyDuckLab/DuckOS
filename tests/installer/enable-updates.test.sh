#!/usr/bin/env bash
# No privilege, service, network or real installer state is required.
set -euo pipefail
root=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
export PATH="$root/.tools/node/bin:$PATH"
python3 -I -S - "$root/scripts/enable-updates.sh" <<'PY'
import hashlib
import io
import json
import os
from pathlib import Path
import struct
import subprocess
import sys
import tarfile
import tempfile
import unittest
from unittest.mock import patch

source = Path(sys.argv.pop()).read_text().split("<<'PY'\n", 1)[1].split("\nPY\n", 1)[0]
run = subprocess.run
openssl = subprocess.check_output(["openssl", "version"], text=True)
# macOS ships LibreSSL without pkeyutl -rawin. Verify the same DER and
# signature with Node's Ed25519 implementation on that development host.
native = not (sys.platform == "darwin" and openssl.startswith("LibreSSL"))
print("Signature verification:", openssl.strip() if native else "Node crypto (macOS LibreSSL)", flush=True)


def node(script, *args, **kwargs):
    return run(["node", "-e", "const fs=require('fs'), c=require('crypto');" + script, *args],
               stdout=subprocess.PIPE, **kwargs)


class EnableUpdates(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()
        os.umask(0o077)
        # Rebase a copy in memory. The actual installer has no test flags or
        # environment variables that can override trusted paths or signing keys.
        code = source.replace('ROOT = Path("/")', f'ROOT = Path({str(self.root)!r})')
        code = code.replace("st_uid == 0", "st_uid == os.getuid()").replace("st_gid == 0", "st_gid == os.getgid()")
        code = code.replace("sys.platform == \"linux\"", "True")
        self.env = env = {"__name__": "fixture"}
        exec(compile(code, "enable-updates.sh", "exec"), env)
        directory = env["directory"]
        env["directory"] = lambda path, *args: directory(path, *args) if self.root in path.parents or path == self.root else None
        self.key = self.root / "fixture.key"
        self.pin = node("""
          const {privateKey, publicKey} = c.generateKeyPairSync('ed25519');
          fs.writeFileSync(process.argv[1], privateKey.export({format:'pem',type:'pkcs8'}));
          process.stdout.write(publicKey.export({format:'der',type:'spki'}).subarray(-32).toString('hex'));
        """, self.key, check=True).stdout.decode()
        self.archive = self.root / "release.duck"
        self.version = "v1.0.3"
        self.unit = env["UNIT_FILE"]
        self.updater = env["UPDATER"]
        self.store = env["STORE"]
        self.trust = env["TRUST"]
        self.config = env["CONFIG"]
        self.install = env["INSTALL"]
        self.store.mkdir(parents=True)
        self.invocations = []
        self.failure = None
        self.arch = "amd64"
        self.write("etc/os-release", b'ID=debian\nVERSION_ID="13"\n')
        self.write("proc/1/comm", b"systemd\n")
        self.write("etc/duckos/updater-health.key", b"fixture", 0o600)
        self.write("etc/duckos/updater-health.pub", b"fixture")
        self.write("var/lib/duckos/identity/untouched", b"fixture", 0o600)
        self.prepare()
        for name, value in (("subprocess.check_output", self.systemd), ("subprocess.run", self.command)):
            mock = patch(name, side_effect=value)
            mock.start()
            self.addCleanup(mock.stop)

    def write(self, name, data, mode=0o644):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(data)
        path.chmod(mode)
        return path

    def prepare(self, version="v1.0.3", target="amd64", arch="amd64", previous=None):
        self.version = version
        self.release = self.install / "releases" / version
        self.write("var/lib/duckos/install-status", f"ready {version}\n".encode(), 0o640)
        self.contents = {
            "VERSION": (version + "\n").encode(),
            "BUILD-INFO.json": json.dumps({"target": "linux/" + target, "version": version,
                "kind": "release", "commit": "a" * 40, "dirty": False}).encode(),
            "bin/duck-updater": b"supervisor", "bin/duck-agent": b"agent", "bin/duck-api": b"api",
            "systemd/duck-updater.service": b"unit", "web/index.html": b"html", "SHA256SUMS": b"sums",
            "install.sh": b'[[ "$1" == --artifact && "$3" == --verify-artifact && "$#" == 3 ]]\n',
        }
        for name, data in self.contents.items():
            path = self.write(self.release / name, data, self.mode(name))
            for parent in path.parents:
                parent.chmod(0o755)
                if parent == self.install:
                    break
        current = self.install / "current"
        if current.is_symlink():
            current.unlink()
        current.symlink_to("releases/" + version)
        self.write(self.unit, b"unit")
        self.write(self.updater, b"supervisor", 0o755)
        self.manifest = {"format": 1, "inputSchema": 1, "outputSchema": 1,
                         "targetVersion": version, "sourceVersion": previous or version,
                         "architecture": arch, "payloadAlgorithm": "sha256"}
        self.sign()

    def mode(self, name):
        return 0o755 if name.startswith("bin/") or name == "install.sh" else 0o644

    def sign(self, *, extra=None, **changes):
        buf = io.BytesIO()
        with tarfile.open(fileobj=buf, mode="w:gz") as tar:
            for name, data in self.contents.items():
                member = tarfile.TarInfo(name)
                member.size, member.mode = len(data), self.mode(name)
                tar.addfile(member, io.BytesIO(data))
            if extra:
                tar.addfile(extra)
        payload = buf.getvalue()
        meta = dict(self.manifest, payloadBytes=len(payload), payloadDigest=hashlib.sha256(payload).hexdigest())
        meta.update(changes)
        manifest = json.dumps(meta).encode()
        sig = node("process.stdout.write(c.sign(null,fs.readFileSync(0),fs.readFileSync(process.argv[1])));",
                   self.key, input=manifest, check=True).stdout
        self.archive.write_bytes(struct.pack(">8sIQ", b"DUCK1ARC", 1, 64 + len(manifest)) + sig + manifest + payload)

    def systemd(self, argv, **kwargs):
        if argv == ["dpkg", "--print-architecture"]:
            return self.arch
        self.assertEqual(argv[:3], ["systemctl", "show", "duck-updater.service"])
        return ("LoadState=loaded\nActiveState=inactive\nUnitFileState=disabled\n"
                f"FragmentPath={self.unit}\nNeedDaemonReload=no\n")

    def command(self, argv, **kwargs):
        arg = lambda option: argv[argv.index(option) + 1]
        if argv[0] == "openssl":
            if native:
                return run(argv, **kwargs)
            return node("""
                const key = c.createPublicKey({key:fs.readFileSync(process.argv[1]),format:'der',type:'spki'});
                process.exit(c.verify(null,fs.readFileSync(process.argv[2]),key,fs.readFileSync(process.argv[3])) ? 0 : 1);
            """, arg("-inkey"), arg("-in"), arg("-sigfile"))
        if argv[0] == "systemctl":
            if argv[1] == "enable":
                self.assertEqual(argv, ["systemctl", "enable", "--now", "duck-updater.service"])
                self.assertTrue(self.trust.is_file())
                self.assertTrue((self.store / "active/payload").is_file())
                return
            self.assertEqual(argv[1:3], ["is-active", "--quiet"])
            return
        if argv[0] == "/bin/bash":
            self.assertEqual(argv[1], self.release / "install.sh")
            return run(argv, **kwargs)
        self.assertEqual(argv[:2], [self.updater, "--enroll-installed"])
        stage = arg("--store-dir")
        self.assertNotEqual(stage, self.store)
        self.assertEqual(arg("--keys-file").read_text(), self.pin + "\n")
        self.assertFalse(self.trust.exists())
        self.assertEqual(list(self.store.iterdir()), [])
        self.invocations.append(stage)
        if self.failure == "enroll":
            raise subprocess.CalledProcessError(1, argv)
        result = "failed" if self.failure == "health" else "health-passed"
        self.write(stage / "workflow.json", json.dumps({"version": 1, "pending": False,
                   "state": {"active": self.version, "history": [{"to": self.version, "result": result}]}}).encode(), 0o600)
        payload = (stage / "bootstrap.duck").read_bytes()
        self.write(stage / self.version / "payload", payload[::-1] if self.failure == "copy" else payload, 0o600)
        (stage / "active").symlink_to(stage / self.version if self.failure == "absolute" else self.version)

    def enable(self):
        version, target, arch = self.env["host"]()
        self.env["enroll"](self.archive, self.pin, version, target, arch)

    def refuse(self):
        with self.assertRaises((SystemExit, OSError, subprocess.CalledProcessError)):
            self.enable()
        self.assertFalse(self.trust.exists())
        self.assertEqual(list(self.store.iterdir()), [])
        self.assertEqual((self.root / "var/lib/duckos/identity/untouched").read_bytes(), b"fixture")
        self.assertEqual(os.readlink(self.install / "current"), "releases/" + self.version)

    def success(self):
        self.enable()
        self.assertEqual(self.trust.read_text(), self.pin + "\n")
        self.assertEqual(os.readlink(self.store / "active"), self.version)
        self.assertEqual((self.store / "active/payload").read_bytes(), self.archive.read_bytes())
        self.assertFalse((self.store / "bootstrap.duck").exists())
        self.assertEqual(len(self.invocations), 1)
        with self.assertRaises(SystemExit):
            self.enable()
        self.assertEqual(len(self.invocations), 1)

    def test_self_baseline(self):
        self.success()

    def test_require_healthy_running_supervisor(self):
        self.success()
        for current, healthy in ((self.version, True), (self.version, False), ("v1.0.2", True)):
            body = json.dumps({"currentRelease": current, "healthy": healthy}).encode()
            with patch("socket.socket") as sock:
                conn = sock.return_value.__enter__.return_value
                conn.makefile.return_value = io.BytesIO(b"HTTP/1.0 200 OK\r\n\r\n" + body)
                if healthy and current == self.version:
                    with patch("builtins.print") as output:
                        self.env["start"](self.version)
                        output.assert_called_once()
                else:
                    with self.assertRaises(SystemExit):
                        self.env["start"](self.version)
                conn.connect.assert_called_once_with(str(self.env["SOCKET"]))
                self.assertTrue(conn.sendall.call_args.args[0].startswith(b"GET /v1/status "))
            self.assertEqual((self.store / "active/payload").read_bytes(), self.archive.read_bytes())

    def test_previous_patch_arm64(self):
        self.arch = "arm64"
        self.prepare("v1.0.2", "arm64", "arm64", "v1.0.1")
        self.success()

    def test_armv7_future_patch(self):
        self.arch = "armhf"
        self.prepare("v1.0.5", "armv7", "arm", "v1.0.4")
        self.success()

    def test_invalid_signature_payload_or_wrong_pin(self):
        original = self.archive.read_bytes()
        for offset in (20, 84, -1):
            raw = bytearray(original)
            raw[offset] ^= 1
            self.archive.write_bytes(raw)
            self.refuse()
        self.archive.write_bytes(original)
        self.pin = "ab" * 32
        self.refuse()
        self.assertFalse(self.invocations)

    def test_wrong_version_arch_schema_or_unsafe_entry(self):
        for change in ({"sourceVersion": "v1.0.1"}, {"targetVersion": "v1.0.4"}, {"architecture": "arm64"},
                       {"inputSchema": 2}, {"outputSchema": 2}, {"dependencies": ["host"]}):
            self.sign(**change)
            self.refuse()
        link = tarfile.TarInfo("../outside")
        link.type = tarfile.SYMTYPE
        self.sign(extra=link)
        self.refuse()
        self.assertFalse(self.invocations)

    def test_inventory_permissions_and_type(self):
        path = self.release / "web/index.html"
        path.chmod(0o600)
        self.refuse()
        path.chmod(0o644)
        path.write_bytes(b"evil")
        self.refuse()
        path.unlink()
        self.refuse()
        path.symlink_to(self.unit)
        self.refuse()
        path.unlink()
        self.write(path, b"html")
        os.link(path, self.root / "alias")
        self.refuse()
        (self.root / "alias").unlink()
        self.write(self.release / "extra", b"x")
        self.refuse()
        self.assertFalse(self.invocations)

    def test_abort_if_updater_or_unit_changed(self):
        for path in (self.unit, self.updater):
            original = path.read_bytes()
            path.write_bytes(b"modified")
            self.refuse()
            path.write_bytes(original)
        self.assertFalse(self.invocations)

    def test_preserve_existing_trust_and_state(self):
        for path in (self.trust, self.store / "workflow.json"):
            self.write(path, b"keep", 0o600)
            with self.assertRaises(SystemExit):
                self.enable()
            self.assertEqual(path.read_bytes(), b"keep")
            path.unlink()
        self.assertFalse(self.invocations)

    def test_unknown_installation(self):
        self.prepare("v1.0.1")
        self.refuse()
        self.prepare("v1.0.4")
        self.write("etc/os-release", b"ID=debian\nVERSION_ID=12\n")
        self.refuse()
        self.assertFalse(self.invocations)

    def test_failed_enrollment_and_nonportable_store(self):
        for self.failure in ("enroll", "absolute", "health", "copy"):
            self.refuse()
        self.assertEqual(len(self.invocations), 4)


unittest.main()
PY
