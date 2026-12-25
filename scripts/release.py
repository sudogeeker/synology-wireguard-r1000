#!/usr/bin/env python3
"""Sign compatible local helper updates and assemble a draft release."""
import argparse
import base64
import gzip
from hashlib import sha256
from io import BytesIO
import os
from pathlib import Path
import re
import shutil
import stat
import subprocess
import tarfile
import tempfile

from package import EPOCH, OUT, ROOT, UPDATE_PROOF, package, sums, update_header, update_prefix


PUBLIC = ROOT / "internal/synowg/release.pub"


def run(*args):
    return subprocess.check_output(args, cwd=ROOT)


def sign(data, key, public):
    info = key.lstat()
    if (not stat.S_ISREG(info.st_mode) or info.st_uid != os.geteuid() or
            stat.S_IMODE(info.st_mode) not in (0o600, 0o400)):
        raise ValueError("use a private signing key with mode 0600 or 0400")
    with tempfile.TemporaryDirectory() as tmp:
        message, signature = Path(tmp) / "input", Path(tmp) / "signature"
        message.write_bytes(data)
        run("openssl", "pkeyutl", "-sign", "-rawin", "-inkey", key, "-in", message, "-out", signature)
        run("openssl", "pkeyutl", "-verify", "-rawin", "-pubin", "-inkey", public,
            "-in", message, "-sigfile", signature)
        result = signature.read_bytes()
        if len(result) != 64:
            raise ValueError("expected Ed25519 signature")
        return result


def update(version, binary, module, key, public=PUBLIC):
    if not re.fullmatch(r"[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}-[0-9]{4}", version):
        raise ValueError("invalid helper version")
    exe = binary.read_bytes()
    header = update_header(version, sha256(exe).hexdigest(), module)
    data = header + sign(header, key, public) + exe
    if len(data) > 16 << 20:
        raise ValueError("helper update exceeds size limit")
    return data


def sign_update(version, key):
    digest = sha256((OUT / "synowg").read_bytes()).hexdigest()
    header = update_header(version, digest, OUT / "wireguard.ko")
    signature = sign(header, key, PUBLIC)
    UPDATE_PROOF.write_bytes(header + base64.b64encode(signature) + b"\n")


def source(version, commit, stage):
    name = f"synology-wireguard-r1000-{version}"
    tracked = run("git", "archive", "--format=tar", f"--prefix={name}/", commit)
    buffer = BytesIO(tracked)
    pins = (ROOT / "build/sources.lock").read_text().splitlines()
    with tarfile.open(fileobj=buffer, mode="a", format=tarfile.PAX_FORMAT) as tar:
        for line in pins:
            if not line or line.startswith("#") or "/WireGuard/" not in line:
                continue
            digest, url = line.split()
            project = url.split("/WireGuard/")[1].split("/")[0]
            file = f"{project}-{url.split('/')[-1][1:]}.tar.gz"
            data = (ROOT / "build/cache" / file).read_bytes()
            if sha256(data).hexdigest() != digest:
                raise ValueError(f"pinned source mismatch for {project}")
            member = tarfile.TarInfo(f"{name}/build/cache/{file}")
            member.mode, member.mtime, member.size = 0o644, EPOCH, len(data)
            tar.addfile(member, BytesIO(data))
    path = stage / f"{name}-source.tar.gz"
    with path.open("wb") as output:
        with gzip.GzipFile(fileobj=output, filename="", mode="wb", mtime=EPOCH) as stream:
            stream.write(buffer.getvalue())


def release(version, key, helper_version):
    if run("git", "status", "--porcelain"):
        raise ValueError("commit the source before producing a signed release")
    commit = run("git", "rev-parse", "HEAD").decode().strip()
    out = ROOT / "artifacts"
    out.mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory(dir=out) as temp:
        stage = Path(temp)
        package(version, stage)
        installer = (stage / "SynoWG-install.sh").read_bytes()
        (stage / "SynoWG-install.sh.sig").write_bytes(sign(installer, key, PUBLIC))
        swu = update(helper_version, stage / "synowg", stage / "wireguard.ko", key)
        exe = (stage / "synowg").read_bytes()
        if update_prefix(version, sha256(exe).hexdigest()) + exe != swu:
            raise ValueError("run make sign-update and commit the matching public update proof")
        (stage / f"SynoWG-r1000-{helper_version}.swu").write_bytes(swu)
        source(version, commit, stage)
        shutil.copy(ROOT / "docs/TEST-REPORT.md", stage / "TEST-REPORT.md")
        (stage / "COMMIT").write_text(commit + "\n")
        sums(stage)
        sig = sign((stage / "SHA256SUMS").read_bytes(), key, PUBLIC)
        (stage / "SHA256SUMS.sig").write_bytes(sig)
        for path in sorted(stage.iterdir(), key=lambda p: p.name.startswith("SHA256SUMS")):
            path.replace(out / path.name)
    print("Signed manifest and helper update for", commit)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("version")
    parser.add_argument("--helper-version", required=True)
    parser.add_argument("--key", type=Path, required=True)
    parser.add_argument("--sign-update", action="store_true")
    args = parser.parse_args()
    if args.sign_update:
        sign_update(args.helper_version, args.key.absolute())
    else:
        release(args.version, args.key.absolute(), args.helper_version)
