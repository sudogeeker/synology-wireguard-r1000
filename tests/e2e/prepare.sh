#!/bin/bash
# Build only the isolated lab image. The guest boots a real systemd with a small set of lab units.
set -euo pipefail
cd "$(dirname "$0")/../.."
vm=$PWD/build/work/vm
rd=$vm/root
work=$vm/e2e
[[ -f $rd/synowg-lab && ! -L $rd ]]
rm -rf "${work:?}"
install -d -m 0700 "$work"
mkdir -p "$work/tools" "$rd/lab-keys"
# The independent Linux peer uses an unmodified, host-native upstream wg.
tar -xf build/cache/wireguard-tools-1.0.20260223.tar.gz --strip-components=1 -C "$work/tools"
make -s -C "$work/tools/src" -j3 wg WIREGUARD_TOOLS_VERSION=1.0.20260223
install -m 0755 "$work/tools/src/wg" "$work/wg"
ssh-keygen -q -t ed25519 -N '' -C synowg-guest-only -f "$work/admin.key"
cp "$work/admin.key.pub" "$rd/lab-keys/"
openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:P-256 -x509 -nodes -days 2 \
    -subj '/CN=nas.test' -addext 'subjectAltName=IP:192.0.2.1,IP:10.77.0.2' \
    -keyout "$rd/lab-keys/web.key" -out "$work/nas.crt" 2>"$work/openssl.log"
cp "$work/nas.crt" "$rd/lab-keys/"
# Build a minimal target. The original administrator-authorized unit is installed by synowg.
units=$rd/lib/systemd/system
rm -rf "${units:?}" "$rd/lib/systemd/system-generators" "$rd/usr/lib/systemd/system-generators"
mkdir -p "$units"
for name in basic sysinit local-fs sockets paths timers slices swap; do
    cat >"$units/$name.target" <<EOF
[Unit]
Description=Lab $name
DefaultDependencies=no
EOF
done
cat > "$units/multi-user.target" <<'EOF'
[Unit]
Description=Isolated SynoWG lab
Requires=basic.target
Wants=lab.service
After=basic.target
EOF
cat > "$units/lab.service" <<'EOF'
[Unit]
Description=Test console on the private QEMU serial port
[Service]
ExecStart=/usr/bin/bash /lab-guest
StandardOutput=tty
StandardError=tty
TTYPath=/dev/ttyS0
EOF
cat > "$units/pkgctl-SynoWG.service" <<'EOF'
[Unit]
Description=DSM package controller fixture
ConditionPathIsDirectory=/var/packages/SynoWG/target
[Service]
User=SynoWG
Group=SynoWG
Type=oneshot
RemainAfterExit=yes
Environment=SYNOPKG_PKGDEST=/var/packages/SynoWG/target SYNOPKG_PKGVAR=/var/packages/SynoWG/var
ExecStart=/var/packages/SynoWG/scripts/start-stop-status start
ExecStop=/var/packages/SynoWG/scripts/start-stop-status stop
StandardOutput=tty
StandardError=tty
[Install]
WantedBy=multi-user.target
EOF
cat > "$units/lab-ssh.service" <<'EOF'
[Unit]
Description=One explicitly requested SSH window inside the isolated VM
ConditionPathExists=/run/lab.host
[Service]
ExecStart=/usr/sbin/dropbear -F -E -w -s -j -k -p 192.0.2.1:22 -r /run/lab.host
SuccessExitStatus=1
StandardError=tty
EOF
cat > "$units/lab-web.service" <<'EOF'
[Unit]
Description=Unprivileged HTTPS and CGI fixture
[Service]
User=http
Group=http
ExecStart=/usr/sbin/lighttpd -D -f /lab-web.conf
StandardError=tty
EOF
cat > "$rd/lab-web.conf" <<'EOF'
server.modules = ( "mod_openssl", "mod_cgi" )
server.document-root = "/srv"
server.port = 5001
server.bind = "0.0.0.0"
server.use-ipv6 = "disable"
server.follow-symlink = "enable"
cgi.assign = ( ".cgi" => "" )
ssl.engine = "enable"
ssl.pemfile = "/lab-keys/nas.crt"
ssl.privkey = "/lab-keys/web.key"
mimetype.assign = ( ".html" => "text/html", ".png" => "image/png" )
EOF
install -m 0755 tests/e2e/init.sh "$rd/lab-init"
install -m 0755 tests/e2e/guest.sh "$rd/lab-guest"
mkdir -p "$rd/srv/webman"
touch "$rd/synowg-token-required"
cat > "$rd/srv/webman/login.cgi" <<'EOF'
#!/bin/sh
set -eu
[ -e /synowg-lab ] && [ "$REQUEST_METHOD" = GET ] && [ "$QUERY_STRING" = enable_syno_token=yes ] || exit 1
printf 'Content-Type: application/json\r\nCache-Control: no-store\r\n\r\n'
case "${HTTP_COOKIE:-}" in
    id=test-admin-a|id=test-admin-b|id=test-user|id=test-denied)
        printf '{"success":true,"SynoToken":"synthetic-token-%s+/="}' "${HTTP_COOKIE##*-}" ;;
    *) printf '{"success":false}' ;;
esac
EOF
chmod 0755 "$rd/srv/webman/login.cgi"
head -c 65536 /dev/urandom > "$rd/srv/download.bin"
sha256sum "$rd/srv/download.bin" | cut -d' ' -f1 > "$work/download.sha256"
chmod 0644 "$rd/srv/download.bin" "$rd/lab-keys/nas.crt"
# Only the isolated test client can post a fixed-size buffer for a digest check.
cat > "$rd/srv/checksum.cgi" <<'EOF'
#!/bin/sh
set -eu
[ -e /synowg-lab ] && [ "$REQUEST_METHOD" = POST ] && [ "$REMOTE_ADDR" = 10.77.0.3 ] && [ "$CONTENT_LENGTH" = 65536 ] || exit 1
printf 'Content-Type: text/plain\r\n\r\n'
sha256sum | cut -d' ' -f1
EOF
chmod 0755 "$rd/srv/checksum.cgi"
# Keep the Debian sudoers policy and exercise its password-authenticated sudo group.
for step in auth account password session; do
    echo "$step required pam_unix.so" > "$rd/etc/pam.d/common-$step"
done
cp "$rd/etc/pam.d/common-session" "$rd/etc/pam.d/common-session-noninteractive"
chmod 0755 "$rd/usr/bin/sudo"
truncate -s 160M "$work/volume.img"
mkfs.ext4 -q -F -O ^metadata_csum_seed,^orphan_file "$work/volume.img"
