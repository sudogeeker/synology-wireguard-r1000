#!/bin/bash
# Test inputs stay in build/work. No virtual NIC, host mount, host block device or management port.
set -euo pipefail
cd "$(dirname "$0")/../.."
vm=$PWD/build/work/vm
kernel=$PWD/build/work/linux-4.4.x
rd=$vm/root
sdk=$PWD/build/sdk
phase=${1:-native}
case "$phase" in
    native|install|boot1|boot2|disabled|removed|upgrade|incompatible|revoke|gateway) ;;
    *) exit 2 ;;
esac
rm -rf "$rd"
mkdir -p "$rd"/{bin,sbin,dev,proc,sys,run,tmp,lib/modules,lib64,etc,usr/local,root,var,volume}
while read -r digest path; do
    file=build/cache/${path##*/}
    if [[ ! -e $file ]];then
        curl -fsSL --retry 3 "https://deb.debian.org/debian/pool/main/$path" -o "$file"
    fi
    echo "$digest  $file" | sha256sum -c -
    dpkg-deb -x "$file" "$rd"
done < tests/qemu/debs.lock
rm -rf "${rd:?}/usr/share"
cp "$sdk/usr/bin/"{ip,bash,nsenter,unshare} "$rd/usr/bin/"
cp -L "$sdk/usr/lib/x86_64-linux-gnu/ld-linux-x86-64.so.2" "$rd/lib64/"
for lib in libc.so.6 libselinux.so.1 libbpf.so.1 libelf.so.1 libmnl.so.0 libcap.so.2 libpcre2-8.so.0 libz.so.1 libzstd.so.1 libtinfo.so.6; do
    cp -L "$sdk/usr/lib/x86_64-linux-gnu/$lib" "$rd/lib/"
done
ln -s /usr/bin/busybox "$rd/bin/sh"
ln -s /usr/bin/bash "$rd/bin/bash"
ln -s xtables-legacy-multi "$rd/usr/sbin/iptables"
cp build/out/{wg,wg-quick} "$rd/usr/bin/"
for mod in ipv6 udp_tunnel ip6_udp_tunnel veth x_tables ip_tables iptable_filter nf_conntrack nf_defrag_ipv4 nf_conntrack_ipv4 xt_conntrack nf_nat nf_nat_ipv4 iptable_nat nf_nat_masquerade_ipv4 ipt_MASQUERADE;do
    path=$(find "$kernel" -name "$mod.ko" -print -quit)
    x86_64-linux-gnu-strip --strip-debug -o "$rd/lib/modules/$mod.ko" "$path"
done
cp build/out/wireguard.ko "$rd/lib/modules/"
install -m 0755 tests/qemu/init "$rd/init"
install -m 0755 tests/qemu/peer.sh "$rd/peer.sh"
head -c 64 /dev/urandom > "$rd/seed"
trap 'rm -f "$rd/seed" "$vm/rd.gz"' EXIT
touch "$rd/synowg-lab"
if [[ $phase != native ]]; then
    install -m 0755 tests/qemu/lifecycle.sh "$rd/lifecycle.sh"
    install -m 0755 tests/qemu/systemctl "$rd/usr/bin/systemctl"
    install -D -m 0755 tests/qemu/authenticate.cgi "$rd/usr/syno/synoman/webman/modules/authenticate.cgi"
    mkdir -p "$rd/fixture/target"
    tar -xf artifacts/SynoWG-r1000-DSM7.4-*.spk -C "$rd/fixture"
    tar -xf "$rd/fixture/package.tgz" -C "$rd/fixture/target"
    rm "$rd/fixture/package.tgz"
    sha256sum build/out/synowg | cut -d' ' -f1 > "$rd/expected.sha"
    if [[ -e $vm/update.swu ]];then cp "$vm/update.swu" "$rd/update.swu";fi
fi
(
    cd "$rd"
    find . -print0 | cpio --null --owner=0:0 -o -H newc | gzip -1 | "$vm/ramdisk" "$vm/ramdisk.key" > "$vm/rd.gz"
)
if [[ ! -e $vm/volume.img || $phase == install ]];then
    truncate -s 160M "$vm/volume.img"
    mkfs.ext4 -q -F -O ^metadata_csum_seed,^orphan_file "$vm/volume.img"
fi
timeout 200 qemu-system-x86_64 -M q35,accel=tcg -cpu max -smp 2 -m 1024 \
    -nic none -display none -serial stdio -monitor none -no-reboot \
    -drive "file=$vm/volume.img,format=raw,if=ide" \
    -kernel "$kernel/arch/x86/boot/bzImage" -initrd "$vm/rd.gz" \
    -append "console=ttyS0,115200 syno_ttyS0=serial,0x3f8 panic=1 rdinit=/init phase=$phase" \
    > "$vm/$phase.log" 2>&1
grep 'SYNOWG TEST' "$vm/$phase.log"
grep -q "SYNOWG TEST $phase PASS" "$vm/$phase.log"
