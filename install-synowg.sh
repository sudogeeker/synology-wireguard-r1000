#!/bin/sh
# SynoWG DS723+ installer. Verify the complete file before running a root-private copy.
set -eu
PATH=/usr/syno/bin:/usr/sbin:/usr/bin:/sbin:/bin
export PATH
umask 077
fail() { echo "SynoWG：$*" >&2; exit 1; }
[ "$(id -u)" = 0 ] || fail '請使用 sudo /bin/sh install-synowg.sh'
version=1.0.0-0001
spk="SynoWG-r1000-DSM7.4-$version.spk"
url="https://github.com/sudogeeker/synology-wireguard-r1000/releases/download/v$version"
pkg=/var/packages/SynoWG
unit=pkgctl-SynoWG.service
source_dir=$(CDPATH='' cd -P "$(dirname "$0")" && pwd -P)
source_file=$source_dir/$(basename "$0")
field() {
    awk -F= -v key="$1" '$1==key {gsub(/"/,"",$2); print $2}' "$2"
}
case "$(field unique /etc.defaults/synoinfo.conf)" in
    synology_r1000_723+|synology_r1000_ds723+) ;;
    *) fail '只支援 DS723+ r1000' ;;
esac
[ "$(uname -m)" = x86_64 ] || fail '架構不符'
[ "$(uname -r)" = 4.4.302+ ] || fail '核心或架構不符'
case "$(field productversion /etc.defaults/VERSION)" in
    7.4|7.4.*) ;;
    *) fail '需要 DSM 7.4 系列' ;;
esac
[ "$(field buildnumber /etc.defaults/VERSION)" -ge 90074 ] || fail '需要 build 90074 以上'
for tool in sha256sum synopkg systemctl flock; do
    command -v "$tool" >/dev/null || fail "缺少 $tool"
done
exec 9</root
flock -n 9 || fail '已有安裝作業執行中'
work=$(mktemp -d /root/synowg-install.XXXXXXXX)
installed=no
started=no
authorized=no
active() { systemctl is-active --quiet "$unit"; }
matches() {
    [ "$(field package "$pkg/INFO")" = SynoWG ] &&
        [ "$(field version "$pkg/INFO")" = "$version" ]
}
# Invoked by the EXIT trap, including on a failed authorization.
# shellcheck disable=SC2317
cleanup() {
    result=$?
    trap - EXIT
    if [ "$result" -ne 0 ]; then
        if [ "$authorized" = yes ]; then
            "$work/synowg" revoke 9<&- || echo '請手動核對管理服務是否已撤銷' >&2
        fi
        if [ "$installed" = yes ] && matches; then
            synopkg uninstall SynoWG 9<&- || echo '請在套件中心檢查 SynoWG 移除結果' >&2
        elif [ "$started" = yes ] && matches && active; then
            synopkg stop SynoWG 9<&- || echo '請在套件中心檢查 SynoWG 啟停狀態' >&2
        fi
    fi
    rm -rf "$work"
    exit "$result"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
cd "$work"
cat > release.pub <<'KEY'
-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAsQJ8e9d/oTYESikK+D6Dfkz+JL7YxXni+zJzpAASNuo=
-----END PUBLIC KEY-----
KEY
fetch() {
    if [ "$offline" = yes ]; then
        [ -f "$source_dir/$1" ] || fail "缺少離線檔案 $1"
        [ ! -L "$source_dir/$1" ] || fail "離線檔案缺少或格式錯誤：$1"
        cp "$source_dir/$1" "$1"
    else
        curl -fsSL --proto '=https' --proto-redir '=https' --connect-timeout 15 \
            --max-time 180 --retry 2 -o "$1" "$url/$1" || fail "無法下載 $1，請確認 v$version 已公開或使用離線檔案"
    fi
}
verify() {
    digest=$(awk -v name="$1" 'length($1)==64 && $1 ~ /^[a-f0-9]+$/ && $0==$1 "  " name {print $1}' SHA256SUMS)
    [ "${#digest}" = 64 ] || fail "簽章清單缺少唯一的 $1 摘要"
    printf '%s  %s\n' "$digest" "$1" | sha256sum -c - || fail "$1 驗證失敗"
}
# The signed single-file build embeds the two digests from the verified release manifest.
bundled=no
if [ "$bundled" = yes ]; then
    command -v base64 >/dev/null || fail '缺少 base64'
    sed '1,/^__SYNOWG_SPK__$/d' "$source_file" | base64 -d > "$spk" || fail '無法解開安裝檔'
else
    offline=no
    for file in "$spk" SHA256SUMS SHA256SUMS.sig; do
        if [ -e "$source_dir/$file" ]; then offline=yes; fi
    done
    echo "正在驗證 SynoWG v$version 發行簽章…"
    fetch SHA256SUMS
    fetch SHA256SUMS.sig
    openssl pkeyutl -verify -rawin -pubin -inkey release.pub -in SHA256SUMS \
        -sigfile SHA256SUMS.sig || fail '簽章驗證失敗，請確認檔案來源及 OpenSSL 支援 Ed25519 -rawin'
    fetch "$spk"
fi
verify "$spk"
if [ ! -e "$pkg" ] && [ ! -L "$pkg" ]; then
    synopkg install "$work/$spk" 9<&- || fail 'DSM 安裝失敗，請查看套件中心的提示'
    installed=yes
fi
matches || fail '套件名稱或版本不符，請從 DSM 檢查套件狀態'
src="$pkg/target/bin/synowg"
[ -f "$src" ] || fail '管理程式不存在'
[ ! -L "$src" ] || fail '找不到正常的管理程式'
cp "$src" synowg
verify synowg
chmod 700 synowg
if ! active; then
    synopkg start SynoWG 9<&- || fail 'DSM 套件啟動失敗'
    started=yes
fi
active || fail 'DSM 套件尚未就緒'
existing=no
if [ -e /usr/local/libexec/synowg ]; then existing=yes; fi
./synowg authorize 9<&- || fail '管理元件授權失敗，請查看上方訊息後重試'
if [ "$existing" = no ]; then authorized=yes; fi
./synowg preflight 9<&- || fail '核心相容性檢查未通過'
echo '安裝及核心檢查完成。請開啟 DSM 主選單 → SynoWG，設定隧道並測試握手。'
exit 0
