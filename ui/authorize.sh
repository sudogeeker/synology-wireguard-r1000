sudo /bin/sh -eu <<'SYNOWG'
PATH=/usr/sbin:/usr/bin:/sbin:/bin
export PATH
umask 077
d=$(mktemp -d /root/synowg.XXXXXXXX)
trap 'rm -rf "$d"' EXIT
cd "$d"
src=/var/packages/SynoWG/target/bin/synowg
test -f "$src" && test ! -L "$src" || exit 1
cp "$src" synowg
echo "@DIGEST@  synowg" | sha256sum -c -
chmod 0700 synowg
./synowg authorize
SYNOWG
