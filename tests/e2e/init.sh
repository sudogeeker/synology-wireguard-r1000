#!/bin/bash
# Guest PID 1 only. The emulated USB Ethernet link terminates in an isolated Linux namespace.
set -euo pipefail
[[ $$ == 1 && -e /synowg-lab && -b /dev/sata1 ]] || exit 1
trap 'echo "SYNOWG TEST lab init failed at $LINENO"; busybox poweroff -f' ERR
umask 022
echo "$1" > /run/lab.boot
mkdir -p /dev/pts /dev/shm /var/tmp /var/log /srv/webman/3rdparty /etc/ssl /run/lock
mount -t devpts devpts /dev/pts -o mode=620,ptmxmode=666
mount -t tmpfs tmpfs /dev/shm
chmod 1777 /tmp /var/tmp
echo '192.0.2.2 server.test' > /etc/hosts
echo '127.0.0.1 localhost nas.test' >> /etc/hosts
hostname nas.test
echo /bin/sh > /etc/shells
echo 'root:*:19000:0:99999:7:::' > /etc/shadow
chmod 0600 /etc/shadow
if [[ $1 == fresh ]];then
    sed -i 's|^labadmin:.*|labadmin:x:110:110:Admin:/home/labadmin:/bin/sh|' /etc/passwd
    printf 'labadmin:%s:19000:0:99999:7:::\n' "$(cat /lab-keys/admin.hash)" >> /etc/shadow
    echo 'sudo:x:27:labadmin' >> /etc/group
    # Restore Debian sudo's normal mode only inside this private initramfs.
    chmod 4755 /usr/bin/sudo
fi
rm -f /lab-keys/admin.hash
echo 'nobody:x:65534:65534:nobody:/:/bin/sh' >> /etc/passwd
cat >> /etc/group <<'EOF'
nogroup:x:65534:
tty:x:5:
systemd-journal:x:999:
EOF
echo 'ID=synowg-lab' > /etc/os-release
if [[ ! -s /volume/machine-id ]];then
    tr -d '-' < /proc/sys/kernel/random/uuid > /volume/machine-id
fi
cp /volume/machine-id /etc/machine-id
ln -s /var/packages/SynoWG/target/ui /srv/webman/3rdparty/SynoWG
chown 0:102 /lab-keys/web.key
chmod 0640 /lab-keys/web.key
ip link set lo up
for module in usb-common usbcore xhci-hcd xhci-pci mii usbnet cdc_ether; do
    insmod "/lib/modules/$module.ko"
done
for _ in $(seq 1 60); do
    [ ! -e /sys/class/net/usb0 ] || ip link set usb0 name eth0
    [ ! -e /sys/class/net/eth0 ] || break
    sleep .2
done
ip addr add 192.0.2.1/30 dev eth0
ip link set eth0 up
ip route add default via 192.0.2.2
echo "SYNOWG TEST lab network ready"
exec /lib/systemd/systemd --system --unit=multi-user.target --log-target=console --show-status=auto
