#!/bin/bash
# Package Center and systemctl are guest fixtures. The archive, helper and module are the actual build.
set -euo pipefail
[[ -e /synowg-lab && -b /dev/sata1 && ${1:-} == installer ]] || exit 1
trap 'echo "SYNOWG TEST installer failed at $LINENO"' ERR
cd /root
umask 022
cat >/usr/bin/synopkg <<'SH'
#!/bin/sh
set -eu
[ -e /synowg-lab ] || exit 1
pkg=/var/packages/SynoWG
web=/usr/syno/synoman/webman/3rdparty/SynoWG
export SYNOPKG_PKGDEST=$pkg/target SYNOPKG_PKGVAR=$pkg/var SYNOPKG_DSM_ARCH=r1000
export SYNOPKG_PKGVER SYNOPKG_OLD_PKGVER
run() { su -s /bin/sh SynoWG -c "$pkg/scripts/$1"; }
case $1 in
    install)
        stage=/run/incoming
        mkdir "$stage"
        tar -xf "$2" -C "$stage"
        SYNOPKG_PKGVER=$(awk -F'"' '/^version=/ {print $2}' "$stage/INFO")
        if [ -d "$pkg" ]; then
            export SYNOPKG_PKG_STATUS=UPGRADE
            SYNOPKG_OLD_PKGVER=$(awk -F'"' '/^version=/ {print $2}' "$pkg/INFO")
            synopkg stop SynoWG
            if [ -e /run/reject-upgrade ]; then
                rm -rf "$stage"
                exit 1
            fi
            su -s /bin/sh SynoWG -c '/run/incoming/scripts/preupgrade'
            run preuninst
            run postuninst
            rm -rf "$pkg/target" "$pkg/scripts" "$pkg/conf"
        fi
        mkdir -p "$pkg/target" "$pkg/var"
        mv "$stage"/* "$pkg"
        rmdir "$stage"
        xz -dc "$pkg/package.tgz" | tar -xf - -C "$pkg/target"
        chown -R 103:103 "$pkg"
        chmod 0755 "$pkg" "$pkg/target" "$pkg/scripts"
        run preinst
        run postinst
        mkdir -p /usr/syno/synoman/webman/3rdparty
        ln -sfn "$pkg/target/ui" "$web"
        if [ "${SYNOPKG_PKG_STATUS:-}" = UPGRADE ];then run postupgrade;fi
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
        rm -rf "$pkg" /run/pkg.active "$web" ;;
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
mkdir -p /var/tmp /srv/webman
ln -s /usr/syno/synoman/webman/3rdparty /srv/webman/3rdparty
cp /acl-empty.db /etc/synoappprivilege.db
echo 'secure_admin_port="443"' > /etc/synoinfo.conf
cat >/root/mirror.conf <<'EOF'
server.modules = ( "mod_openssl", "mod_cgi" )
server.follow-symlink = "enable"
cgi.assign = ( ".cgi" => "" )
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
url=https://installer.test/webman/3rdparty/SynoWG
curl -qfsS "$url/images/icon_64.png" | cmp - "$pkg/target/ui/images/icon_64.png"
[[ $(curl -qs -o /run/anonymous -w '%{http_code}' "$url/index.cgi") == 403 ]]
grep -q 'DSM administrator session required' /run/anonymous
/usr/local/bin/synowg --json status | grep -q '"moduleReady":true'
pid=$(cat /run/helper.pid)
online
if compgen -G '/root/synowg.*' >/dev/null;then exit 1;fi
echo 'SYNOWG TEST HTTPS installation and repeat from /tmp passed, temporary download removed'
/bin/sh "$entry"
[[ $(cat /run/helper.pid) == "$pid" && $(wc -l < /run/installs) == 2 ]]
[[ -e /sys/module/wireguard && ! -e /sys/class/net/wg0 ]]
echo 'SYNOWG TEST offline installer repeated safely, kernel ready, no automatic tunnel'
# Missing routes and HTTP 200 error pages must not pass as a working launcher.
mv /srv/webman/3rdparty /srv/webman/disabled
if online > /run/probe.log 2>&1;then exit 1;fi
grep -q 'desktop=404' /run/probe.log
mv /srv/webman/disabled /srv/webman/3rdparty
icon=$pkg/target/ui/images/icon_64.png
mv "$icon" "$icon.saved"
echo '<html>unavailable</html>' > "$icon"
if online > /run/probe.log 2>&1;then exit 1;fi
grep -q 'desktop=icon-error' /run/probe.log
mv "$icon.saved" "$icon"
[[ -e /run/pkg.active && $(cat /run/helper.pid) == "$pid" ]]
echo 'SYNOWG TEST missing Web route and HTTP 200 HTML in place of the icon both detected'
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

# Reproduce the original strict-umask installation, then run the new command in place.
/bin/sh /root/previous.sh
admin=/usr/local/bin/synowg
pid=$(cat /run/helper.pid)
"$admin" new wg0 - <<'PROFILE'
[Interface]
Address = 10.77.0.2/32
PROFILE
sha256sum /usr/local/etc/synowg/wg0.sealed /usr/local/libexec/synowg/versions.json \
    /usr/local/libexec/synowg/anchor > /run/previous.sha
web=/usr/syno/synoman/webman/3rdparty/SynoWG
if su -s /bin/sh http -c "test -r $web/config";then exit 1;fi
echo 'SYNOWG TEST 0001 installed, helper active, desktop config inaccessible to http'
touch /run/reject-upgrade
if /bin/sh "$entry";then exit 1;fi
[[ -e /run/pkg.active && $(cat /run/helper.pid) == "$pid" ]]
sha256sum -c /run/previous.sha
rm /run/reject-upgrade
online
[[ -e /run/pkg.active && $(cat /run/helper.pid) == "$pid" ]]
sha256sum -c /run/previous.sha
grep -q '^version="1.0.0-0002"$' "$pkg/INFO"
curl -qfsS "$url/images/icon_64.png" | cmp - "$pkg/target/ui/images/icon_64.png"
[[ $(curl -qs -o /dev/null -w '%{http_code}' "$url/index.cgi") == 403 ]]
curl -qfsS --cookie id=test-admin-a "$url/index.cgi" | grep -q '<title>SynoWG'
echo 'SYNOWG TEST 0001 to 0002 upgrade restored icon and authenticated CGI, preserved helper and encrypted profile'
kill "$mirror_pid"
"$admin" revoke --purge
synopkg uninstall SynoWG
[[ ! -L $web && ! -e $pkg && ! -e /usr/local/libexec/synowg ]]
