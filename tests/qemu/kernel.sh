#!/bin/bash
# Optional isolated test kernel. No DSM firmware, installation image or signing material required.
set -euo pipefail
cd "$(dirname "$0")/../.."
root=$PWD
vm=$root/build/work/vm
sdk=${SDK:-$root/build/sdk}
src=$root/build/work/linux-4.4.x
hydrogen=$sdk/usr/local/sysroot/usr/include/hydrogen
archive=build/cache/linux-4.4.x.txz
digest=b5f45017809b5f1cbf4258a561039a2bbf72b1b385026793d0417c68aa061290
install -d -m 0700 "$vm"
if [[ ! -f $archive ]] || ! echo "$digest  $archive" | sha256sum -c --status; then
    tmp=$(mktemp "$archive.XXXXXXXX")
    trap 'rm -f "$tmp"' EXIT
    curl -fsSL --proto '=https' --proto-redir '=https' --retry 4 -o "$tmp" \
        'https://global.synologydownload.com/download/ToolChain/Synology%20NAS%20GPL%20Source/7.4-90080/r1000/linux-4.4.x.txz'
    echo "$digest  $tmp" | sha256sum -c -
    mv -f "$tmp" "$archive"
    trap - EXIT
fi
echo "Verified $archive"
if [[ ! -e $vm/prepared ]]; then
    rm -rf "$src"
    tar -xJf "$archive" -C build/work
    cd "$src"
    cmp synoconfigs/r1000 "$sdk/usr/local/sysroot/usr/lib/modules/DSM-7.4/build/.config"
    cp synoconfigs/r1000 .config
    # Populate the upstream SynoBuildConf/build placeholders with our own lab inputs.
    cp "$hydrogen/hydrogen.h" include/crypto/
    cp -r "$hydrogen/impl" "$hydrogen/hydrogen.c" crypto/hydrogen/
    gcc -O2 -I"$hydrogen" "$root/tests/qemu/ramdisk.c" "$hydrogen/hydrogen.c" -o "$vm/ramdisk"
    rm -f "$vm/ramdisk.key"
    public=$("$vm/ramdisk" "$vm/ramdisk.key")
    sed -i "s/__RAMDISK_SIGN_PUBLIC_KEY__/$public/" init/initramfs.c
    number=$(shuf -i 1001-2147483647 -n 1)
    sed -i "s/__DECOMPRESSION_TYPE__/$number/" arch/x86/boot/compressed/head_64.S lib/synolib/syno_kexec_test.c
    for purpose in signing_key trusted_certificates untrusted_certificates; do
        openssl req -new -x509 -newkey rsa:3072 -nodes -days 30 \
            -subj "/CN=SynoWG QEMU $purpose/" -outform DER -out "certs/$purpose" -keyout /dev/null \
            2>"$vm/openssl.log"
    done
    touch "$vm/prepared"
fi
cd "$src"
export ARCH=x86_64 CROSS_COMPILE=x86_64-linux-gnu- LOCALVERSION=+
cc=${KERNEL_CC:-x86_64-linux-gnu-gcc-12}
make CC="$cc" olddefconfig
cmp .config synoconfigs/r1000
make CC="$cc" -j"${JOBS:-3}" bzImage modules
test "$(cat include/config/kernel.release)" = 4.4.302+
