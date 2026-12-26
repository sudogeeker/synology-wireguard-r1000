#!/bin/bash
# Only the VM sees these separately built workers. The temporary private key stayed on the builder.
set -euo pipefail
[[ -e /synowg-lab && -d /updates && -b /dev/sata1 ]] || exit 1
trap 'echo "SYNOWG TEST upgrade failed at $LINENO"' ERR
admin=/usr/local/bin/synowg
pkg=/var/packages/SynoWG
package() {
    su -s /bin/sh SynoWG -c "$pkg/scripts/$1 ${2:-}"
}
must_fail() {
    if "$@" >/run/error 2>&1;then
        echo "SYNOWG TEST unexpectedly accepted $1"
        exit 1
    fi
}
cp -r /fixture "$pkg"
mkdir -p "$pkg/var"
chown -R 103:103 "$pkg"
package preinst
package postinst
package start-stop-status start
touch /run/pkg.active
/updates/initial authorize
[[ $("$admin" --version) == 0.9.0-0000 ]]
"$admin" new wg0 - <<'PROFILE'
[Interface]
Address = 10.77.0.2/32
PROFILE
config=/usr/local/etc/synowg/wg0.sealed
sha256sum "$config" > /run/profile.sha256
for account in SynoWG http;do
    for item in /usr/local/libexec/synowg /usr/local/libexec/synowg/current/synowg \
            /usr/local/libexec/synowg/current/wg /usr/local/libexec/synowg/current/wireguard.ko \
            /usr/local/libexec/synowg/current/synowg-app-priv \
            /etc/systemd/system/synowg-helper.service "$config";do
        must_fail su -s /bin/sh "$account" -c "test -w $item"
    done
    must_fail su -s /bin/sh "$account" -c "test -r $config"
    must_fail su -s /bin/sh "$account" -c "$pkg/target/bin/synowg status"
done
export SYNOPKG_PKG_STATUS=UPGRADE SYNOPKG_OLD_PKGVER=0.9.0-0000
rm -f /run/pkg.active
package start-stop-status stop
package preupgrade
package preuninst
package postuninst
package preinst
package postinst
package postupgrade
package start-stop-status start
touch /run/pkg.active
[[ $("$admin" --version) == 0.9.0-0000 ]]
echo 'SYNOWG TEST SPK upgrade retained separately authorized helper, root files and controls protected'
must_fail "$admin" upgrade /updates/invalid.swu
grep -q 'untrusted' /run/error
must_fail "$admin" upgrade /updates/previous.swu
grep -q 'outdated' /run/error
echo 'SYNOWG TEST unverified and obsolete update rejected'
cp /etc.defaults/synoinfo.conf /run/compatible
echo 'unique="synology_r1000nk_725+"' > /etc.defaults/synoinfo.conf
must_fail "$admin" upgrade /updates/verified.swu
grep -q 'activation failed before switch' /run/error
[[ $("$admin" --version) == 0.9.0-0000 ]]
"$admin" --json status | grep -q '"failedRelease":"1.0.0-0001"'
mv /run/compatible /etc.defaults/synoinfo.conf
echo 'SYNOWG TEST incompatible candidate rejected before activation'
upload() {
    local file=/updates/verified.swu size
    size=$(stat -c %s "$file")
    HTTP_COOKIE="id=test-admin-$1" CONTENT_TYPE=application/octet-stream CONTENT_LENGTH="$size" \
        su -s /bin/sh http -c "$pkg/target/ui/index.cgi" < "$file" > /run/upload-response
}
upload a
grep -q '"code":"LOGIN_AGAIN"' /run/upload-response
upload a
grep -q '"code":"LOGIN_AGAIN"' /run/upload-response
upload b
grep -q '"ok":true' /run/upload-response
grep -q '"id":"1.0.0-0001"' /run/upload-response
for _ in $(seq 1 40);do
    if [[ $("$admin" --version) == 1.0.0-0001 ]]; then break; fi
    sleep .5
done
[[ $("$admin" --version) == 1.0.0-0001 ]]
echo 'SYNOWG TEST packaged CGI accepted signed update only after distinct administrator login'
"$admin" preflight
must_fail "$admin" helper-rollback
must_fail "$admin" rollback wg0
[[ $("$admin" --version) == 1.0.0-0001 ]]
if grep -q '"Previous"' /usr/local/libexec/synowg/versions.json;then exit 1;fi
must_fail "$admin" upgrade /updates/verified.swu
grep -q 'outdated' /run/error
sha256sum -c /run/profile.sha256
echo 'SYNOWG TEST signed compatible update, removed downgrade operations and replay protection'
"$admin" preflight
manual=/usr/local/libexec/synowg/current/wg-quick
umask 077
cat > /run/manual0.conf <<EOF
[Interface]
PrivateKey = $(wg genkey)
Address = 10.88.0.2/32
MTU = 1420
[Peer]
PublicKey = $(wg genkey | wg pubkey)
AllowedIPs = 10.88.0.1/32
EOF
"$manual" up /run/manual0.conf
must_fail "$admin" revoke
grep -q 'wg-quick down manual0' /run/error
ip link show manual0 >/dev/null
rm /run/manual0.conf
"$manual" down manual0
test ! -e /sys/class/net/manual0
echo 'SYNOWG TEST revocation required manual tunnel cleanup, journal permitted down after profile loss'
link=/etc/systemd/system/multi-user.target.wants/synowg-helper.service
ln -sfn /etc/systemd/system/another.service "$link"
must_fail "$admin" revoke
[[ $(readlink "$link") == /etc/systemd/system/another.service ]]
ln -sfn ../synowg-helper.service "$link"
"$admin" revoke
sha256sum -c /run/profile.sha256
[[ ! -e /etc/systemd/system/synowg-helper.service && ! -e /sys/module/wireguard ]]
[[ ! -S /run/synowg/local.sock && ! -L $admin && ! -L $link ]]
test ! -e /run/synowg-quick
echo 'SYNOWG TEST ordinary revocation retained encrypted keys, unloaded unshared owned module'
