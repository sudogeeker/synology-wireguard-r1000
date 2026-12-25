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
    native|install|boot1|boot2|disabled|removed|upgrade|incompatible|revoke|gateway|delay|trial|gui|gui2|guirevoke) ;;
    *) exit 2 ;;
esac
exec 9>"$vm/guest.lock"
flock -n 9 || { echo 'The test disk is already in use' >&2; exit 1; }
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
ln -s xtables-legacy-multi "$rd/usr/sbin/ip6tables"
cp build/out/{wg,wg-quick} "$rd/usr/bin/"
for mod in ipv6 udp_tunnel ip6_udp_tunnel veth x_tables ip_tables iptable_filter ip6_tables ip6table_filter nf_conntrack nf_defrag_ipv4 nf_conntrack_ipv4 xt_conntrack nf_nat nf_nat_ipv4 iptable_nat nf_nat_masquerade_ipv4 ipt_MASQUERADE;do
    path=$(find "$kernel" -name "$mod.ko" -print -quit)
    x86_64-linux-gnu-strip --strip-debug -o "$rd/lib/modules/$mod.ko" "$path"
done
cp build/out/wireguard.ko "$rd/lib/modules/"
install -m 0755 tests/qemu/init "$rd/init"
install -m 0755 tests/qemu/peer.sh "$rd/peer.sh"
head -c 64 /dev/urandom > "$rd/seed"
browser_pid=
cleanup() {
    if [[ -n $browser_pid ]];then kill "$browser_pid" 2>/dev/null || :;fi
    rm -f "$rd/seed" "$vm/rd.gz" "$vm/browser.sock"
}
trap cleanup EXIT
touch "$rd/synowg-lab"
if [[ $phase != native ]]; then
    install -m 0755 tests/qemu/lifecycle.sh "$rd/lifecycle.sh"
    install -m 0644 tests/qemu/bridge.sh "$rd/bridge.sh"
    install -m 0644 artifacts/authorize.sh "$rd/authorize.sh"
    install -m 0755 tests/qemu/systemctl "$rd/usr/bin/systemctl"
    install -D -m 0755 tests/qemu/authenticate.cgi "$rd/usr/syno/synoman/webman/modules/authenticate.cgi"
    mkdir -p "$rd/fixture/target"
    tar -xf artifacts/SynoWG-r1000-DSM7.4-*.spk -C "$rd/fixture"
    tar -xf "$rd/fixture/package.tgz" -C "$rd/fixture/target"
    rm "$rd/fixture/package.tgz"
    sha256sum build/out/synowg | cut -d' ' -f1 > "$rd/expected.sha"
    if [[ $phase == upgrade ]];then
        SOURCE_DATE_EPOCH=$(awk '/^export SOURCE_DATE_EPOCH/{print $4}' build/versions.mk)
        export SOURCE_DATE_EPOCH
        python3 tests/qemu/updates.py "$rd/updates"
        install -m 0755 tests/qemu/upgrade.sh "$rd/upgrade.sh"
    fi
fi
(
    cd "$rd"
    find . -print0 | cpio --null --owner=0:0 -o -H newc | gzip -1 | "$vm/ramdisk" "$vm/ramdisk.key" > "$vm/rd.gz"
)
disk=$vm/volume.img
if [[ $phase == upgrade ]];then disk=$vm/upgrade.img;fi
if [[ ! -e $disk || $phase == install || $phase == gui || $phase == upgrade ]];then
    truncate -s 160M "$disk"
    mkfs.ext4 -q -F -O ^metadata_csum_seed,^orphan_file "$disk"
fi
serial=()
boot_args=
if [[ $phase == gui* ]];then
    rm -f "$vm/browser.sock"
    node tests/browser/guest.cjs "$phase" "$vm" > "$vm/$phase-browser.log" 2>&1 &
    browser_pid=$!
    for _ in $(seq 1 50);do
        if [[ -S $vm/browser.sock ]];then break;fi
        sleep .1
    done
    [[ -S $vm/browser.sock ]] || { cat "$vm/$phase-browser.log"; exit 1; }
    serial=(-serial "unix:$vm/browser.sock")
    boot_args=syno_ttyS1=serial,0x2f8
fi
timeout 300 qemu-system-x86_64 -M q35,accel=tcg -cpu max -smp 2 -m 1024 \
    -nic none -display none -serial stdio "${serial[@]}" -monitor none -no-reboot \
    -drive "file=$disk,format=raw,if=ide" \
    -kernel "$kernel/arch/x86/boot/bzImage" -initrd "$vm/rd.gz" \
    -append "console=ttyS0,115200 syno_ttyS0=serial,0x3f8 $boot_args panic=1 rdinit=/init phase=$phase" \
    > "$vm/$phase.log" 2>&1
if [[ -n $browser_pid ]];then
    wait "$browser_pid" || { cat "$vm/$phase-browser.log"; exit 1; }
    browser_pid=
    cat "$vm/$phase-browser.log"
fi
grep 'SYNOWG TEST' "$vm/$phase.log"
grep -q "SYNOWG TEST $phase PASS" "$vm/$phase.log"
