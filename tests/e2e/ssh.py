#!/usr/bin/env python3
"""Run the published command from a non-root administrator's lab SSH terminal."""
from pathlib import Path
import subprocess
import sys


def main():
    if not Path("/run/synowg-e2e").is_file():
        raise SystemExit("private lab namespace required")
    work = Path("build/work/vm/e2e")
    # Send the exact release command to the user's shell. The session checks its
    # own UID first. No sudo switches, authorization rules or passwords in argv.
    script = 'set -eu\n[ "$(id -u)" = 110 ]\n' + Path("artifacts/authorize.sh").read_text()
    args = [
        "ssh", "-F", "/dev/null", "-tt", "-o", f"UserKnownHostsFile={work}/known_hosts",
        "-o", "StrictHostKeyChecking=yes", "-o", "GlobalKnownHostsFile=/dev/null",
        "-o", "IdentitiesOnly=yes", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10",
        "-i", str(work / "admin.key"), "labadmin@192.0.2.1", script,
    ]
    with subprocess.Popen(args, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                          stderr=subprocess.STDOUT, bufsize=0) as session:
        prompt = bytearray()
        while len(prompt) < 8192 and not prompt.endswith(b"password for labadmin:"):
            part = session.stdout.read(1)
            if not part:
                break
            prompt.extend(part)
        if not prompt.endswith(b"password for labadmin:"):
            session.kill()
            raise SystemExit("test administrator did not receive a sudo password prompt")
        try:
            # The private VM's synthetic password exists only in memory, once.
            out, _ = session.communicate(sys.stdin.buffer.readline(50), timeout=70)
        except subprocess.TimeoutExpired:
            session.kill()
            raise SystemExit("lab sudo timed out") from None
        if session.returncode or b"SynoWG helper authorized." not in out:
            raise SystemExit("lab sudo or verified helper authorization failed")
    print("SYNOWG TEST SSH as UID 110, PAM sudo authentication and release authorization succeeded")


if __name__ == "__main__":
    main()
