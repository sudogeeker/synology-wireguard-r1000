#!/bin/bash
# All networking, including dummy routes, services and sysctls, lives in this new namespace.
set -euo pipefail
cd "$(dirname "$0")/.."
base=$PWD
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
go test -c -o "$tmp/manager.test" ./internal/synowg
go build -o "$tmp/synowg" ./tools/synowg
if [[ $(uname -m) == x86_64 ]];then
    ln -s "$base/build/out/wg" "$tmp/wg"
else
    # qemu-user lacks generic netlink. Exercise the host kernel with the same patched C sources.
    mkdir "$tmp/tools"
    tar -xf build/cache/wireguard-tools-1.0.20260223.tar.gz --strip-components=1 -C "$tmp/tools"
    patch --fuzz=0 -s -d "$tmp/tools" -p1 < tools/kernel-only.patch
    make -s -j4 -C "$tmp/tools/src" wg WIREGUARD_TOOLS_VERSION=1.0.20260223
    cp "$tmp/tools/src/wg" "$tmp/wg"
fi
cp "$base/build/out/wg-quick" "$tmp/wg-quick"
before=$(ip -4 route show default)
forward=$(cat /proc/sys/net/ipv4/ip_forward)
root=()
if (( EUID!=0 ));then root=(sudo -n);fi
"${root[@]}" unshare --mount --net --pid --fork --mount-proc bash -euo pipefail -s -- "$tmp" <<'ISOLATED'
tmp=$1
mount --make-rprivate /
mount -t sysfs sysfs /sys
mount -t tmpfs tmpfs /run
test -z "$(ip route show default)"
ip link set lo up
ip netns add server
ip netns add home
ip link add client type veth peer name wan
ip link set wan netns server
ip address add 198.18.0.1/30 dev client
ip link set client up
ip route add default via 198.18.0.2
ip link add eth0 type veth peer name host
ip link set host netns home
ip address add 192.168.54.1/24 dev eth0
ip link set eth0 up
ip -n home addr add 192.168.54.2/24 dev host
ip -n home link set host up
ip -n home link set lo up
ip -n server link set lo up
ip -n server addr add 198.18.0.2/30 dev wan
ip -n server link set wan up
ip -n server link add wgserver type wireguard
ip -n server addr add 10.77.0.1/32 dev wgserver
ip -n server link set wgserver up
ip -n server route add 10.77.0.2/32 dev wgserver
ip -n server route add 192.168.54.0/24 dev wgserver
ip -n server -6 address add fd77::1/128 dev wgserver nodad
ip -n server -6 route add fd77::2/128 dev wgserver
iptables -P FORWARD DROP
iptables -A FORWARD -i client -o eth0 -j DROP
echo 0 > /proc/sys/net/ipv4/ip_forward
echo "Linux namespace test $(uname -r -m)"
install -d -m 0700 /run/test-tools
install -m 0755 "$tmp/wg" "$tmp/wg-quick" "$tmp/synowg" /run/test-tools/
export SYNOWG_TEST_BIN=/run/test-tools
"$tmp/manager.test" -test.v -test.run '^TestIsolatedLinux$' -test.timeout=240s
test "$(ip route show default | xargs)" = 'default via 198.18.0.2 dev client'
iptables -C FORWARD -i client -o eth0 -j DROP
if iptables-save | grep -Eq 'SW[FLN][0-9a-f]{14}';then exit 1;fi
if ip6tables-save | grep -Eq 'SW[FLN][0-9a-f]{14}';then exit 1;fi
ip netns del server
ip netns del home
ISOLATED
[[ $(ip -4 route show default) == "$before" ]]
[[ $(cat /proc/sys/net/ipv4/ip_forward) == "$forward" ]]
echo 'Verified host default route and IP forwarding unchanged'
