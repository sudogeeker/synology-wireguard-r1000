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
echo "fca879214f7238cd8d72bef886afddeb1498d549e77019f7f990b7bde5e464f1  synowg" | sha256sum -c -
chmod 0700 synowg
./synowg authorize
SYNOWG
