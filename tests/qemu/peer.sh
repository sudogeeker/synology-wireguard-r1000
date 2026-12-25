#!/bin/bash
set -euo pipefail
[[ -e /synowg-lab ]] || exit 1
trap 'echo "SYNOWG TEST failed at line $LINENO"' ERR
for module in ipv6 udp_tunnel ip6_udp_tunnel veth; do
    insmod "/lib/modules/$module.ko"
done
if insmod /lib/modules/mismatched.ko; then exit 1; fi
test ! -e /sys/module/wireguard
dmesg > /run/kernel.log
grep -q "version magic '4.4.301+ .*should be '4.4.302+" /run/kernel.log
echo 'SYNOWG TEST kernel rejected mismatched module before loading the release module'
insmod /lib/modules/wireguard.ko
cat /sys/module/wireguard/version
test -s /sys/module/wireguard/srcversion
wg --version
ip link set lo up
ip netns add peer
ip link add lan type veth peer name wan
ip link set wan netns peer
ip addr add 198.18.0.1/30 dev lan
ip link set lan up
peer() { ip netns exec peer "$@"; }
peer ip addr add 198.18.0.2/30 dev wan
peer ip link set lo up
peer ip link set wan up
wg genkey > /run/client.key
wg genkey > /run/server.key
wg pubkey < /run/server.key > /run/server.pub
wg pubkey < /run/client.key > /run/client.pub
ip link add wg0 type wireguard
ip link set wg0 alias synowg-test
cat /sys/class/net/wg0/uevent
ip addr add 10.81.0.2/32 dev wg0 noprefixroute
wg set wg0 private-key /run/client.key peer "$(cat /run/server.pub)" allowed-ips 10.81.0.1/32 endpoint 198.18.0.2:51820 persistent-keepalive 25
ip link set wg0 mtu 1400 up
ip route add 10.81.0.1/32 dev wg0
peer ip link add wg1 type wireguard
peer ip addr add 10.81.0.1/32 dev wg1
peer wg set wg1 listen-port 51820 private-key /run/server.key peer "$(cat /run/client.pub)" allowed-ips 10.81.0.2/32
peer ip link set wg1 mtu 1400 up
peer ip route add 10.81.0.2/32 dev wg1
ip route get 10.81.0.1
ping -c 3 -W 4 10.81.0.1
peer ping -c 3 -W 4 10.81.0.2
wg show wg0 latest-handshakes | awk '$2>0 {ok=1} END {exit !ok}'
wg show wg0 transfer | awk '$2>0 && $3>0 {print "SYNOWG TEST client RX", $2, "TX", $3;ok=1} END {exit !ok}'
peer wg show wg1 transfer | awk '$2>0 && $3>0 {print "SYNOWG TEST server RX", $2, "TX", $3;ok=1} END {exit !ok}'
ip link del wg0
umask 077
cat > /run/quick0.conf <<EOF
[Interface]
PrivateKey = $(cat /run/client.key)
Address = 10.81.0.2/32
MTU = 1400

[Peer]
PublicKey = $(cat /run/server.pub)
AllowedIPs = 10.81.0.1/32
Endpoint = 198.18.0.2:51820
PersistentKeepalive = 25
EOF
wg-quick up /run/quick0.conf
wg-quick up /run/quick0.conf
ping -c 2 -W 4 10.81.0.1
peer ping -c 2 -W 4 10.81.0.2
wg show quick0 latest-handshakes | awk '$2>0 {ok=1} END {exit !ok}'
wg-quick down /run/quick0.conf
wg-quick down /run/quick0.conf
test ! -e /sys/class/net/quick0
test ! -e /run/synowg-quick/quick0.json
if iptables -S | grep -q SWF; then exit 1; fi
rm /run/quick0.conf
echo "SYNOWG TEST native wg-quick handshake, bidirectional data and repeat up/down"
peer ip link del wg1
ip netns del peer
for _ in 1 2 3;do
    ip link add wg0 type wireguard
    ip link set wg0 up
    wg show wg0 public-key >/dev/null
    ip link del wg0
done
echo "SYNOWG TEST three repeated create/up/delete cycles"
