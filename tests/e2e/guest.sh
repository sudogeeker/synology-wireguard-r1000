#!/bin/bash
# This console understands a fixed test sequence. There is no remote management listener.
set -Eeuo pipefail
[[ -e /synowg-lab && -b /dev/sata1 && $(cat /proc/1/comm) == systemd ]] || exit 1
trap 'echo "SYNOWG TEST lab guest failed at $LINENO"; sync; busybox poweroff -f' ERR
pkg=/var/packages/SynoWG
boot=$(cat /run/lab.boot)
export SYNOPKG_PKGDEST=$pkg/target SYNOPKG_PKGVAR=$pkg/var SYNOPKG_DSM_ARCH=r1000
SYNOPKG_PKGVER=$(awk -F'"' '/^version=/ {print $2}' /fixture/INFO)
export SYNOPKG_PKGVER
package() { su -s /bin/sh SynoWG -c "$pkg/scripts/$1"; }
expect() {
    local command
    read -r -t 150 command < /dev/ttyS0
    [[ $command == "$1" ]]
}
absent() {
    local entry failed=0
    for entry in /run/synowg /usr/local/bin/synowg /usr/local/libexec/synowg \
            /etc/systemd/system/synowg-helper.service /usr/local/etc/synowg \
            /etc/systemd/system/multi-user.target.wants/synowg-helper.service /sys/class/net/wg0; do
        if [[ -e $entry || -L $entry ]];then
            echo "SYNOWG TEST unexpected entry $entry"
            ls -ld "$entry"
            failed=1
        fi
    done
    return "$failed"
}
echo "SYNOWG TEST $(systemctl --version | head -1), boot=$boot"
if [[ $boot == fresh ]];then
    absent
    cp -r /fixture "$pkg"
    mkdir -p "$pkg/var"
    chown -R 103:103 "$pkg"
    SYNOPKG_PKG_STATUS=INSTALL package preinst
    SYNOPKG_PKG_STATUS=INSTALL package postinst
    systemctl enable pkgctl-SynoWG.service
    systemctl start pkgctl-SynoWG.service
fi
if [[ $boot != removed && $boot != pkgdisabled ]];then
    systemctl is-active --quiet pkgctl-SynoWG.service
    systemctl start lab-web.service
fi
if systemctl is-active --quiet lab-ssh.service;then exit 1;fi
echo "SYNOWG TEST lab ready $boot"
if [[ $boot == fresh ]];then
    expect ssh
    install -d -m 0700 /home/labadmin /home/labadmin/.ssh
    cp /lab-keys/admin.key.pub /home/labadmin/.ssh/authorized_keys
    chmod 0600 /home/labadmin/.ssh/authorized_keys
    chown -R 110:110 /home/labadmin
    dropbearkey -t ed25519 -f /run/lab.host > /run/host.info
    awk '/^ssh-ed25519 / {print "SYNOWG TEST ssh host", $1, $2}' /run/host.info
    systemctl start lab-ssh.service
    for _ in $(seq 1 20); do
        if grep -q ':0016 .* 0A ' /proc/net/tcp; then break; fi
        sleep .25
    done
    grep -q ':0016 .* 0A ' /proc/net/tcp
    echo 'SYNOWG TEST ssh open'
    expect close
    systemctl stop lab-ssh.service
    rm -f /home/labadmin/.ssh/authorized_keys /run/lab.host
    sed -i '/^labadmin:/d' /etc/shadow
    sed -i '/^sudo:/d' /etc/group
    chmod 0755 /usr/bin/sudo
    systemctl is-enabled --quiet synowg-helper.service
    systemctl is-active --quiet synowg-helper.service
    echo 'SYNOWG TEST one SSH initialization complete, SSH closed'
fi
if [[ $boot == first ]];then
    expect recovery
    old=$(systemctl show -p MainPID synowg-helper.service)
    systemctl kill --kill-who=main --signal=SIGKILL synowg-helper.service
    sleep 1
    for _ in $(seq 1 50); do
        if systemctl is-active --quiet synowg-helper.service && [[ -S /run/synowg/local.sock && -e /sys/class/net/wg0 ]]; then break; fi
        sleep 1
    done
    systemctl is-active --quiet synowg-helper.service
    test "$old" != "$(systemctl show -p MainPID synowg-helper.service)"
    echo 'SYNOWG TEST real systemd recovered helper'
fi
if [[ $boot == disabled ]];then
    sleep 12
    systemctl is-active --quiet synowg-helper.service
    [[ ! -e /sys/class/net/wg0 && -s /usr/local/etc/synowg/wg0.sealed ]]
    echo 'SYNOWG TEST boot disabled, encrypted profile retained'
    expect package-stop
    /usr/local/bin/synowg --json status | grep -q '"enabled":true'
    systemctl stop pkgctl-SynoWG.service
    systemctl disable pkgctl-SynoWG.service
    echo 'SYNOWG TEST package disabled with authorized boot profile'
fi
if [[ $boot == pkgdisabled ]];then
    sleep 12
    if systemctl is-active --quiet pkgctl-SynoWG.service;then exit 1;fi
    systemctl is-active --quiet synowg-helper.service
    [[ ! -e /sys/class/net/wg0 && -s /usr/local/etc/synowg/wg0.sealed ]]
    echo 'SYNOWG TEST inactive package prevented recovery'
    expect package-start
    systemctl enable pkgctl-SynoWG.service
    systemctl start pkgctl-SynoWG.service
    systemctl start lab-web.service
    echo 'SYNOWG TEST package restarted'
    expect uninstall
    for _ in $(seq 1 40);do
        if ! systemctl is-active --quiet synowg-helper.service;then break;fi
        sleep .25
    done
    if systemctl is-active --quiet synowg-helper.service;then exit 1;fi
    absent
    systemctl stop pkgctl-SynoWG.service
    systemctl disable pkgctl-SynoWG.service
    SYNOPKG_PKG_STATUS=UNINSTALL package preuninst
    SYNOPKG_PKG_STATUS=UNINSTALL package postuninst
    rm -rf "$pkg"
    echo 'SYNOWG TEST uninstalled'
fi
if [[ $boot == removed ]];then
    sleep 10
    absent
    [[ ! -e $pkg ]]
    echo 'SYNOWG TEST no privileged service after reboot'
fi
expect shutdown
ip route show default | grep -q 'via 192.0.2.2 dev eth0'
test "$(cat /proc/sys/net/ipv4/ip_forward)" = 0
if [[ $boot != removed && $boot != pkgdisabled ]];then
    systemctl stop pkgctl-SynoWG.service
    systemctl stop synowg-helper.service
    test ! -e /sys/class/net/wg0
fi
echo "SYNOWG TEST $boot complete"
sync
busybox poweroff -f
