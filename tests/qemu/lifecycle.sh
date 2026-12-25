#!/bin/bash
# Only run inside the isolated VM. /usr/local, the service and the application persist on its own disk.
set -euo pipefail
[[ -e /synowg-lab && -b /dev/sata1 ]] || exit 1
trap 'echo "SYNOWG TEST failure at line $LINENO"; if [[ -f /run/error ]];then cat /run/error;fi' ERR
phase=$1
pkg=/var/packages/SynoWG
admin=/usr/local/bin/synowg
app=$pkg/target
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
umask 022
mkdir -p /etc.defaults /etc/systemd/system /var/packages /var/run /home /srv
mount -t ext4 /dev/sata1 /volume
mkdir -p /volume/{local,system,packages}
mount --bind /volume/local /usr/local
mount --bind /volume/system /etc/systemd/system
mount --bind /volume/packages /var/packages
cat > /etc/passwd <<'EOF'
root:x:0:0:root:/root:/bin/sh
http:x:102:102:HTTP:/:/bin/sh
SynoWG:x:103:103:Package:/:/bin/sh
labadmin:x:110:110:Admin:/:/bin/sh
labuser:x:111:111:User:/:/bin/sh
EOF
cat > /etc/group <<'EOF'
root:x:0:
administrators:x:101:labadmin
http:x:102:
SynoWG:x:103:
users:x:110:labadmin,labuser
EOF
echo 'unique="synology_r1000_723+"' > /etc.defaults/synoinfo.conf
cat > /etc.defaults/VERSION <<'EOF'
productversion="7.4.1"
buildnumber="90080"
smallfixnumber="2"
EOF
echo "SynoWG lab service" > /srv/index.html
chmod 755 /usr/local /etc/systemd/system /var/packages /var /usr /etc /usr/bin /srv
export SYNOPKG_PKGDEST=$app SYNOPKG_PKGVAR=$pkg/var SYNOPKG_DSM_ARCH=r1000
export SYNOPKG_PKGVER=1.0.0-0001 SYNOPKG_PKG_STATUS=START
export REQUEST_METHOD=POST SERVER_PROTOCOL=HTTP/1.1 HTTP_HOST=nas.test:5001 HTTPS=on
export GATEWAY_INTERFACE=CGI/1.1 SERVER_PORT=5001 HTTP_ORIGIN=https://nas.test:5001
export SCRIPT_NAME=/webman/3rdparty/SynoWG/index.cgi SERVER_NAME=nas.test REQUEST_URI=/webman/3rdparty/SynoWG/index.cgi
export REMOTE_ADDR=192.0.2.2 REMOTE_PORT=50102 SERVER_ADDR=192.0.2.1 CONTENT_TYPE=application/json HTTP_X_SYNOWG=1
export HTTP_COOKIE=id=test-admin-a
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
    rpc '{"action":"status"}'
    expect '"code":"INITIALIZE"'
    rpc '{"action":"up","name":"wg0"}'
    expect '"ok":false'
    echo 'SYNOWG TEST SPK as package UID, pre-authorization read only'
    cp "$app/bin/synowg" /root/authorize
    chmod 0700 /root/authorize
    echo "$(cat /expected.sha)  /root/authorize" | sha256sum -c -
    mv /lib/modules/udp_tunnel.ko /run/udp_tunnel.ko
    if /root/authorize authorize > /run/error 2>&1;then exit 1;fi
    grep -q 'dependency udp_tunnel' /run/error
    assert_absent
    mv /run/udp_tunnel.ko /lib/modules/udp_tunnel.ko
    : > /run/error
    /root/authorize authorize
    /root/authorize authorize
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
    rpc '{"action":"revoke","confirm":"PURGE"}'
    expect '"code":"LOGIN_AGAIN"'
    HTTP_COOKIE=id=test-admin-b call '{"action":"revoke","confirm":"PURGE"}'
    wait_for test ! -e /usr/local/libexec/synowg
    assert_absent
    export SYNOPKG_PKG_STATUS=UNINSTALL
    package start-stop-status stop
    package preuninst
    package postuninst
    rm -rf "$pkg"
    echo 'SYNOWG TEST GUI revocation, explicit purge and uninstall'
    exit 0
fi
if [[ $phase == install ]];then
    HTTP_COOKIE=id=test-user rpc '{"action":"status"}'
    expect 'Status: 403'
    HTTP_COOKIE=id=expired rpc '{"action":"status"}'
    expect 'Status: 403'
    HTTP_ORIGIN=https://another.test rpc '{"action":"status"}'
    expect 'Status: 403'
    call '{"action":"preflight"}'
    expect '"moduleReady":true'
    rpc '{"action":"import","name":"wg0","config":"[Interface]\nPostUp = false\n"}'
    expect '"ok":false'
    call '{"action":"new","name":"wg0","config":"[Interface]\nAddress = 10.77.0.2/32\nMTU = 1392\n"}'
    action status
    extract publicKey > /volume/client.pub
    echo 'SYNOWG TEST non-admin, expired session, cross-origin and hook rejected, NAS key generated'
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
    umask 022
    call "{\"action\":\"edit\",\"name\":\"wg0\",\"target\":\"10.77.0.1\",\"config\":\"[Interface]\\nAddress = 10.77.0.2/32\\nMTU = 1392\\n[Peer]\\nPublicKey = $(cat /volume/server.pub)\\nAllowedIPs = 10.77.0.1/32\\nPersistentKeepalive = 25\\nEndpoint = 198.18.0.2:51820\\n\"}"
    rpc '{"action":"enable","name":"wg0"}'
    expect '"ok":false'
else
    wait_for test -e /sys/class/net/wg0
fi
peer ip link add wgserver type wireguard
peer ip addr add 10.77.0.1/32 dev wgserver
peer wg set wgserver private-key /volume/server.key listen-port 51820 peer "$(cat /volume/client.pub)" allowed-ips 10.77.0.2/32,192.168.54.0/24 endpoint 198.18.0.1:51821
peer ip link set wgserver up
peer ip route add 10.77.0.2/32 dev wgserver
if [[ $phase == install ]];then
    action preview
    ticket=$(extract token)
    call "{\"action\":\"up\",\"name\":\"wg0\",\"token\":\"$ticket\"}"
    action test
    action confirm
    action enable
    action status
    expect '"enabled":true'
    expect '"state":"recent"'
    expect '"result":"reachable"'
    if grep -qiE 'PrivateKey|PresharedKey' /run/response;then exit 1;fi
    rpc '{"action":"backup","name":"wg0"}'
    expect '"code":"LOGIN_AGAIN"'
    HTTP_COOKIE=id=test-admin-b action backup
    echo 'SYNOWG TEST admin CGI create -> edit -> preview -> up -> test -> confirm -> enable -> encrypted backup'
fi
httpd -u http:http -p 8181 -h /srv
wait_for peer ping -c 1 -W 2 10.77.0.2
peer wget -q -T 6 -O - http://10.77.0.2:8181/ | grep 'SynoWG lab service'
peer wg show wgserver latest-handshakes | awk '$2>0 {ok=1}END{exit !ok}'
peer wg show wgserver transfer | awk '$2>0 && $3>0 {print "SYNOWG TEST peer RX", $2, "TX", $3;ok=1} END{exit !ok}'
ip route show default | grep 'via 198.18.0.2 dev eth0'
echo "SYNOWG TEST peer handshake, bidirectional data and NAS lab HTTP service OK"
if [[ $phase == boot2 ]];then
    action disable
    echo 'SYNOWG TEST boot disabled by administrator CGI'
fi
rm -f /run/pkg.active
package start-stop-status stop
wait_for test ! -e /sys/class/net/wg0
sleep 6
test ! -e /sys/class/net/wg0
echo 'SYNOWG TEST package stop persists and key retained'
test -f /usr/local/etc/synowg/wg0.sealed
