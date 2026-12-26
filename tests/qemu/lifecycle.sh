#!/bin/bash
# Only run inside the isolated VM. /usr/local, the service and the application persist on its own disk.
set -euo pipefail
[[ -e /synowg-lab && -b /dev/sata1 ]] || exit 1
trap 'echo "SYNOWG TEST failure at line $LINENO"; if [[ -f /run/error ]];then cat /run/error;fi' ERR
phase=$1
browser=false
case "$phase" in
    gui) browser=true; phase=install ;;
    gui2) browser=true; phase=boot2 ;;
    guirevoke) browser=true; phase=revoke ;;
esac
if $browser;then
    # shellcheck source=tests/qemu/bridge.sh
    source /bridge.sh
fi
pkg=/var/packages/SynoWG
admin=/usr/local/bin/synowg
app=$pkg/target
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
umask 022
export SYNOPKG_PKGDEST=$app SYNOPKG_PKGVAR=$pkg/var SYNOPKG_DSM_ARCH=r1000
SYNOPKG_PKGVER=$(awk -F'"' '/^version=/ {print $2}' /fixture/INFO)
export SYNOPKG_PKGVER SYNOPKG_PKG_STATUS=START
export REQUEST_METHOD=POST SERVER_PROTOCOL=HTTP/1.1 HTTP_HOST=nas.test:5001 HTTPS=on
export GATEWAY_INTERFACE=CGI/1.1 SERVER_PORT=5001 HTTP_ORIGIN=https://nas.test:5001
export SCRIPT_NAME=/webman/3rdparty/SynoWG/index.cgi SERVER_NAME=nas.test REQUEST_URI=/webman/3rdparty/SynoWG/index.cgi
export REMOTE_ADDR=192.0.2.2 REMOTE_PORT=50102 SERVER_ADDR=192.0.2.1 CONTENT_TYPE=application/json HTTP_X_SYNOWG=1
export HTTP_COOKIE=id=test-admin-a
if [[ $phase == upgrade ]];then exec /bin/bash /upgrade.sh;fi
package() {
    su -s /bin/sh SynoWG -c "$pkg/scripts/$1 ${2:-}"
}
rpc() {
    export CONTENT_LENGTH=${#1}
    printf '%s' "$1" | su -s /bin/sh http -c "$app/ui/index.cgi" > /run/response
}
expect() {
    if ! grep -qF "$1" /run/response;then
        echo "SYNOWG TEST missing response field $1"
        grep -o '"error":"[^"]*"' /run/response || :
        return 1
    fi
}
call() {
    rpc "$1"
    expect '"ok":true'
}
action() {
    call "{\"action\":\"$1\",\"name\":\"wg0\"}"
}
extract() {
    grep -o "\"$1\":\"[^\"]*\"" /run/response | head -1 | cut -d'"' -f4
}
wait_for() {
    for _ in $(seq 1 45); do
        if "$@" >/dev/null 2>&1;then return;fi
        sleep 1
    done
    return 1
}
assert_absent() {
    [[ ! -e /usr/local/libexec/synowg && ! -e /etc/systemd/system/synowg-helper.service ]]
    [[ ! -L /etc/systemd/system/multi-user.target.wants/synowg-helper.service ]]
    [[ ! -L /usr/local/bin/synowg && ! -S /run/synowg/local.sock && ! -e /volume/enabled ]]
}
if [[ $phase == removed ]];then
    assert_absent
    [[ ! -e $pkg && ! -e /usr/local/etc/synowg ]]
    echo 'SYNOWG TEST no privileged entry or data after uninstall and guest reboot'
    exit 0
fi
if [[ $phase == install ]];then
    cp -r /fixture "$pkg"
    mkdir -p "$pkg/var"
    chown -R 103:103 "$pkg"
    package preinst
    package postinst
    package start-stop-status start
    package start-stop-status status
    touch /run/pkg.active
    mv /etc/synoappprivilege.db /run/rules.db
    rpc '{"action":"status"}'
    expect 'Status: 403'
    cp /acl-empty.db /etc/synoappprivilege.db
    rpc '{"action":"status"}'
    expect '"code":"INITIALIZE"'
    mv /run/rules.db /etc/synoappprivilege.db
    echo 'SYNOWG TEST missing application policy database denied, administrator-only default verified'
    rpc '{"action":"status"}'
    expect '"code":"INITIALIZE"'
    expect '"system":"7.4.1-90080-2 x86_64 4.4.302+"'
    test ! -e /sys/module/wireguard
    rpc '{"action":"up","name":"wg0"}'
    expect '"ok":false'
    echo 'SYNOWG TEST SPK as package UID, pre-authorization read only'
    if $browser;then browser_page setup;fi
    cp "$app/bin/synowg" /root/authorize
    chmod 0700 /root/authorize
    echo "$(cat /expected.sha)  /root/authorize" | sha256sum -c -
    mv /lib/modules/udp_tunnel.ko /run/udp_tunnel.ko
    if /root/authorize authorize > /run/error 2>&1;then exit 1;fi
    grep -q 'dependency udp_tunnel' /run/error
    assert_absent
    mv /run/udp_tunnel.ko /lib/modules/udp_tunnel.ko
    # Substitute the negative control at the guest kernel boundary, after helper validation.
    loader=$(command -v insmod)
    mv "$loader" /run/insmod
    cat > "$loader" <<'LOADER'
#!/bin/sh
case "$1" in
    */wireguard.ko) exec /usr/bin/busybox insmod /lib/modules/mismatched.ko ;;
    *) exec /usr/bin/busybox insmod "$@" ;;
esac
LOADER
    chmod 0755 "$loader"
    if /root/authorize authorize > /run/error 2>&1;then exit 1;fi
    grep -q 'wireguard.ko rejected by kernel' /run/error
    assert_absent
    test ! -e /sys/module/wireguard
    mv -f /run/insmod "$loader"
    echo 'SYNOWG TEST kernel rejection returned nonzero and rolled back authorization'
    touch /run/reject-helper-start
    if /root/authorize authorize > /run/error 2>&1;then exit 1;fi
    grep -q 'cannot start synowg-helper.service' /run/error
    assert_absent
    [[ ! -e /sys/module/wireguard && ! -e /usr/local/etc/synowg && ! -e /run/synowg ]]
    rm /run/reject-helper-start
    echo 'SYNOWG TEST systemd 219-style enable then failed start rolled back unit, module and data'
    : > /run/error
    # The lab is already UID 0. Exercise the exact release command with a local sudo fixture.
    sudo() { [[ $1 == /bin/sh && $2 == -eu && $# == 2 ]] && "$@"; }
    # shellcheck disable=SC1091
    source /authorize.sh
    # shellcheck disable=SC1091
    source /authorize.sh
    rm /root/authorize
    echo 'SYNOWG TEST missing dependency rollback, initial and repeat authorization'
else
    package start-stop-status start
    touch /run/pkg.active
    test -f /volume/enabled
    if [[ $phase == incompatible ]];then echo 'unique="synology_r1000nk_ds725+"' > /etc.defaults/synoinfo.conf;fi
    systemctl start synowg-helper.service
fi
wait_for test -S /run/synowg/local.sock
if [[ $phase == incompatible ]];then
    sleep 7
    if "$admin" preflight > /run/error 2>&1;then exit 1;fi
    grep -q 'r1000' /run/error
    [[ ! -e /sys/class/net/wg0 && -e /usr/local/etc/synowg/wg0.sealed ]]
    echo 'SYNOWG TEST incompatible platform blocks startup and preserves sealed profile'
    exit 0
fi
if [[ $phase == disabled || $phase == revoke ]];then
    sleep 7
    [[ ! -e /sys/class/net/wg0 ]]
    echo 'SYNOWG TEST disabled tunnel remains down on boot'
    if [[ $phase == disabled ]];then exit 0;fi
    "$admin" preflight
    ip netns add other
    ip -n other link add shared0 type wireguard
    test "$(cat /sys/module/wireguard/refcnt)" -gt 0
    if package preuninst;then exit 1;fi
    # Simulate a service manager leaving the enable symlink behind on disable.
    touch /run/leave-wants
    if $browser;then
        browser_page revoke
    else
        rpc '{"action":"revoke","confirm":"PURGE"}'
        expect '"code":"LOGIN_AGAIN"'
        HTTP_COOKIE=id=test-admin-b call '{"action":"revoke","confirm":"PURGE"}'
    fi
    wait_for test ! -e /usr/local/libexec/synowg
    assert_absent
    ip -n other link show shared0 > /dev/null
    ip netns exec other wg show shared0 public-key > /dev/null
    ip netns del other
    echo 'SYNOWG TEST retained shared module for a peer in another namespace'
    export SYNOPKG_PKG_STATUS=UNINSTALL
    package start-stop-status stop
    package preuninst
    package postuninst
    rm -rf "$pkg"
    echo 'SYNOWG TEST GUI revocation, explicit purge and uninstall'
    exit 0
fi
if [[ $phase == delay ]];then
    wait_for grep -q "wg0 retry failed" /usr/local/etc/synowg/events.log
    [[ ! -e /sys/class/net/wg0 ]]
    echo "198.18.0.2 server.test" > /etc/hosts
    echo 'SYNOWG TEST deferred DNS resolution, incomplete interface removed and retry scheduled'
fi
if [[ $phase == install ]];then
    HTTP_COOKIE='' rpc '{"action":"status"}'
    expect 'Status: 403'
    HTTP_COOKIE=id=test-user rpc '{"action":"status"}'
    expect 'Status: 403'
    HTTP_COOKIE=id=test-denied rpc '{"action":"status"}'
    expect 'Status: 403'
    REMOTE_ADDR=198.51.100.8 rpc '{"action":"status"}'
    expect 'Status: 403'
    check=/usr/local/libexec/synowg/current/synowg-app-priv
    mv "$check" "$check.saved"
    rpc '{"action":"status"}'
    expect 'Status: 403'
    mv "$check.saved" "$check"
    echo 'SYNOWG TEST DSM SDK rejected denied administrator and address, helper independently enforced access'
    HTTP_COOKIE=id=expired rpc '{"action":"status"}'
    expect 'Status: 403'
    HTTP_ORIGIN=https://another.test rpc '{"action":"status"}'
    expect 'Status: 403'
    call '{"action":"preflight"}'
    expect '"moduleReady":true'
    rpc '{"action":"import","name":"wg0","config":"[Interface]\nPostUp = false\n"}'
    expect '"ok":false'
    if ! $browser;then
        call '{"action":"new","name":"wg0","config":"[Interface]\nAddress = 10.77.0.2/32\nMTU = 1392\n"}'
        action status
        extract publicKey > /volume/client.pub
    fi
    echo 'SYNOWG TEST non-admin, expired session, cross-origin and hook rejected'
fi
ip link set lo up
insmod /lib/modules/veth.ko
ip netns add server
ip link add eth0 type veth peer name wan
ip link set wan netns server
ip addr add 198.18.0.1/30 dev eth0
ip link set eth0 up
ip route add default via 198.18.0.2
peer() { ip netns exec server "$@"; }
peer ip link set lo up
peer ip addr add 198.18.0.2/30 dev wan
peer ip link set wan up
if [[ $phase == install ]];then
    umask 077
    wg genkey > /volume/server.key
    wg pubkey < /volume/server.key > /volume/server.pub
    wg genkey > /volume/remote.key
    wg pubkey < /volume/remote.key > /volume/remote.pub
    umask 022
fi
if [[ $phase == install ]] && ! $browser;then
    call "{\"action\":\"edit\",\"name\":\"wg0\",\"config\":\"[Interface]\\nAddress = 10.77.0.2/32\\nMTU = 1392\\n[Peer]\\nPublicKey = $(cat /volume/server.pub)\\nAllowedIPs = 10.77.0.1/32, 10.77.0.3/32\\nPersistentKeepalive = 25\\nEndpoint = server.test:51820\\n\"}"
    rpc '{"action":"enable","name":"wg0"}'
    expect '"ok":false'
elif [[ $phase != install ]];then
    wait_for test -e /sys/class/net/wg0
fi
peer ip link add wgserver type wireguard
peer ip addr add 10.77.0.1/32 dev wgserver
peer wg set wgserver private-key /volume/server.key listen-port 51820
if [[ -s /volume/client.pub ]];then
    peer wg set wgserver peer "$(cat /volume/client.pub)" allowed-ips 10.77.0.2/32,192.168.54.0/24
fi
peer ip link set wgserver up
peer ip route add 10.77.0.2/32 dev wgserver
if [[ $phase == install ]] && $browser;then
    browser_page configure "$(cat /volume/server.pub)"
    echo 'SYNOWG TEST Chromium used packaged CGI for configuration, handshake, live watchdog settings, startup and backup'
    echo 'SYNOWG TEST GUI encrypted restore, hook rejection, .conf import, PSK redaction, multiple tunnels and peer changes'
elif [[ $phase == install ]];then
    action preview
    ticket=$(extract token)
    call "{\"action\":\"up\",\"name\":\"wg0\",\"token\":\"$ticket\"}"
    call '{"action":"test","name":"wg0","target":"10.77.0.1"}'
    action enable
    action status
    expect '"enabled":true'
    expect '"state":"recent"'
    expect '"result":"reachable"'
    if grep -qiE 'PrivateKey|PresharedKey' /run/response;then exit 1;fi
    rpc '{"action":"backup","name":"wg0"}'
    expect '"code":"LOGIN_AGAIN"'
    HTTP_COOKIE=id=test-admin-b action backup
    echo 'SYNOWG TEST admin CGI create -> edit -> preview -> up -> test -> enable -> encrypted backup'
    peer httpd -u http:http -p 10.77.0.1:8180 -h /srv
    index=$(cat /sys/class/net/wg0/ifindex)
    "$admin" test wg0 10.77.0.1:8180
    "$admin" target wg0 10.77.0.1
    "$admin" test wg0
    [[ $index == "$(cat /sys/class/net/wg0/ifindex)" ]]
    echo 'SYNOWG TEST optional TCP and ICMP probes left the running tunnel intact'
fi
httpd -u http:http -p 8181 -h /srv
wait_for peer ping -c 1 -W 2 10.77.0.2
peer wget -q -T 6 -O - http://10.77.0.2:8181/ | grep 'SynoWG lab service'
peer wg show wgserver latest-handshakes | awk '$2>0 {ok=1}END{exit !ok}'
peer wg show wgserver transfer | awk '$2>0 && $3>0 {print "SYNOWG TEST peer RX", $2, "TX", $3;ok=1} END{exit !ok}'
ip route show default | grep 'via 198.18.0.2 dev eth0'
echo "SYNOWG TEST peer handshake, bidirectional data and NAS lab HTTP service OK"
if [[ $phase == install || $phase == boot1 || $phase == boot2 ]];then
    # The independent client's only WG peer is the hub. Only the hub forwards.
    original_forward=$(cat /proc/sys/net/ipv4/ip_forward)
    ip netns add remote
    remote() { ip netns exec remote "$@"; }
    peer ip link add transit type veth peer name uplink
    peer ip link set uplink netns remote
    peer ip addr add 198.18.1.1/30 dev transit
    peer ip link set transit up
    peer wg set wgserver peer "$(cat /volume/remote.pub)" allowed-ips 10.77.0.3/32
    peer ip route add 10.77.0.3/32 dev wgserver
    peer sysctl -w net.ipv4.ip_forward=1
    remote ip link set lo up
    remote ip addr add 198.18.1.2/30 dev uplink
    remote ip link set uplink up
    remote ip link add wgclient type wireguard
    remote ip addr add 10.77.0.3/32 dev wgclient
    remote wg set wgclient private-key /volume/remote.key peer "$(cat /volume/server.pub)" \
        allowed-ips 10.77.0.1/32,10.77.0.2/32 endpoint 198.18.1.1:51820 persistent-keepalive 25
    remote ip link set wgclient up
    remote ip route add 10.77.0.2/32 dev wgclient
    remote ping -c 2 -W 4 10.77.0.2
    remote wget -q -T 6 -O - http://10.77.0.2:8181/ | grep 'SynoWG lab service'
    ping -c 1 -W 4 10.77.0.3
    remote wg show wgclient latest-handshakes | awk '$2>0 {ok=1} END{exit !ok}'
    remote wg show wgclient transfer | awk '$2>0 && $3>0 {print "SYNOWG TEST client via hub RX", $2, "TX", $3;ok=1} END{exit !ok}'
    test "$original_forward" = "$(cat /proc/sys/net/ipv4/ip_forward)"
fi
if [[ $phase == delay ]];then
    index=$(cat /sys/class/net/wg0/ifindex)
    peer ip link set wan down
    sleep 7
    peer ip link set wan up
    wait_for peer ping -c 1 -W 2 10.77.0.2
    test "$index" = "$(cat /sys/class/net/wg0/ifindex)"
    echo 'SYNOWG TEST network reconnected without rebuilding the tunnel'
    ip link del wg0
    wait_for test -e /sys/class/net/wg0
    test "$index" != "$(cat /sys/class/net/wg0/ifindex)"
    wait_for peer ping -c 1 -W 2 10.77.0.2
    echo 'SYNOWG TEST recovered disappeared interface and handshake'
    failures() { grep -c "wg0 retry failed" /usr/local/etc/synowg/events.log; }
    was=$(failures)
    : > /etc/hosts
    ip link del wg0
    pending() { [[ $(failures) -gt $was ]]; }
    wait_for pending
    "$admin" disable wg0
    current=$(failures)
    echo "198.18.0.2 server.test" > /etc/hosts
    sleep 12
    [[ ! -e /sys/class/net/wg0 && $(failures) == "$current" ]]
    echo 'SYNOWG TEST disabling during DNS failure cancelled retries even after name resolution returned'
    "$admin" up wg0
    "$admin" test wg0
    "$admin" enable wg0
    index=$(cat /sys/class/net/wg0/ifindex)
    # Simulated version metadata change only. The running GPL kernel stays the same.
    sed -i 's/smallfixnumber="2"/smallfixnumber="3"/' /etc.defaults/VERSION
    rechecked() { "$admin" --json status | grep -q '7.4.1-90080-3 x86_64 4.4.302+'; }
    wait_for rechecked
    wait_for peer ping -c 1 -W 2 10.77.0.2
    test "$index" != "$(cat /sys/class/net/wg0/ifindex)"
    echo 'SYNOWG TEST simulated DSM revision change repeated compatibility checks and restored verified tunnel'
fi
if [[ $phase == gateway ]];then
    ip netns add home
    ip link add lan0 type veth peer name pc
    ip link set pc netns home
    ip addr add 192.168.54.1/24 dev lan0
    ip link set lan0 up
    ip -n home addr add 192.168.54.2/24 dev pc
    ip -n home link set lo up
    ip -n home link set pc up
    peer ip route add 192.168.54.0/24 dev wgserver
    forward=$(cat /proc/sys/net/ipv4/ip_forward)
    lan_forward=$(cat /proc/sys/net/ipv4/conf/lan0/forwarding)
    "$admin" gateway wg0 lan0 10.77.0.1/32 192.168.54.0/24 --forward --nat
    "$admin" up wg0
    "$admin" test wg0
    peer ping -c 2 -W 4 192.168.54.2
    test "$forward" = "$(cat /proc/sys/net/ipv4/ip_forward)"
    iptables -t nat -S | grep -q MASQUERADE
    if [[ $lan_forward == 0 ]];then iptables -S | grep -q '^-N SWL';fi
    "$admin" endpoint wg0
    "$admin" up wg0
    "$admin" test wg0
    test "$forward" = "$(cat /proc/sys/net/ipv4/ip_forward)"
    test "$lan_forward" = "$(cat /proc/sys/net/ipv4/conf/lan0/forwarding)"
    # The selected endpoint should have only its current transit guard.
    test "$(iptables -S | grep -c '^-N SWF')" = 1
    iptables -S | grep -q '^-A SWF.*-j DROP'
    if iptables -t nat -S | grep -q SWN;then exit 1;fi
    if iptables -S | grep -q SWL;then exit 1;fi
    echo 'SYNOWG TEST scoped NAT, LAN access, per-link forwarding and explicit endpoint selection'
fi
if [[ $phase == watchdog ]];then
    # One peer with a real handshake, one interface with no endpoint or handshake.
    "$admin" new wg2 - <<EOF
[Interface]
Address = 10.78.0.2/32
ListenPort = 51828
Table = off
[Peer]
PublicKey = $(cat /volume/server.pub)
AllowedIPs = 10.78.0.1/32
EOF
    "$admin" up wg2
    index=$(cat /sys/class/net/wg0/ifindex)
    passive_index=$(cat /sys/class/net/wg2/ifindex)
    first=$(wg show wg0 listen-port)
    [[ $(wg show wg2 listen-port) == 51828 ]]
    ip route show table main > /run/routes
    peer ip link set wan down
    "$admin" watchdog wg0 1
    "$admin" watchdog wg2 1
    "$admin" watchdog wg2 1
    if "$admin" watchdog wg2 -1 >/dev/null 2>&1;then exit 1;fi
    if "$admin" watchdog wg2 65536 >/dev/null 2>&1;then exit 1;fi
    started=$(date +%s)
    sha256sum /usr/local/etc/synowg/wg{0,2}.sealed > /run/config.sha
    ip route show table main > /run/offline.routes
    iptables -S > /run/forward
    while [[ $(date +%s) -lt $((started + 95)) ]];do
        if [[ $(wg show wg2 listen-port) != 51828 && $(wg show wg0 listen-port) != "$first" ]];then break;fi
        sleep 1
    done
    elapsed=$(( $(date +%s) - started ))
    [[ $elapsed -ge 59 && $elapsed -lt 95 ]]
    active=$(wg show wg0 listen-port)
    passive=$(wg show wg2 listen-port)
    [[ $first != "$active" && $passive != 51828 ]]
    echo "SYNOWG TEST stale and never handshaken peers reselected ports in ${elapsed}s on both interfaces"
    ip route show table main | cmp - /run/offline.routes
    peer ip link set wan up
    wait_for ping -c 1 -W 3 10.77.0.1
    wait_for peer ping -c 1 -W 3 10.77.0.2
    peer wg show wgserver endpoints | grep -q "198[.]18[.]0[.]1:$active$"
    sleep 12
    [[ $active == "$(wg show wg0 listen-port)" && $passive == "$(wg show wg2 listen-port)" ]]
    [[ $(grep -c 'watchdog-port ok' /usr/local/etc/synowg/events.log) == 2 ]]
    sha256sum -c /run/config.sha
    ip route show table main | cmp - /run/routes
    iptables -S | cmp - /run/forward
    "$admin" watchdog wg0 0
    "$admin" watchdog wg2 0
    while [[ $(date +%s) -lt $((started + 132)) ]];do sleep 2;done
    [[ $index == "$(cat /sys/class/net/wg0/ifindex)" && $passive_index == "$(cat /sys/class/net/wg2/ifindex)" ]]
    [[ $active == "$(wg show wg0 listen-port)" && $passive == "$(wg show wg2 listen-port)" ]]
    [[ $(grep -c 'watchdog-port ok' /usr/local/etc/synowg/events.log) == 2 ]]
    "$admin" --json status | grep -q '"portChangedAt":'
    "$admin" export wg2 | grep -q 'ListenPort = 51828'
    "$admin" down wg2
    "$admin" remove wg2 --purge
    wait_for peer ping -c 1 -W 3 10.77.0.2
    echo 'SYNOWG TEST same devices, routes, rules, sealed profiles, bidirectional traffic and cooldown passed'
    echo 'SYNOWG TEST disabled port rotation and untested passive interface stayed up beyond 120 seconds'
fi
if [[ $phase == boot2 ]];then
    if $browser;then browser_page disable;else action disable;fi
    echo 'SYNOWG TEST boot disabled by administrator CGI'
fi
rm -f /run/pkg.active
package start-stop-status stop
wait_for test ! -e /sys/class/net/wg0
sleep 6
test ! -e /sys/class/net/wg0
if iptables -S | grep -q SWF;then exit 1;fi
echo 'SYNOWG TEST package stop persists and key retained'
test -f /usr/local/etc/synowg/wg0.sealed
