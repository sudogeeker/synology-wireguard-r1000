#!/usr/bin/env python3
"""Reproducible DSM 7 SPK. The .tgz payload uses the official 7.4 packer's XZ format."""

import base64
from datetime import datetime, timezone
from hashlib import md5, sha256
from io import BytesIO
import os
from pathlib import Path
import re
import shutil
import sys
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "build/out"
PKG = ROOT / "package"
UPDATE_PROOF = ROOT / "build/helper-update.txt"
EPOCH = int(os.environ["SOURCE_DATE_EPOCH"])


def archive(entries, mode):
    buffer = BytesIO()
    with tarfile.open(fileobj=buffer, mode=mode, format=tarfile.USTAR_FORMAT) as tar:
        # Match Synology's packer. Implicit parents inherit the installer's
        # umask, which can prevent DSM's http account from reading ui/config.
        parents = {parent for path in entries for parent in Path(path).parents if parent != Path(".")}
        for parent in sorted(parents):
            info = tarfile.TarInfo(parent.as_posix() + "/")
            info.type = tarfile.DIRTYPE
            info.mode = 0o755
            info.mtime = EPOCH
            info.uname = info.gname = "root"
            tar.addfile(info)
        for name, (data, permissions) in sorted(entries.items()):
            if isinstance(data, Path):
                data = data.read_bytes()
            info = tarfile.TarInfo(name)
            info.mode = permissions
            info.mtime = EPOCH
            info.size = len(data)
            info.uname = info.gname = "root"
            tar.addfile(info, BytesIO(data))
    return buffer.getvalue()


def make_spk(version):
    files = {
        "bin/synowg": (OUT / "synowg", 0o755),
        "bin/synowg-app-priv": (OUT / "synowg-app-priv", 0o755),
        "bin/wg": (OUT / "wg", 0o755),
        "bin/wg-quick": (OUT / "wg-quick", 0o755),
        "lib/modules/wireguard.ko": (OUT / "wireguard.ko", 0o644),
        "ui/index.cgi": (OUT / "index.cgi", 0o755),
        "ui/config": (ROOT / "ui/config", 0o644),
        "licenses/LICENSE": (ROOT / "LICENSE", 0o644),
        "licenses/NOTICE": (PKG / "NOTICE", 0o644),
        "licenses/GPL-2.0": (OUT / "GPL-2.0", 0o644),
        "licenses/GO-LICENSE": (PKG / "GO-LICENSE", 0o644),
    }
    for size in (16, 24, 32, 48, 64, 72, 128, 256):
        files[f"ui/images/icon_{size}.png"] = (PKG / f"icons/{size}.png", 0o644)
    payload = archive(files, "w:xz")
    size = sum((path.stat().st_size + 1023) // 1024 for path, _ in files.values())
    info = (PKG / "INFO").read_text()
    info = info.replace("@VERSION@", version).replace("@SIZE@", str(size))
    info = info.replace("@TIME@", datetime.fromtimestamp(EPOCH, timezone.utc).strftime("%Y%m%d-%H%M%S"))
    # Legacy Package Center field. Release integrity is checked separately with SHA-256.
    info = info.replace("@CHECKSUM@", md5(payload, usedforsecurity=False).hexdigest())
    outer = {
        "INFO": (info.encode(), 0o644),
        "PACKAGE_ICON.PNG": (PKG / "icons/64.png", 0o644),
        "PACKAGE_ICON_256.PNG": (PKG / "icons/256.png", 0o644),
        "package.tgz": (payload, 0o644),
        "conf/privilege": (PKG / "conf/privilege", 0o644),
        "conf/resource": (PKG / "conf/resource", 0o644),
    }
    for script in ("preinst", "postinst", "preupgrade", "postupgrade", "preuninst",
                   "postuninst", "start-stop-status"):
        outer["scripts/" + script] = (PKG / "scripts" / script, 0o755)
    return archive(outer, "w")


def update_header(version, helper_digest, module):
    ko_digest = sha256(module.read_bytes()).hexdigest()
    return f"SynoWG-v1 r1000 {version} {ko_digest} {helper_digest}\n".encode("ascii")


def update_prefix(version, helper_digest):
    """Allow the installer to reconstruct an exact signed SWU without duplicating the executable."""
    if not UPDATE_PROOF.exists():
        return b""
    header = update_header(version, helper_digest, OUT / "wireguard.ko")
    proof = UPDATE_PROOF.read_bytes()
    if not proof.startswith(header):
        # A local development build can install fresh, but cannot update an authorized worker.
        return b""
    signature = base64.b64decode(proof[len(header):].strip(), validate=True)
    if len(signature) != 64:
        raise ValueError("invalid helper update signature size")
    return header + signature


def installer(version, spk, helper_digest):
    """Bind the offline installer to this SPK and its independently installed helper."""
    template = (ROOT / "install-synowg.sh").read_text()
    template, count = re.subn(r"^version=[0-9.]+-[0-9]+$", f"version={version}", template, flags=re.M)
    if count != 1 or template.count("\nbundled=no\n") != 1:
        raise ValueError("unexpected installer template")
    payload = spk.read_bytes()
    manifest = (f"bundled=yes\ncat > SHA256SUMS <<'DIGESTS'\n"
                f"{sha256(payload).hexdigest()}  {spk.name}\n"
                f"{helper_digest}  synowg\n"
                f"{sha256((OUT / 'index.cgi').read_bytes()).hexdigest()}  index.cgi\n"
                f"{sha256((OUT / 'synowg-app-priv').read_bytes()).hexdigest()}  synowg-app-priv\n"
                "DIGESTS\n")
    prefix = update_prefix(version, helper_digest)
    if prefix:
        manifest += "update_prefix='" + base64.b64encode(prefix).decode("ascii") + "'\n"
    header = template.replace("bundled=no\n", manifest).rstrip() + "\n__SYNOWG_SPK__\n"
    return header.encode() + base64.encodebytes(payload)


def sums(dest):
    targets = sorted(p for p in dest.iterdir() if p.is_file() and not p.name.startswith("SHA256SUMS"))
    lines = [f"{sha256(path.read_bytes()).hexdigest()}  {path.name}\n" for path in targets]
    (dest / "SHA256SUMS").write_text("".join(lines))


def package(version, dest):
    if not re.fullmatch(r"\d+\.\d+\.\d+-\d{4}", version):
        raise ValueError("invalid version")
    dest.mkdir(parents=True, exist_ok=True)
    name = f"SynoWG-r1000-DSM7.4-{version}.spk"
    with tempfile.TemporaryDirectory(dir=dest) as tmp:
        stage = Path(tmp)
        (stage / name).write_bytes(make_spk(version))
        for file in ("synowg", "wg", "wg-quick", "wireguard.ko"):
            shutil.copy(OUT / file, stage / file)
        digest = sha256((stage / "synowg").read_bytes()).hexdigest()
        command = (ROOT / "ui/authorize.sh").read_text().replace("@DIGEST@", digest)
        (stage / "authorize.sh").write_text(command)
        (stage / "SynoWG-install.sh").write_bytes(installer(version, stage / name, digest))
        shutil.copy(ROOT / "internal/synowg/release.pub", stage / "release.pub")
        sums(stage)
        (dest / "SHA256SUMS.sig").unlink(missing_ok=True)
        (dest / "SynoWG-install.sh.sig").unlink(missing_ok=True)
        for file in sorted(stage.iterdir(), key=lambda f: f.name == "SHA256SUMS"):
            file.replace(dest / file.name)
    print(dest / name)


if __name__ == "__main__":
    package(sys.argv[1], Path(sys.argv[2]) if len(sys.argv) == 3 else ROOT / "artifacts")
