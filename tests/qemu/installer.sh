#!/bin/bash
# Package Center and systemctl are guest fixtures. The archive, helper and module are the actual build.
set -Eeuo pipefail
[[ -e /synowg-lab && -b /dev/sata1 && ${1:-} == installer ]] || exit 1
trap 'echo "SYNOWG TEST installer failed at $LINENO"; grep -E "^SynoWG stage=[a-z_]+ result=-?[0-9]+$" /run/watch.log 2>/dev/null || :' ERR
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
mkdir -p /var/tmp /srv/webman /var/log/nginx /var/lib/nginx /run/scgi
chown 102:102 /run/scgi
su -s /bin/sh http -c 'cd / && exec /test-scgi' &
scgi_pid=$!
ln -s /usr/syno/synoman/webman/3rdparty /srv/webman/3rdparty
cp /etc/synoappprivilege.db /run/rules.db
cp /acl-empty.db /etc/synoappprivilege.db
echo 'secure_admin_port="443"' > /etc/synoinfo.conf
echo '<html>DSM generic error</html>' > /srv/dsm_error_page
cat >/root/mirror.conf <<'EOF'
user http http;
pid /run/mirror.pid;
error_log stderr crit;
events {}
http {
    access_log off;
    server {
        listen 127.0.0.1:443 ssl;
        ssl_certificate /root/mirror.crt;
        ssl_certificate_key /root/mirror.key;
        root /srv;
        error_page 403 404 /dsm_error_page;
        location = /dsm_error_page { internal; default_type text/html; }
        location = /webman/3rdparty/SynoWG/index.cgi {
            try_files $uri =404;
            scgi_pass unix:/run/scgi/test.sock;
            scgi_intercept_errors on;
            scgi_pass_request_headers on;
            scgi_param SCGI 1;
            scgi_param REQUEST_METHOD $request_method;
            scgi_param REQUEST_URI $request_uri;
            scgi_param QUERY_STRING $query_string;
            scgi_param SERVER_PROTOCOL $server_protocol;
            scgi_param SERVER_ADDR $server_addr;
            scgi_param SERVER_PORT $server_port;
            scgi_param REMOTE_ADDR $remote_addr;
            scgi_param HTTPS $https;
            scgi_param CONTENT_TYPE $content_type;
        }
    }
}
EOF
nginx -c /root/mirror.conf -g 'daemon off;' &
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
if /bin/sh /root/online-repair.sh;then exit 1;fi
[[ ! -e $pkg && ! -e /run/installs ]]
# A damaged payload must stop before invoking the package manager.
head -n -2 "$entry" > damaged.sh
if /bin/sh damaged.sh;then exit 1;fi
[[ ! -e $pkg && ! -e /run/installs ]]
mv /lib/modules/udp_tunnel.ko /run/udp_tunnel.ko
if /bin/sh "$entry";then exit 1;fi
[[ -s /run/installs && ! -e $pkg && ! -e /usr/local/libexec/synowg && ! -e /run/pkg.active ]]
mv /run/udp_tunnel.ko /lib/modules/udp_tunnel.ko
echo 'SYNOWG TEST damaged bundle rejected and missing dependency rolled back new package'
online > /run/first.log
grep -q 'anonymous=denied cgi_execution=unverified admin_home=unverified admin_status=unverified' /run/first.log
url=https://installer.test/webman/3rdparty/SynoWG
curl -qfsS "$url/images/icon_64.png" | cmp - "$pkg/target/ui/images/icon_64.png"
[[ $(curl -qs -o /run/anonymous -w '%{http_code}' "$url/index.cgi") == 403 ]]
[[ $(curl -qs -o /run/missing -w '%{http_code}' "$url/missing") == 404 ]]
cmp /srv/dsm_error_page /run/anonymous
cmp /run/missing /run/anonymous
echo 'SYNOWG TEST nginx replaced the SPK CGI 403 with the same page as 404, installer reported unverified'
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
/bin/sh /root/0001.sh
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
if /bin/sh "$entry" --upgrade-helper;then exit 1;fi
[[ -e /run/pkg.active && $(cat /run/helper.pid) == "$pid" ]]
sha256sum -c /run/previous.sha
rm /run/reject-upgrade
/bin/sh /root/0002.sh
[[ -e /run/pkg.active && $(cat /run/helper.pid) == "$pid" ]]
sha256sum -c /run/previous.sha
grep -q '^version="1.0.0-0002"$' "$pkg/INFO"
curl -qfsS "$url/images/icon_64.png" | cmp - "$pkg/target/ui/images/icon_64.png"
[[ $(curl -qs -o /dev/null -w '%{http_code}' "$url/index.cgi") == 403 ]]
curl -qfsS --cookie id=test-admin-a "$url/index.cgi" | grep -q '<title>SynoWG'
echo 'SYNOWG TEST 0001 to 0002 upgrade restored icon and authenticated CGI, preserved helper and encrypted profile'
# A modified previous CGI must be detected before the package is stopped.
cp "$pkg/target/ui/index.cgi" /run/old.cgi
echo 'test' >> "$pkg/target/ui/index.cgi"
if /bin/sh "$entry" --repair >/run/rejected.log 2>&1;then exit 1;fi
grep -q 'ui/index.cgi: FAILED' /run/rejected.log
[[ -e /run/pkg.active && $(cat /run/helper.pid) == "$pid" ]]
cp /run/old.cgi "$pkg/target/ui/index.cgi"

wait_ready() {
    for _ in $(seq 1 500); do
        if grep -q 'web-check ready' /run/watch.log;then return 0;fi
        if ! kill -0 "$watch_pid" 2>/dev/null;then break;fi
        sleep .1
    done
    grep -E '^SynoWG stage=[a-z_]+ result=-?[0-9]+$' /run/watch.log || :
    return 1
}
watch() {
    : > /run/watch.log
    "$@" > /run/watch.log 2>&1 &
    watch_pid=$!
    wait_ready
}
admin_page() {
    curl -qfsS --cookie id=test-admin-a "$url/index.cgi" > /run/shell
    grep -q '<title>SynoWG' /run/shell
    grep -q 'data-version="" data-digest=""' /run/shell
    if grep -Eq 'sudo /bin/sh|synthetic-token|id=test-' /run/shell;then exit 1;fi
    curl -qfsS --cookie id=test-admin-a -H 'X-SYNO-TOKEN: synthetic-token-a+/=' -H 'X-SynoWG: 1' \
        "$url/index.cgi?bootstrap=1" > /run/home
    grep -q '"version":"1.0.0-0006"' /run/home
    grep -q 'sudo /bin/sh' /run/home
    curl -qfsS --cookie id=test-admin-a -H 'X-SYNO-TOKEN: synthetic-token-a+/=' \
        -H 'X-SynoWG: 1' -H 'Origin: https://installer.test' \
        -H 'Content-Type: application/json' --data '{"action":"status"}' "$url/index.cgi" > /run/status
    grep -q '"installed":true' /run/status
    grep -q '"ok":true' /run/status
    grep -q '"version":"1.0.0-0006"' /run/status
    if grep -Eq 'synthetic-token|id=test-|labadmin|[Pp]rivate[Kk]ey' /run/home /run/status /run/watch.log;then exit 1;fi
}
# Use the exact 0003 diagnostic bundle and the 0001 supervisor from the reported installation.
touch /synowg-token-required
watch /bin/sh /root/0003.sh --diagnose
[[ $(curl -qs -o /run/denied -w '%{http_code}' --cookie id=test-admin-a "$url/index.cgi") == 403 ]]
cmp /srv/dsm_error_page /run/denied
if wait "$watch_pid";then exit 1;fi
grep -Fxq 'SynoWG stage=dsm_exit result=7' /run/watch.log
grep -q '^version="1.0.0-0003"$' "$pkg/INFO"
sha256sum -c /run/previous.sha
echo 'SYNOWG TEST 0003 reproduced DSM exit 7 behind an intercepted 403 with original 0001 worker'
if /bin/sh "$entry" >/run/not-approved.log 2>&1;then exit 1;fi
grep -q -- '--repair' /run/not-approved.log
grep -q '^version="1.0.0-0003"$' "$pkg/INFO"
sha256sum -c /run/previous.sha
root=/usr/local/libexec/synowg
grant() { grep -o '"Grant":"[^"]*"' "$root/versions.json"; }
grant > /run/old.grant
grep -v 'versions.json' /run/previous.sha > /run/preserved.sha
/bin/sh /root/0004.sh --upgrade-helper
[[ $("$admin" --version) == 1.0.0-0004 ]]
grep -q '^version="1.0.0-0004"$' "$pkg/INFO"
grant | cmp - /run/old.grant
sha256sum -c /run/preserved.sha
/bin/sh /root/0005.sh --upgrade-helper
[[ $("$admin" --version) == 1.0.0-0005 ]]
grep -q '^version="1.0.0-0005"$' "$pkg/INFO"
grant | cmp - /run/old.grant
sha256sum -c /run/preserved.sha
online
[[ $("$admin" --version) == 1.0.0-0006 ]]
watch "$admin" web-check
admin_page
wait "$watch_pid"
grep -q 'stage=cgi_enter result=1' /run/watch.log
grep -q 'stage=challenge result=7' /run/watch.log
grep -q 'stage=home result=200' /run/watch.log
grep -q 'stage=status result=200' /run/watch.log
[[ ! -e /run/synowg-web-check.sock && -e /run/pkg.active && $(cat /run/helper.pid) == "$pid" ]]
grep -q '^version="1.0.0-0006"$' "$pkg/INFO"
grep -q '"Active":"1.0.0-0006"' "$root/versions.json"
if grep -Eq 'previousRelease|canRollback|"pending"' /run/status;then exit 1;fi
grant | cmp - /run/old.grant
sha256sum -c /run/preserved.sha
sha256sum "$root/versions.json" >> /run/preserved.sha
echo 'SYNOWG TEST 0004 to 0005 to 0006 signed upgrade retained supervisor, grant and sealed profile, DSM token home and status passed via nginx SCGI'
installs=$(wc -l < /run/installs)
watch /bin/sh /root/online-repair.sh
admin_page
wait "$watch_pid"
[[ ! -e /run/synowg-web-check.sock && $(wc -l < /run/installs) == "$installs" ]]
if compgen -G '/root/synowg*.*' >/dev/null;then exit 1;fi
sha256sum -c /run/preserved.sha
echo 'SYNOWG TEST repeat of pinned repair skipped SPK and worker installation and removed temporary files'
online
[[ $(cat /run/helper.pid) == "$pid" && $("$admin" --version) == 1.0.0-0006 ]]
sha256sum -c /run/preserved.sha
echo 'SYNOWG TEST normal reinstall retained the signed 0006 worker'

# Only the test guest copies the freshly built CLI from its root-owned fixture.
checker=/fixture/target/bin/synowg
expect_failure() {
    if wait "$watch_pid";then exit 1;fi
    grep -Fxq 'SynoWG stage=cgi_enter result=1' /run/watch.log
    grep -Fxq "SynoWG stage=$1 result=$2" /run/watch.log
    if grep -Eq 'synthetic-|id=|labadmin|labuser|labdenied|127[.]0|test-|[.]cgi|admin-a' /run/watch.log;then exit 1;fi
    [[ ! -e /run/synowg-web-check.sock ]]
}
denied() {
    watch "$checker" web-check
    [[ $(curl -qs -o /run/denied -w '%{http_code}' -H 'User-Agent: synthetic-private-ua' \
        -H "X-SYNO-TOKEN: ${4:-synthetic-token-a+/=}" --cookie "$1" "$url/index.cgi") == 403 ]]
    cmp /srv/dsm_error_page /run/denied
    expect_failure "$2" "$3"
}
denied '' env_cookie 1
denied id=test-user not_admin 3 'synthetic-token-user+/='
denied id=test-admin-a dsm_exit 7 'synthetic-token-b+/='
denied id=test-admin-a env_token 2 'synthetic-token-a,duplicate'
watch "$checker" web-check
[[ $(curl -qs -o /run/denied -w '%{http_code}' --cookie id=test-admin-a -H 'X-SynoWG: 1' \
    -H 'Origin: https://installer.test' -H 'Content-Type: application/json' --data '{"action":"status"}' "$url/index.cgi") == 403 ]]
expect_failure dsm_exit 7
echo 'SYNOWG TEST missing, malformed and mismatched tokens denied, no unauthorized retry'
denied id=test-expired dsm_exit 1
denied id=test-empty dsm_empty 0
denied id=test-fail dsm_exit 12
denied id=test-invalid dsm_output 1
denied id=test-unknown account_lookup 4
auth=/usr/syno/synoman/webman/modules/authenticate.cgi
mv "$auth" /run/dsm-auth
denied id=test-admin-a dsm_exec 2
mv /run/dsm-auth "$auth"
mv /etc/synoappprivilege.db /run/empty.db
denied id=test-admin-a acl_query 2
cp /run/rules.db /etc/synoappprivilege.db
denied id=test-denied acl_denied 1 'synthetic-token-denied+/='
mv /run/empty.db /etc/synoappprivilege.db
mv "$pkg/target/bin/synowg-app-priv" /run/checker
denied id=test-admin-a acl_exec 2
mv /run/checker "$pkg/target/bin/synowg-app-priv"
echo 'SYNOWG TEST generic HTML hid all failures while the local observer distinguished cookie, DSM, admin, ACL query/deny and exec errors without secrets'
watch "$checker" web-check
REQUEST_METHOD=GET SERVER_PROTOCOL=HTTP/1.1 "$web/index.cgi" > /run/denied
grep -q '^Status: 403' /run/denied
expect_failure uid_root 0
watch "$checker" web-check
if REQUEST_METHOD=GET SERVER_PROTOCOL=invalid su -s /bin/sh http -c "$web/index.cgi" > /run/denied 2>&1;then exit 1;fi
[[ ! -s /run/denied ]]
expect_failure cgi_io 1
for field in remote server port;do
    watch "$checker" web-check
    (
        export REQUEST_METHOD=GET SERVER_PROTOCOL=HTTP/1.1 HTTP_COOKIE=id=test-admin-a
        export REMOTE_ADDR=127.0.0.1 SERVER_ADDR=127.0.0.1 SERVER_PORT=443
        case "$field" in
            remote) unset REMOTE_ADDR ;;
            server) unset SERVER_ADDR ;;
            port) unset SERVER_PORT ;;
        esac
        su -s /bin/sh http -c "$web/index.cgi" > /run/denied
    )
    grep -q '^Status: 403' /run/denied
    expect_failure "env_$field" 1
done
echo 'SYNOWG TEST root CGI, malformed protocol and missing address or port fields classified and denied'
watch "$checker" web-check
[[ $(curl -qs -o /run/denied -w '%{http_code}' --cookie id=test-admin-a -H 'X-SynoWG: 1' \
    -H 'X-SYNO-TOKEN: synthetic-token-a+/=' -H 'Origin: https://other.test' -H 'Content-Type: application/json' \
    --data '{"action":"status"}' "$url/index.cgi") == 403 ]]
cmp /srv/dsm_error_page /run/denied
expect_failure origin 403
watch "$checker" web-check
if "$checker" web-check >/dev/null 2>&1;then exit 1;fi
kill -TERM "$watch_pid"
if wait "$watch_pid";then exit 1;fi
grep -Fxq 'SynoWG stage=cgi_enter result=0' /run/watch.log
[[ ! -e /run/synowg-web-check.sock ]]
echo 'SYNOWG TEST cross-origin status denied, concurrent observer rejected, signal removed local socket'
kill "$mirror_pid" "$scgi_pid"
"$admin" revoke --purge
synopkg uninstall SynoWG
[[ ! -L $web && ! -e $pkg && ! -e /usr/local/libexec/synowg ]]
