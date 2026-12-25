"""Create an isolated test fixture for the official DSM 7.4 application privilege reader."""
from pathlib import Path
import sqlite3


# The image builder uses this disposable directory, never a host or DSM account database.
GUEST = Path(__file__).resolve().parents[2] / "build/work/vm/root"
assert (GUEST / "synowg-lab").is_file()
assert not GUEST.is_symlink() and (GUEST / "etc").resolve() == GUEST / "etc"
APP = "org.sudogeeker.SynoWG"
with sqlite3.connect(GUEST / "etc/synoappprivilege.db") as database:
    database.execute("""CREATE TABLE AppPrivRule(
        Type INTEGER, ID INTEGER, App varchar(50), AllowIP TEXT, AllowIPStd TEXT,
        DenyIP TEXT, DenyIPStd TEXT)""")
    with sqlite3.connect(GUEST / "acl-empty.db") as empty:
        database.backup(empty)
    database.executemany("INSERT INTO AppPrivRule VALUES (?, ?, ?, ?, ?, ?, ?)", [
        (1, 101, APP, "192.0.2.0/24", "0000:0000:0000:0000:0000:ffff:c000:0200/120", None, None),
        (0, 112, APP, None, None, "0.0.0.0", "0.0.0.0/0"),
        (0, 111, APP, "0.0.0.0", "0.0.0.0/0", None, None),
    ])
