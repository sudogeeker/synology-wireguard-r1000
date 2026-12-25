#!/bin/bash
# Build C and Kbuild inputs inside Synology's versioned x86_64 development environment.
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p build/out
exec 9>build/native.lockfile
flock 9
bash scripts/fetch.sh
sdk=$PWD/build/sdk
cache=$PWD/build/cache
stamp=$(sha256sum build/sources.lock scripts/native.sh | sha256sum | cut -d' ' -f1)
root=()
if (( EUID != 0 )); then
    root=(sudo -n)
fi
if [[ ! -e $sdk/.verified || $(cat "$sdk/.verified") != "$stamp" ]]; then
    rm -rf "$sdk"
    mkdir -p "$sdk/dev"
    for file in base_env-7.4.txz ds.r1000-7.4.env.txz ds.r1000-7.4.dev.txz; do
        tar --no-same-owner --no-same-permissions --anchored --exclude=dev --exclude=proc --exclude=sys \
            -xf "$cache/$file" -C "$sdk"
    done
    # The DSM 7.4 linker script names usr/lib64, but the archive installs this file in usr/lib.
    ln -s ../lib/libc_nonshared.a "$sdk/usr/local/sysroot/usr/lib64/libc_nonshared.a"
    "${root[@]}" mknod -m 666 "$sdk/dev/null" c 1 3
    "${root[@]}" mknod -m 666 "$sdk/dev/zero" c 1 5
    echo "$stamp" > "$sdk/.verified"
fi
kernel=/usr/local/sysroot/usr/lib/modules/DSM-7.4/build
grep -qx 'buildnumber="90074"' "$sdk/PkgVersion"
grep -qx 'CONFIG_SYNO_R1000=y' "$sdk$kernel/.config"
echo "38f38a0397d23921cf7fbe06d66bfe56a7bdad12405b11113194acbd1981a3f4  $sdk$kernel/.config" | sha256sum -c -
[[ $(cat "$sdk$kernel/include/config/kernel.release") == '4.4.302+' ]]
rm -rf "$sdk/compat" "$sdk/tools"
mkdir "$sdk/compat" "$sdk/tools"
tar -xf "$cache/wireguard-linux-compat-1.0.20220627.tar.gz" --strip-components=1 -C "$sdk/compat"
tar -xf "$cache/wireguard-tools-1.0.20260223.tar.gz" --strip-components=1 -C "$sdk/tools"
patch --fuzz=0 -s "$sdk/compat/src/netlink.c" < kernel/netlink.patch
patch --fuzz=0 -s -d "$sdk/compat" -p1 < kernel/version.patch
patch --fuzz=0 -s -d "$sdk/compat" -p1 < kernel/ownership.patch
patch --fuzz=0 -s -d "$sdk/tools" -p1 < tools/kernel-only.patch
install -m 0644 tools/synowg-app-priv.c "$sdk/tools/"

run() {
    "${root[@]}" env -i PATH=/usr/sbin:/usr/bin:/sbin:/bin LC_ALL=C TZ=UTC \
        SOURCE_DATE_EPOCH="$SOURCE_DATE_EPOCH" \
        chroot --userspec="$(id -u):$(id -g)" "$sdk" "$@"
}
cross=/usr/local/x86_64-pc-linux-gnu/bin/x86_64-pc-linux-gnu-
run make -C /compat/src -j"${JOBS:-4}" module ARCH=x86_64 KERNELDIR="$kernel" \
    CROSS_COMPILE="$cross" WIREGUARD_VERSION=1.0.20220627
run make -C /tools/src -j"${JOBS:-4}" wg CC="${cross}gcc" WIREGUARD_TOOLS_VERSION=1.0.20260223
run "${cross}gcc" -isystem /usr/local/include -O2 -Wall -Wextra -Werror -fPIE -pie \
    -Wl,-z,relro,-z,now /tools/synowg-app-priv.c -lsynosdk -lsynocore -o /tools/synowg-app-priv
run "${cross}strip" --strip-debug /compat/src/wireguard.ko
run "${cross}strip" --strip-unneeded /tools/src/wg /tools/synowg-app-priv
install -m 0644 "$sdk/compat/src/wireguard.ko" build/out/wireguard.ko
install -m 0755 "$sdk/tools/src/wg" build/out/wg
install -m 0755 "$sdk/tools/synowg-app-priv" build/out/synowg-app-priv
install -m 0755 "$sdk/tools/src/wg-quick/linux.bash" build/out/wg-quick
install -m 0644 "$sdk/compat/COPYING" build/out/GPL-2.0
cmp "$sdk/compat/COPYING" "$sdk/tools/COPYING"
bash tests/check-native.sh
