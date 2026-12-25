#!/bin/bash
# The host kernel supplies a stock WireGuard hub and an independent remote client.
# All interfaces and forwarding changes, including the VM tap, require a fresh namespace.
set -euo pipefail
cd "$(dirname "$0")/../.."
vm=$PWD/build/work/vm
work=$vm/e2e
[[ -f $vm/root/synowg-lab && -x $work/wg && -f $work/volume.img ]]
if [[ $# == 0 ]];then
    before=$(ip route show default)
    forwarding=$(cat /proc/sys/net/ipv4/ip_forward)
    root=()
    if (( EUID != 0 ));then root=(sudo -n);fi
    "${root[@]}" unshare --mount --net --pid --fork --kill-child --mount-proc \
        env -i PATH="$PATH" LC_ALL=C CHROMIUM="${CHROMIUM:-/usr/bin/chromium}" \
        FONTCONFIG_FILE="${FONTCONFIG_FILE:-/etc/fonts/fonts.conf}" \
        bash tests/e2e/run.sh "$(readlink /proc/self/ns/net)"
    [[ $(ip route show default) == "$before" && $(cat /proc/sys/net/ipv4/ip_forward) == "$forwarding" ]]
    echo 'SYNOWG TEST host routing and forwarding unchanged'
    exit 0
fi
[[ $$ == 1 && $EUID == 0 && $1 != "$(readlink /proc/self/ns/net)" ]]
mount --make-rprivate /
mount -t sysfs sysfs /sys
mount -t tmpfs tmpfs /run
mount -t tmpfs tmpfs /tmp
# A fresh namespace can contain down, kernel-created GRE templates.
[[ -z $(ip -o link show up) && -z $(ip route) && -z $(ip -6 route show default) ]]
umask 077
wg=$work/wg
kernel=$PWD/build/work/linux-4.4.x
touch /run/synowg-e2e
ip link set lo up
ip tuntap add dev nas0 mode tap
ip addr add 192.0.2.2/30 dev nas0
ip link set nas0 up
ip netns add client
client() { ip netns exec client "$@"; }
ip link add hub0 type veth peer name client0
ip link set client0 netns client
ip addr add 198.18.1.1/30 dev hub0
ip link set hub0 up
client ip link set lo up
client ip addr add 198.18.1.2/30 dev client0
client ip link set client0 up
echo 1 > /proc/sys/net/ipv4/ip_forward
for who in server client; do
    "$wg" genkey > "/run/$who.key"
    "$wg" pubkey < "/run/$who.key" > "$work/$who.pub"
done
ip link add hub type wireguard
ip address add 10.77.0.1/32 dev hub
"$wg" set hub listen-port 51820 private-key /run/server.key peer "$(cat "$work/client.pub")" allowed-ips 10.77.0.3/32
ip link set hub mtu 1392 up
ip route add 10.77.0.2/32 dev hub
ip route add 10.77.0.3/32 dev hub
client ip link add phone type wireguard
client ip addr add 10.77.0.3/32 dev phone
client "$wg" set phone private-key /run/client.key peer "$(cat "$work/server.pub")" \
    allowed-ips 10.77.0.1/32,10.77.0.2/32 endpoint 198.18.1.1:51820 persistent-keepalive 25
client ip link set phone mtu 1392 up
client ip route add 10.77.0.2/32 dev phone
echo "SYNOWG TEST independent WireGuard hub and client $(uname -r -m)"

wait_for() {
    for _ in $(seq 1 180); do
        if "$@" >/dev/null 2>&1;then return 0;fi
        if grep -q 'SYNOWG TEST lab .* failed at' "$log";then return 1;fi
        if ! kill -0 "$guest" 2>/dev/null;then return 1;fi
        if [[ -n ${browser:-} ]] && ! kill -0 "$browser" 2>/dev/null;then return 1;fi
        sleep .5
    done
    return 1
}
stage() {
    wait_for grep -qF "SYNOWG TEST $1" "$log" || {
        echo "Missing stage $1"
        tail -24 "$log"
        return 1
    }
}
https() {
    client curl -fsS --max-time 4 --noproxy '*' --cacert "$work/nas.crt" \
        "$@"
}
service() {
    https https://10.77.0.2:5001/index.html | grep -q 'SynoWG lab service'
}
idle() {
    if service 2>/dev/null;then exit 1;fi
    "$wg" show hub latest-handshakes | awk -v peer="$public" '$1==peer && $2==0 {ok=1} END{exit !ok}'
    echo 'SYNOWG TEST no new handshake or tunnel service'
}
verify() {
    wait_for service
    client ping -c 2 -W 4 10.77.0.2
    head -c 65536 /dev/urandom > /run/upload.bin
    expected=$(sha256sum /run/upload.bin | cut -d' ' -f1)
    [[ $(https --data-binary @/run/upload.bin https://10.77.0.2:5001/checksum.cgi) == "$expected" ]]
    [[ $(https https://10.77.0.2:5001/download.bin | sha256sum | cut -d' ' -f1) == "$(cat "$work/download.sha256")" ]]
    echo 'SYNOWG TEST two 65536-byte HTTPS payloads verified by SHA-256'
    client "$wg" show phone latest-handshakes | awk '$2>0 {ok=1} END{exit !ok}'
    "$wg" show hub latest-handshakes | awk -v peer="$public" '$1==peer && $2>0 {ok=1} END{exit !ok}'
    "$wg" show hub transfer | awk -v peer="$public" \
        '$1==peer && $2>0 && $3>0 {print "SYNOWG TEST stock Linux hub RX", $2, "TX", $3;ok=1} END{exit !ok}'
    echo 'SYNOWG TEST independent client reached guest HTTPS via the hub'
}
ssh_open() { timeout 2 bash -c 'exec 4<>/dev/tcp/192.0.2.1/22'; }
ssh_closed() {
    if ssh_open 2>/dev/null;then
        echo "Unexpected guest SSH listener"
        return 1
    fi
}
authorize() {
    node tests/browser/online.cjs fresh "$work" &
    browser=$!
    wait_for test -f "$work/initialize"
    echo ssh >&8
    stage "ssh open"
    awk '/^SYNOWG TEST ssh host/ {print "192.0.2.1", $5, $6}' "$log" | tr -d '\r' > "$work/known_hosts"
    ssh -F /dev/null -T -o UserKnownHostsFile="$work/known_hosts" -o StrictHostKeyChecking=yes \
        -o GlobalKnownHostsFile=/dev/null -o IdentitiesOnly=yes -o BatchMode=yes -o ConnectTimeout=10 \
        -i "$work/admin.key" root@192.0.2.1 /bin/sh -eu < artifacts/authorize.sh
    echo close >&8
    stage "one SSH initialization complete"
    ssh_closed
    touch "$work/closed"
    wait_for test -s "$work/nas.pub"
    public=$(cat "$work/nas.pub")
    [[ $public =~ ^[A-Za-z0-9+/]{43}=$ ]]
    "$wg" set hub peer "$public" allowed-ips 10.77.0.2/32
    touch "$work/paired"
    wait "$browser"
    browser=
}
for boot in fresh first second disabled pkgdisabled removed; do
    log=$vm/e2e-$boot.log
    echo "SYNOWG TEST starting guest $boot"
    if [[ $boot != fresh ]];then
        # New kernel peer state makes a prior handshake insufficient evidence.
        "$wg" set hub peer "$public" remove
        "$wg" set hub peer "$public" allowed-ips 10.77.0.2/32
    fi
    mkfifo "$work/$boot.control"
    exec 8<>"$work/$boot.control"
    timeout 310 qemu-system-x86_64 -M q35,accel=tcg -cpu max -smp 2 -m 1024 \
        -display none -serial stdio -monitor none -no-reboot \
        -netdev tap,id=isolated,ifname=nas0,script=no,downscript=no \
        -device qemu-xhci -device usb-net,netdev=isolated,mac=52:54:00:07:23:01 \
        -drive "file=$work/volume.img,format=raw,if=ide" \
        -kernel "$kernel/arch/x86/boot/bzImage" -initrd "$vm/rd.gz" \
        -append "console=ttyS0,115200 syno_ttyS0=serial,0x3f8 panic=1 rdinit=/init systemd.unified_cgroup_hierarchy=0 phase=$boot" \
        <&8 >"$log" 2>&1 &
    guest=$!
    stage "lab ready $boot"
    ssh_closed
    case "$boot" in
        fresh)
            authorize
            verify
            ;;
        first)
            verify
            echo recovery >&8
            stage 'real systemd recovered helper'
            verify
            ;;
        second)
            verify
            node tests/browser/online.cjs disable "$work"
            verify
            ;;
        disabled)
            stage 'boot disabled, encrypted profile retained'
            idle
            node tests/browser/online.cjs enable "$work"
            echo package-stop >&8
            stage 'package disabled with authorized boot profile'
            ;;
        pkgdisabled)
            stage 'inactive package prevented recovery'
            idle
            echo package-start >&8
            stage 'package restarted'
            verify
            node tests/browser/online.cjs disable "$work"
            node tests/browser/online.cjs revoke "$work"
            echo uninstall >&8
            stage 'uninstalled'
            ;;
        removed)
            stage 'no privileged service after reboot'
            idle
            ;;
    esac
    echo shutdown >&8
    wait "$guest"
    exec 8>&-
    grep 'SYNOWG TEST' "$log" | grep -v 'ssh host'
    grep -q "SYNOWG TEST $boot complete" "$log"
done
echo 'SYNOWG TEST interop PASS'
