#!/usr/bin/env python3
"""Exercise the actual SPK builder and package lifecycle in a temporary directory."""
import base64
from hashlib import md5, sha256
from io import BytesIO
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tarfile
import tempfile


ROOT = Path(__file__).resolve().parents[1]
VERSION = sys.argv[1]


def unpack(data, compression):
    result = {}
    directories = {Path(".")}
    with tarfile.open(fileobj=BytesIO(data), mode=compression) as archive:
        for entry in archive:
            name = Path(entry.name)
            assert not name.is_absolute() and ".." not in name.parts
            assert name.parent in directories, f"implicit directory for {name}"
            assert entry.name not in result and name not in directories
            assert entry.uid == entry.gid == 0
            assert entry.mtime == int(os.environ["SOURCE_DATE_EPOCH"])
            if entry.isdir():
                assert entry.mode == 0o755
                directories.add(name)
                continue
            assert entry.isfile() and entry.mode in (0o644, 0o755)
            result[entry.name] = (archive.extractfile(entry).read(), entry.mode)
    return result


def build(directory):
    subprocess.run([sys.executable, "scripts/package.py", VERSION, directory], cwd=ROOT, check=True)
    subprocess.run(["sha256sum", "-c", "SHA256SUMS"], cwd=directory, check=True)
    return (directory / f"SynoWG-r1000-DSM7.4-{VERSION}.spk").read_bytes()


def lifecycle(tmp, spk, payload):
    env = dict(PATH="/usr/bin:/bin", SYNOPKG_PKGDEST=str(tmp / "app"),
               SYNOPKG_PKGVAR=str(tmp / "var"), SYNOPKG_PKGVER=VERSION)
    (tmp / "var").mkdir()
    for exe in ("ui/index.cgi", "bin/synowg", "bin/synowg-app-priv"):
        dest = tmp / "app" / exe
        dest.parent.mkdir(parents=True, exist_ok=True)
        dest.write_bytes(payload[exe][0])
        dest.chmod(payload[exe][1])
    for name in ("preinst", "postinst", "preupgrade", "postupgrade", "preuninst",
                 "postuninst", "start-stop-status"):
        data, mode = spk[f"scripts/{name}"]
        assert mode == 0o755
        assert data == (ROOT / "package/scripts" / name).read_bytes()
        subprocess.run(["sh", "-n"], input=data, check=True)
        (tmp / name).write_bytes(data)

    def call(script, *args, code=0, **variables):
        outcome = subprocess.run(["sh", str(tmp / script), *args], cwd=tmp, env=env | variables,
                                 stderr=subprocess.PIPE if code else None)
        assert outcome.returncode == code, (script, args, outcome.returncode)

    call("preinst", SYNOPKG_DSM_ARCH="r1000nk", code=1)
    call("postinst")
    # Exercise both edges only on a builder without a real SynoWG installation.
    fixture_only = not Path("/run/synowg/local.sock").is_socket()
    if fixture_only:
        for _ in range(2):
            call("start-stop-status", "start")
            call("start-stop-status", "status")
        assert (tmp / "var/started").stat().st_mode & 0o777 == 0o600
    call("preupgrade", SYNOPKG_OLD_PKGVER=VERSION, SYNOPKG_PKGVER="9.0.0-0050")
    call("preupgrade", SYNOPKG_OLD_PKGVER=VERSION)
    call("preupgrade", SYNOPKG_OLD_PKGVER="99.9.9-9999", code=1)
    call("preupgrade", SYNOPKG_OLD_PKGVER=VERSION, SYNOPKG_PKGVER="9.0.0-fake", code=1)
    call("preuninst", SYNOPKG_PKG_STATUS="UPGRADE")
    call("postupgrade")
    if fixture_only:
        for _ in range(2):
            call("start-stop-status", "stop")
            call("start-stop-status", "status", code=3)
    call("postuninst")
    assert not list((tmp / "var").iterdir())


def check(tmp):
    first = build(tmp / "first")
    assert first == build(tmp / "again")
    spk = unpack(first, "r:")
    assert len(spk) == 13
    metadata = dict(re.findall(r'^(\w+)="([^"\n]+)"$', spk["INFO"][0].decode(), re.M))
    assert metadata["package"] == "SynoWG" and metadata["version"] == VERSION
    assert metadata["arch"] == "r1000" and metadata["os_min_ver"] == "7.4-90074"
    assert metadata["dsmuidir"] == "ui" and metadata["thirdparty"] == "yes"
    assert json.loads(spk["conf/privilege"][0]) == {"defaults": {"run-as": "package"}}
    assert json.loads(spk["conf/resource"][0]) == {}
    data = spk["package.tgz"][0]
    assert metadata["checksum"] == md5(data, usedforsecurity=False).hexdigest()
    payload = unpack(data, "r:xz")
    assert int(metadata["extractsize"]) == sum((len(v[0]) + 1023) // 1024 for v in payload.values())
    config = json.loads(payload["ui/config"][0])[".url"][metadata["dsmappname"]]
    assert metadata["dsmapplaunchname"] == metadata["dsmappname"]
    assert config["allUsers"] is False and config["hidden"] is False
    assert config["type"] == "url" and config["url"] == "/webman/3rdparty/SynoWG/index.cgi"
    for size in (16, 24, 32, 48, 64, 72, 128, 256):
        icon = payload["ui/" + config["icon"].format(size)][0]
        assert icon[:8] == b"\x89PNG\r\n\x1a\n"
        assert int.from_bytes(icon[16:20], "big") == int.from_bytes(icon[20:24], "big") == size
    assert metadata["dsmappname"].encode() in payload["bin/synowg-app-priv"][0]
    for prefix in ("bin/synowg", "bin/synowg-app-priv", "bin/wg", "bin/wg-quick", "lib/modules/wireguard.ko", "ui/index.cgi"):
        binary, mode = payload[prefix]
        assert mode == (0o644 if prefix.endswith(".ko") else 0o755)
        assert binary == (ROOT / "build/out" / Path(prefix).name).read_bytes()
    digest = sha256(payload["bin/synowg"][0]).hexdigest()
    installer = (tmp / "first/SynoWG-install.sh").read_bytes()
    assert installer == (tmp / "again/SynoWG-install.sh").read_bytes()
    header, bundle = installer.split(b"\n__SYNOWG_SPK__\n")
    assert base64.decodebytes(bundle) == first
    assert f"version={VERSION}\n".encode() in header
    assert b"--diagnose" in header and b"./synowg web-check" in header
    assert b"--repair" in header and b'./synowg upgrade "$swu"' in header
    prefix = re.search(rb"^update_prefix='([A-Za-z0-9+/=]+)'$", header, re.M)
    if prefix:
        signed = base64.b64decode(prefix.group(1), validate=True)
        ko = sha256(payload["lib/modules/wireguard.ko"][0]).hexdigest()
        expected = f"SynoWG-v1 r1000 {VERSION} {ko} {digest}\n".encode()
        assert len(signed) == len(expected) + 64 and signed.startswith(expected)
        (tmp / "header").write_bytes(expected)
        (tmp / "signature").write_bytes(signed[-64:])
        subprocess.run(["openssl", "pkeyutl", "-verify", "-rawin", "-pubin",
                        "-inkey", str(ROOT / "internal/synowg/release.pub"),
                        "-in", str(tmp / "header"), "-sigfile", str(tmp / "signature")], check=True)
    for entry in ("bin/synowg", "ui/index.cgi", "bin/synowg-app-priv"):
        expected = sha256(payload[entry][0]).hexdigest()
        assert f"{expected}  {Path(entry).name}\n".encode() in header
    assert sha256(payload["ui/images/icon_64.png"][0]).hexdigest().encode() in header
    assert f"{sha256(first).hexdigest()}  SynoWG-r1000-DSM7.4-{VERSION}.spk\n".encode() in header
    subprocess.run(["sh", "-n"], input=header, check=True)
    assert digest.encode() in payload["ui/index.cgi"][0]
    command = (tmp / "first/authorize.sh").read_text()
    assert command == (ROOT / "ui/authorize.sh").read_text().replace("@DIGEST@", digest)
    subprocess.run(["sh", "-n"], input=command.encode(), check=True)
    assert all(f"licenses/{x}" in payload for x in ("LICENSE", "NOTICE", "GPL-2.0", "GO-LICENSE"))
    assert not any(p.endswith((".conf", ".pem", ".key", ".sealed", ".psk")) for p in payload)
    lifecycle(tmp, spk, payload)
    print("SPK reproducibility, package account, UI, binaries, licenses and lifecycle OK")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as work:
        check(Path(work))
