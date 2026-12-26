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
echo "8e5838513ef418d9be5601edf3dd7c1215aeef22bd5f5c4d4533b3732bc723f5  synowg" | sha256sum -c -
chmod 0700 synowg
./synowg authorize
SYNOWG
