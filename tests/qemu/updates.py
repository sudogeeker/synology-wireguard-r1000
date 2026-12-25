#!/usr/bin/env python3
"""Create a disposable update trust root and two test workers from the current sources."""
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "scripts"))
from release import update


def build(work, version):
    target = work / version
    env = dict(os.environ, CGO_ENABLED="0", GOOS="linux", GOARCH="amd64", GOAMD64="v1")
    subprocess.run(["go", "build", "-trimpath", "-buildvcs=false",
                    f"-ldflags=-s -w -buildid= -X main.version={version}",
                    "-o", target, "./tools/synowg"], cwd=work, env=env, check=True)
    return target


def fixture(work, guest):
    guest.mkdir(mode=0o700)
    shutil.copy(ROOT / "go.mod", work)
    for name in ("internal/synowg", "tools/synowg"):
        shutil.copytree(ROOT / name, work / name)
    out = work / "build/out"
    out.mkdir(parents=True)
    shutil.copy(ROOT / "build/embed.go", work / "build")
    for name in ("wireguard.ko", "wg", "wg-quick", "synowg-app-priv"):
        shutil.copy(ROOT / "build/out" / name, out)
    key = work / "guest.key"
    trust = work / "internal/synowg/release.pub"
    subprocess.run(["openssl", "genpkey", "-algorithm", "Ed25519", "-out", key], check=True)
    subprocess.run(["openssl", "pkey", "-in", key, "-pubout", "-out", trust], check=True)
    prior = build(work, "0.9.0-0000")
    shutil.copy(prior, guest / "initial")
    current = build(work, "1.0.0-0001")
    bundle = update("1.0.0-0001", current, out / "wireguard.ko", key, trust)
    (guest / "verified.swu").write_bytes(bundle)
    # Mutate the signature, leaving the header and executable intact.
    invalid = bytearray(bundle)
    invalid[bundle.index(b"\n") + 1] ^= 1
    (guest / "invalid.swu").write_bytes(invalid)
    (guest / "previous.swu").write_bytes(update("0.9.0-0000", prior, out / "wireguard.ko", key, trust))


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(dir=ROOT / "build/work") as tmp:
        fixture(Path(tmp), Path(sys.argv[1]))
