#!/bin/bash
# Use the 7.4 toolkit in a disposable filesystem. No DSM libraries ship with the SPK.
set -euo pipefail
cd "$(dirname "$0")/.."
[[ $EUID == 0 && -f build/sdk/.verified && $# == 1 && -f $1 ]]
umask 022
sdk=$PWD/build/sdk
tmp=$(mktemp -d "$sdk/menu-test.XXXXXXXX")
trap 'rm -rf "$tmp"' EXIT
inside=/${tmp##*/}
root=$tmp/root
pkg=$root/var/packages/SynoWG
web=$root/usr/syno/synoman/webman
mkdir -p "$root"/{lib,etc,etc.defaults,dev,run,tmp,usr/lib,var/cache/js_config_parser/config} \
    "$web"/{3rdparty,modules,texts/enu} "$pkg/target"
ln -s lib "$root/lib64"
touch "$root/dev/null"
cp tests/desktop.cpp "$tmp/"
chroot "$sdk" /usr/local/x86_64-pc-linux-gnu/bin/x86_64-pc-linux-gnu-g++ \
    -isystem /usr/local/include -Wall -O1 "$inside/desktop.cpp" -ldsm -ljson -o "$inside/root/probe"
loader=/usr/local/sysroot/lib/ld-linux-x86-64.so.2
cp -L "$sdk$loader" "$root/lib/"
chroot "$sdk" "$loader" --library-path /usr/local/sysroot/lib:/usr/local/sysroot/usr/lib \
    --list "$inside/root/probe" > "$tmp/deps"
while read -r lib;do
    cp -L "$sdk$lib" "$root/lib/"
done < <(awk '$2=="=>" && $3 ~ /^\/usr\/local\/sysroot\// {print $3}' "$tmp/deps")

# Extract with the original strict mask, with different owners for the UI and HTTP.
tar -xOf "$1" package.tgz > "$tmp/package.tgz"
(umask 077; tar -xf "$tmp/package.tgz" -C "$pkg/target")
chown -R 103:103 "$pkg/target"
ln -s /var/packages/SynoWG/target/ui "$web/3rdparty/SynoWG"
probe() { chroot --userspec=102:102 --groups=102 "$root" /probe "$1"; }
probe visible
chmod 0700 "$pkg/target/ui"
probe missing
echo 'DSM parser reproduced the missing launcher with an inaccessible package UI directory'
