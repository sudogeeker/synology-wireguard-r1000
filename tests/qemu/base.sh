#!/bin/bash
# Guest-only test identities, version files and persistent lab volumes.
set -euo pipefail
[[ -e /synowg-lab && -b /dev/sata1 ]] || exit 1
phase=$1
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
labdenied:x:112:110:Denied:/:/bin/sh
EOF
cat > /etc/group <<'EOF'
root:x:0:
administrators:x:101:labadmin,labdenied
http:x:102:
SynoWG:x:103:
users:x:110:labadmin,labuser,labdenied
EOF
echo 'unique="synology_r1000_723+"' > /etc.defaults/synoinfo.conf
cat > /etc.defaults/VERSION <<'EOF'
productversion="7.4.1"
buildnumber="90080"
smallfixnumber="2"
EOF
echo "SynoWG lab service" > /srv/index.html
if [[ $phase != delay ]];then
    echo "198.18.0.2 server.test" > /etc/hosts
fi
chmod 755 /usr/local /etc/systemd/system /var/packages /var /usr /etc /usr/bin /srv
