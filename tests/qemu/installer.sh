#!/bin/bash
# Package Center and systemctl are guest fixtures. The archive, helper and module are the actual build.
set -euo pipefail
[[ -e /synowg-lab && -b /dev/sata1 && ${1:-} == installer ]] || exit 1
trap 'echo "SYNOWG TEST installer failed at $LINENO"' ERR
cd /root
cat >/usr/bin/synopkg <<'SH'
#!/bin/sh
set -eu
[ -e /synowg-lab ] || exit 1
pkg=/var/packages/SynoWG
export SYNOPKG_PKGDEST=$pkg/target SYNOPKG_PKGVAR=$pkg/var SYNOPKG_DSM_ARCH=r1000 SYNOPKG_PKGVER=1.0.0-0001
run() { su -s /bin/sh SynoWG -c "$pkg/scripts/$1"; }
case $1 in
    install)
        [ ! -e "$pkg" ]
        mkdir -p "$pkg/target" "$pkg/var"
        tar -xf "$2" -C "$pkg"
        xz -dc "$pkg/package.tgz" | tar -xf - -C "$pkg/target"
        chown -R 103:103 "$pkg"
        chmod 0755 "$pkg" "$pkg/target" "$pkg/scripts"
        run preinst
        run postinst
        echo installed >> /run/installs ;;
    start)
        run 'start-stop-status start'
        touch /run/pkg.active ;;
    stop)
        run 'start-stop-status stop'
        rm -f /run/pkg.active ;;
    uninstall)
        run 'start-stop-status stop'
        run preuninst
        run postuninst
        rm -rf "$pkg" /run/pkg.active ;;
    *) exit 2 ;;
esac
SH
chmod 0755 /usr/bin/synopkg
pkg=/var/packages/SynoWG
entry=./SynoWG-install.sh
# Exercise the README command with the toolkit's curl, including both failure paths.
ip link set lo up
echo '127.0.0.1 installer.test' >> /etc/hosts
export CURL_CA_BUNDLE=/root/mirror.crt
cat >/root/mirror.conf <<'EOF'
server.modules = ( "mod_openssl" )
server.document-root = "/srv"
server.bind = "127.0.0.1"
server.port = 443
server.username = "http"
server.groupname = "http"
ssl.engine = "enable"
ssl.pemfile = "/root/mirror.crt"
ssl.privkey = "/root/mirror.key"
EOF
lighttpd -D -f /root/mirror.conf &
mirror_pid=$!
for _ in $(seq 1 40); do
    if curl -qfsS https://installer.test/index.html >/dev/null 2>&1;then break;fi
    sleep .2
done
curl -qfsS https://installer.test/index.html | grep -q 'SynoWG lab service'
online() { (cd /tmp && /bin/sh /root/online.sh); }
if online;then exit 1;fi
echo 'touch /run/unverified' > /srv/SynoWG-install.sh
chmod 0644 /srv/SynoWG-install.sh
if online;then exit 1;fi
[[ ! -e /run/unverified && ! -e $pkg && ! -e /run/installs ]]
if compgen -G '/root/synowg.*' >/dev/null;then exit 1;fi
echo 'SYNOWG TEST one-line HTTPS installer rejected HTTP 404 and modified content before execution'
install -m 0644 "$entry" /srv/SynoWG-install.sh
# A damaged payload must stop before invoking the package manager.
head -n -2 "$entry" > damaged.sh
if /bin/sh damaged.sh;then exit 1;fi
[[ ! -e $pkg && ! -e /run/installs ]]
mv /lib/modules/udp_tunnel.ko /run/udp_tunnel.ko
if /bin/sh "$entry";then exit 1;fi
[[ -s /run/installs && ! -e $pkg && ! -e /usr/local/libexec/synowg && ! -e /run/pkg.active ]]
mv /run/udp_tunnel.ko /lib/modules/udp_tunnel.ko
echo 'SYNOWG TEST damaged bundle rejected and missing dependency rolled back new package'
online
/usr/local/bin/synowg --json status | grep -q '"moduleReady":true'
pid=$(cat /run/helper.pid)
online
kill "$mirror_pid"
if compgen -G '/root/synowg.*' >/dev/null;then exit 1;fi
echo 'SYNOWG TEST HTTPS installation and repeat from /tmp passed, temporary download removed'
/bin/sh "$entry"
[[ $(cat /run/helper.pid) == "$pid" && $(wc -l < /run/installs) == 2 ]]
[[ -e /sys/module/wireguard && ! -e /sys/class/net/wg0 ]]
echo 'SYNOWG TEST offline installer repeated safely, kernel ready, no automatic tunnel'
# A changed package copy must never replace the independently authorized program.
printf 'changed' >> "$pkg/target/bin/synowg"
if /bin/sh "$entry";then exit 1;fi
[[ -e /run/pkg.active && $(cat /run/helper.pid) == "$pid" ]]
/usr/local/bin/synowg preflight
/usr/local/bin/synowg revoke --purge
synopkg uninstall SynoWG
[[ ! -e $pkg && ! -e /usr/local/libexec/synowg && ! -e /usr/local/etc/synowg ]]
if compgen -G '/root/synowg-install.*' >/dev/null;then exit 1;fi
echo 'SYNOWG TEST altered helper rejected, existing installation preserved, explicit cleanup passed'
