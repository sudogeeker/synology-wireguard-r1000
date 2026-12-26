#!/bin/bash
# Test inputs stay in build/work. Only the interop guest gets a NIC, inside a private network namespace.
set -euo pipefail
cd "$(dirname "$0")/../.."
vm=$PWD/build/work/vm
kernel=$PWD/build/work/linux-4.4.x
rd=$vm/root
sdk=$PWD/build/sdk
phase=${1:-native}
case "$phase" in
    native|installer|install|boot1|boot2|disabled|removed|upgrade|incompatible|revoke|gateway|delay|watchdog|gui|gui2|guirevoke|interop) ;;
    *) exit 2 ;;
esac
exec 9>"$vm/guest.lock"
flock -n 9 || { echo 'The test disk is already in use' >&2; exit 1; }
rm -rf "$rd"
mkdir -p "$rd"/{bin,sbin,dev,proc,sys,run,tmp,lib/modules,lib64,etc,usr/local,root,var,volume}
fetch() {
    local digest path file
    while read -r digest path; do
        file=build/cache/${path##*/}
        if [[ ! -e $file ]];then
            curl -fsSL --retry 3 "https://deb.debian.org/debian/pool/main/$path" -o "$file.part"
            echo "$digest  $file.part" | sha256sum -c -
            mv "$file.part" "$file"
        fi
        echo "$digest  $file" | sha256sum -c -
        dpkg-deb -x "$file" "$rd"
    done < "$1"
}
fetch tests/qemu/debs.lock
if [[ $phase == interop ]];then
    fetch tests/e2e/debs.lock
elif [[ $phase == installer ]];then
    fetch <(awk '$2 ~ /\/libssl3_/ {print}' tests/e2e/debs.lock)
    fetch tests/qemu/nginx.lock
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o "$rd/test-scgi" ./tests/qemu/scgi
fi
rm -rf "${rd:?}/usr/share"
cp "$sdk/usr/bin/"{ip,bash,nsenter,unshare,flock} "$rd/usr/bin/"
cp -L "$sdk/usr/lib/x86_64-linux-gnu/ld-linux-x86-64.so.2" "$rd/lib64/"
for lib in libc.so.6 libselinux.so.1 libbpf.so.1 libelf.so.1 libmnl.so.0 libcap.so.2 libpcre2-8.so.0 libz.so.1 libzstd.so.1 libtinfo.so.6; do
    cp -L "$sdk/usr/lib/x86_64-linux-gnu/$lib" "$rd/lib/"
done
ln -s /usr/bin/busybox "$rd/bin/sh"
ln -s /usr/bin/bash "$rd/bin/bash"
ln -s xtables-legacy-multi "$rd/usr/sbin/iptables"
ln -s xtables-legacy-multi "$rd/usr/sbin/ip6tables"
cp build/out/{wg,wg-quick} "$rd/usr/bin/"
if [[ $phase == native ]];then
    cp build/out/synowg "$rd/usr/bin/"
fi
modules=(ipv6 udp_tunnel ip6_udp_tunnel veth x_tables ip_tables iptable_filter ip6_tables ip6table_filter
    nf_conntrack nf_defrag_ipv4 nf_conntrack_ipv4 xt_conntrack nf_nat nf_nat_ipv4 iptable_nat
    nf_nat_masquerade_ipv4 ipt_MASQUERADE)
if [[ $phase == interop ]];then
    modules+=(usb-common usbcore xhci-hcd xhci-pci mii usbnet cdc_ether)
fi
for mod in "${modules[@]}";do
    path=$(find "$kernel" -name "$mod.ko" -print -quit)
    x86_64-linux-gnu-strip --strip-debug -o "$rd/lib/modules/$mod.ko" "$path"
done
cp build/out/wireguard.ko "$rd/lib/modules/"
if [[ $phase == native || $phase == install || $phase == gui ]]; then
    # Corrupt only the throwaway guest's negative control. Leave the shipped module intact.
    python3 - "$rd/lib/modules" <<'PY'
from pathlib import Path
import sys

modules = Path(sys.argv[1])
ko = (modules / "wireguard.ko").read_bytes()
needle = b"vermagic=4.4.302+"
assert ko.count(needle) == 1
(modules / "mismatched.ko").write_bytes(ko.replace(needle, b"vermagic=4.4.301+"))
PY
fi
install -m 0755 tests/qemu/init "$rd/init"
install -m 0755 tests/qemu/peer.sh "$rd/peer.sh"
head -c 64 /dev/urandom > "$rd/seed"
browser_pid=
cleanup() {
    if [[ -n $browser_pid ]];then kill "$browser_pid" 2>/dev/null || :;fi
    rm -f "$rd/seed" "$vm/rd.gz" "$vm/browser.sock" "$rd/root/mirror.key"
    if [[ $phase == interop ]]; then
        rm -rf "${vm:?}/e2e" "${rd:?}/lab-keys"
    fi
}
trap cleanup EXIT
touch "$rd/synowg-lab"
if [[ $phase != native ]]; then
    # Run the real DSM SDK's read-only app privilege functions on synthetic accounts.
    # These libraries are confined to the disposable test image.
    for lib in libattr.so.1 libblkid.so.1 libboost_atomic.so.1.80.0 libboost_filesystem.so.1.80.0 \
            libicudata.so.64 libicui18n.so.64 libicuuc.so.64 libjson-c.so.2 libjson.so libpam.so.0 \
            libsqlite3.so.0 libsynoaccountdb.so.7 libsynoacl.so libsynobootseq.so.7 libsynocore.so.7 \
            libsynohacore.so.7 libsynosdk.so.7 libsynosystemd.so.7 libuuid.so.1; do
        cp -L "$sdk/usr/local/sysroot/usr/lib/$lib" "$rd/lib/"
    done
    for lib in libcrypt.so.1 libgcc_s.so.1 libm.so.6 libstdc++.so.6; do
        cp -L "$sdk/usr/lib/x86_64-linux-gnu/$lib" "$rd/lib/"
    done
    python3 tests/qemu/acl.py
    install -m 0755 tests/qemu/base.sh "$rd/base.sh"
    install -m 0755 tests/qemu/lifecycle.sh "$rd/lifecycle.sh"
    install -m 0644 tests/qemu/bridge.sh "$rd/bridge.sh"
    install -m 0644 artifacts/authorize.sh "$rd/authorize.sh"
    if [[ $phase != interop ]];then
        install -m 0755 tests/qemu/systemctl "$rd/usr/bin/systemctl"
    fi
    install -D -m 0755 tests/qemu/authenticate.cgi "$rd/usr/syno/synoman/webman/modules/authenticate.cgi"
    mkdir -p "$rd/fixture/target"
    tar -xf artifacts/SynoWG-r1000-DSM7.4-*.spk -C "$rd/fixture"
    tar -xf "$rd/fixture/package.tgz" -C "$rd/fixture/target"
    rm "$rd/fixture/package.tgz"
    sha256sum build/out/synowg | cut -d' ' -f1 > "$rd/expected.sha"
    if [[ $phase == installer ]];then
        install -m 0600 artifacts/SynoWG-install.sh "$rd/root/SynoWG-install.sh"
        install -m 0755 tests/qemu/installer.sh "$rd/lifecycle.sh"
        # Exercise an in-place update from the exact previously shipped bundle.
        previous() {
            local file="build/cache/SynoWG-install-1.0.0-$1.sh"
            if ! echo "$3  $file" | sha256sum -c - >/dev/null 2>&1;then
                curl -qfsS --retry 2 --max-time 120 -o "$file.part" \
                    "https://raw.githubusercontent.com/sudogeeker/synology-wireguard-r1000/$2/SynoWG-install.sh"
                echo "$3  $file.part" | sha256sum -c -
                mv "$file.part" "$file"
            fi
            install -m 0600 "$file" "$rd/root/$1.sh"
        }
        previous 0001 2c4f1c9ac51304e379b8160e4c29bc0d21e1038f de7bafab9d6d63883643409d469787afcfda9a2e0697d9794204108d33fa13a3
        previous 0002 22318bb77cae71367dcfd5fb7652aa87c169bb01 da522a311ce00d2e5ccb1311e29d8e62bf40fce20c9b56a9596b9380f8e78f48
        previous 0003 aa5ae4943b6252e8db76955920a0454131e9c02c a159cd4dfab73a1c99ba211d3272d0944d3a216ac502e2a07243cf6bd614f6c1
        previous 0004 950f98863427af6d1c648a41d0423fa83575bda7 70054e33a16ec3da262caf8e23ebf3d3441a2a1a1394b7dcf26566b1ea5627d4
        previous 0005 f99ee49239204e791bb37f8951f9149ae0038bd9 189b2f05d68d05c27fa4666f16e6d47eeaeab8116cba85246702556addb8f5cc
        # Mirror the build on the NIC-less guest's loopback with a disposable TLS identity.
        sysroot=$sdk/usr/local/sysroot/usr
        cp "$sysroot/syno-junior/bin/curl" "$rd/usr/bin/"
        cp -L "$sysroot/syno-junior/lib/libcurl.so.4" "$sysroot/lib/"libmbed{tls.so.14,x509.so.1,crypto.so.7} "$rd/lib/"
        openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:P-256 -x509 -nodes -days 2 \
            -subj '/CN=installer.test' -addext 'subjectAltName=DNS:installer.test' \
            -keyout "$rd/root/mirror.key" -out "$rd/root/mirror.crt"
        # The installer phase already runs as root. Adapt only the URL and this build's hash.
        bundle_hash=$(sha256sum artifacts/SynoWG-install.sh | cut -d' ' -f1)
        sed -nE '/^sudo .*curl .*SynoWG-install\.sh;/ {
            s|^sudo ||
            s#https://raw\.githubusercontent\.com/sudogeeker/synology-wireguard-r1000/([a-f0-9]{40}|installer)/#https://installer.test/#
            s/[a-f0-9]{64}/'"$bundle_hash"'/
            p
        }' README.md > "$rd/root/online.sh"
        [[ $(wc -l < "$rd/root/online.sh") == 1 ]]
        grep -qF 'https://installer.test/SynoWG-install.sh' "$rd/root/online.sh"
        sed -E 's/ --upgrade-helper//;s|/bin/sh "[^"]+"|& --repair|' "$rd/root/online.sh" > "$rd/root/online-repair.sh"
        grep -qF -- ' --repair' "$rd/root/online-repair.sh"
    elif [[ $phase == upgrade ]];then
        SOURCE_DATE_EPOCH=$(awk '/^export SOURCE_DATE_EPOCH/{print $4}' build/versions.mk)
        export SOURCE_DATE_EPOCH
        python3 tests/qemu/updates.py "$rd/updates"
        install -m 0755 tests/qemu/upgrade.sh "$rd/upgrade.sh"
    fi
fi
if [[ $phase == interop ]];then
    bash tests/e2e/prepare.sh
    # Single-use, synthetic PAM credential for the disposable lab administrator.
    # The guest gets only a shadow hash. Plaintext travels through a pipe to the test client.
    lab_login=$(openssl rand -hex 24)
    printf '%s\n' "$lab_login" | openssl passwd -6 -stdin > "$rd/lab-keys/admin.hash"
    chmod 0600 "$rd/lab-keys/admin.hash"
fi
(
    cd "$rd"
    find . -print0 | cpio --null --owner=0:0 -o -H newc | gzip -1 | "$vm/ramdisk" "$vm/ramdisk.key" > "$vm/rd.gz"
)
if [[ $phase == interop ]];then
    printf '%s\n' "$lab_login" | bash tests/e2e/run.sh
    unset lab_login
    exit 0
fi
disk=$vm/volume.img
if [[ $phase == upgrade || $phase == installer ]];then disk=$vm/$phase.img;fi
if [[ ! -e $disk || $phase == install || $phase == gui || $phase == upgrade || $phase == installer ]];then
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
