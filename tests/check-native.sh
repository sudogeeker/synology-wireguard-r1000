#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
mod=build/out/wireguard.ko
readelf -h "$mod" | grep -q 'Advanced Micro Devices X86-64'
readelf -h build/out/wg | grep -q 'Advanced Micro Devices X86-64'
readelf -h build/out/synowg-app-priv | grep -q 'Advanced Micro Devices X86-64'
readelf -d build/out/synowg-app-priv | grep -q 'libsynosdk.so.7'
readelf -Ws build/out/synowg-app-priv | grep -q 'SLIBAppPrivUidPrivGet'
[[ $(modinfo -F vermagic "$mod" | xargs) == '4.4.302+ SMP mod_unload' ]]
[[ $(modinfo -F version "$mod") == '1.0.20220627' ]]
[[ $(modinfo -F srcversion "$mod") =~ ^[A-F0-9]+$ ]]
modinfo -F parm "$mod" | grep -q '^synowg_owner:'
[[ $(modinfo -F depends "$mod" | tr , '\n' | sort | xargs) == 'ip6_udp_tunnel ipv6 udp_tunnel' ]]
symbols=build/sdk/usr/local/sysroot/usr/lib/modules/DSM-7.4/build/Module.symvers
awk 'NR==FNR {known[$2]=1;next} $7=="UND" && $5=="GLOBAL" && !known[$8] {
    print "Missing exported kernel symbol", $8; bad=1
} END {exit bad}' "$symbols" <(readelf -Ws "$mod")
if grep -aEq '/(var/)?run/wireguard/|wireguard-go|WG_QUICK_USERSPACE_IMPLEMENTATION' build/out/wg build/out/wg-quick; then
    echo 'Unexpected userspace WireGuard path in native tools' >&2
    exit 1
fi
if grep -Eq 'eval |resolvconf |route del|rule del' build/out/wg-quick; then
    exit 1
fi
bash -n build/out/wg-quick
runner=()
if [[ $(uname -m) != x86_64 ]]; then
    runner=(qemu-x86_64 -L build/sdk/usr/local/sysroot)
fi
"${runner[@]}" build/out/wg --version | grep 'v1.0.20260223'
echo 'Verified R1000 module, exported symbols, kernel-only tools'
