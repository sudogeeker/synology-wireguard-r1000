#!/bin/sh
# SynoWG DS723+ installer. Verify the complete file before running a root-private copy.
set -eu
PATH=/usr/syno/bin:/usr/sbin:/usr/bin:/sbin:/bin
export PATH
umask 077
fail() { echo "SynoWG：$*" >&2; exit 1; }
[ "$(id -u)" = 0 ] || fail '請使用 sudo /bin/sh install-synowg.sh'
version=1.0.0-0006
diagnose=no
upgrade=no
update_prefix=
[ "$#" -le 1 ] || fail '僅接受一個操作參數'
case "${1-}" in
    '') ;;
    --diagnose) diagnose=yes ;;
    --upgrade-helper) upgrade=yes ;;
    --repair) upgrade=yes; diagnose=yes ;;
    *) fail '僅接受 --diagnose、--upgrade-helper 或 --repair' ;;
esac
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
restore_start=no
active() { systemctl is-active --quiet "$unit"; }
run_pkg() (
    # Package Center must create traversable UI parents. Keep the private
    # staging directory and all privileged operations under umask 077.
    umask 022
    if [ "$diagnose" = yes ]; then
        # DSM's JSON may include the initiating account and local paths.
        synopkg "$@" 9<&- >/dev/null 2>&1
    else
        synopkg "$@" 9<&-
    fi
)
matches() {
    [ "$(field package "$pkg/INFO")" = SynoWG ] &&
        [ "$(field version "$pkg/INFO")" = "${1:-$version}" ]
}
previous() {
    matches 1.0.0-0001 || matches 1.0.0-0002 || matches 1.0.0-0003 || matches 1.0.0-0004 || matches 1.0.0-0005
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
            run_pkg uninstall SynoWG || echo '請在套件中心檢查 SynoWG 移除結果' >&2
        elif [ "$restore_start" = yes ] && ! active && { previous || matches; }; then
            run_pkg start SynoWG || echo '請在套件中心檢查 SynoWG 更新結果' >&2
        elif [ "$started" = yes ] && matches && active; then
            run_pkg stop SynoWG || echo '請在套件中心檢查 SynoWG 啟停狀態' >&2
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
regular() {
    if [ ! -f "$1" ] || [ -L "$1" ]; then fail '管理程式檔案格式錯誤'; fi
}
check_previous() (
    cd "$pkg/target"
    for item in ui/index.cgi bin/synowg-app-priv bin/synowg; do
        regular "$item"
    done
    if matches 1.0.0-0005; then
        sha256sum -c - <<'FIFTH' || fail '已安裝的程式與 0005 發行檔不符，已停止更新'
28dd66468fbe83a31d63d47acff66802852b8b569f3a1e74a558b9f5e5cced44  ui/index.cgi
75d4fb8031a00275cd0591c187a2a45d5a957e8993d4fa96b4857e0086e2a8f1  bin/synowg-app-priv
8e5838513ef418d9be5601edf3dd7c1215aeef22bd5f5c4d4533b3732bc723f5  bin/synowg
FIFTH
        exit 0
    fi
    if matches 1.0.0-0004; then
        sha256sum -c - <<'FOURTH' || fail '已安裝的程式與 0004 發行檔不符，已停止更新'
088366e50a68967b0e6cdee11e423e0ac7c0d65b7d85c631dad77a2f9b95da8d  ui/index.cgi
75d4fb8031a00275cd0591c187a2a45d5a957e8993d4fa96b4857e0086e2a8f1  bin/synowg-app-priv
6214d9b603c983fb7dd1a4b403fd1e1d61925c809a301a83d8d884c8111a081e  bin/synowg
FOURTH
        exit 0
    fi
    if matches 1.0.0-0003; then
        sha256sum -c - <<'THIRD' || fail '已安裝的程式與 0003 發行檔不符，已停止更新'
a561dc2fd86e28426a4d90559862d36f2b8d5dfc22ca922cadd9b3dfb24ff6a9  ui/index.cgi
75d4fb8031a00275cd0591c187a2a45d5a957e8993d4fa96b4857e0086e2a8f1  bin/synowg-app-priv
a88ac4b86f87ad68922bda8d4b811788118654a3fa78317a49c396d52df24be6  bin/synowg
THIRD
        exit 0
    fi
    sha256sum -c - <<'PREVIOUS' || fail '已安裝的程式與 0001／0002 發行檔不符，已停止更新'
b3a870ae65eca1bed296afd007baf8e1bfb92056a1b8fcfd57804aabd048e887  ui/index.cgi
9a3990250d0b6cf413ca915fa60c868bf07421828b212e3c121f5043ba70e259  bin/synowg-app-priv
fca879214f7238cd8d72bef886afddeb1498d549e77019f7f990b7bde5e464f1  bin/synowg
PREVIOUS
)
check_desktop() (
    cd /
    web=/usr/syno/synoman/webman/3rdparty/SynoWG
    if [ ! -d "$web" ] || [ "$(readlink -f "$web")" != "$(readlink -f "$pkg/target/ui")" ]; then
        fail 'desktop=link-error，DSM 未連結 SynoWG 的 ui 目錄'
    fi
    # Run a fixed, read-only check as DSM's Web account. Never source package files.
    # shellcheck disable=SC2016
    check='
        cd /usr/syno/synoman/webman/3rdparty/SynoWG || exit 1
        test -r config && test -x index.cgi && test -x ../bin/synowg-app-priv || exit 1
        for size in 16 24 32 48 64 72 128 256; do
            test -r "images/icon_${size}.png" || exit 1
        done'
    if command -v sudo >/dev/null; then
        sudo -n -u http -- /bin/sh -c "$check" 9<&- || fail 'desktop=http-access-error，DSM Web 帳戶無法讀取選單、圖示或 CGI'
    else
        su -s /bin/sh http -c "$check" 9<&- || fail 'desktop=http-access-error，DSM Web 帳戶無法讀取選單、圖示或 CGI'
    fi
    cache=/var/cache/js_config_parser/config/DSM.json
    menu=unknown
    if [ -s "$cache" ]; then
        menu=pending
        if grep -Fq '"org.sudogeeker.SynoWG"' "$cache"; then menu=registered; fi
    fi
    echo "SynoWG SPK=$version desktop=linked http_access=ok menu_cache=$menu"
)
check_portal() {
    # Anonymous loopback probes only. Do not follow redirects or request a login.
    pending='anonymous=unverified cgi_execution=unverified admin_home=unverified admin_status=unverified'
    if [ ! -r /etc/synoinfo.conf ] || ! command -v curl >/dev/null; then
        echo "SynoWG loopback unavailable $pending"
        return 0
    fi
    port=$(field secure_admin_port /etc/synoinfo.conf)
    case "$port" in
        '') port=5001 ;;
        *[!0-9]*) echo "SynoWG loopback invalid_port $pending"; return 0 ;;
    esac
    base="https://127.0.0.1:$port/webman/3rdparty/SynoWG"
    probe() {
        curl -q -ks --noproxy '*' --max-time 4 --max-filesize 65536 -w '%{http_code}' -o "$2" "$base/$1" || :
    }
    icon=$(probe images/icon_64.png "$work/icon.png")
    cgi=$(probe index.cgi "$work/cgi-response")
    echo "SynoWG loopback icon=$icon cgi=$cgi"
    if [ "$icon" = 200 ]; then
        # An HTML error page can also return HTTP 200.
        expected=75b74d594b91a6d4644bcf8dd79f71ebcf877ac42c01df2ec0749b38852826c9
        echo "$expected  icon.png" | sha256sum -c - >/dev/null || fail 'desktop=icon-error，DSM 回傳的圖示與發行檔不符'
    fi
    denied=unverified
    executed=unverified
    if [ "$cgi" = 403 ] || [ "$cgi" = 401 ]; then
        denied=denied
        if [ "$cgi" = 403 ] && command -v cmp >/dev/null && printf '%s\n' 'DSM administrator session required' | cmp -s - "$work/cgi-response"; then
            executed=confirmed
        fi
    fi
    echo "SynoWG anonymous=$denied cgi_execution=$executed admin_home=unverified admin_status=unverified"
    if [ "$executed" = unverified ]; then
        echo '匿名回應無法確認 CGI 是否執行，管理員首頁和狀態仍待驗證。'
    fi
    case "$icon/$cgi" in
        404/*|*/404) echo 'SynoWG desktop=404' ;;
        5??/*|*/5??) echo 'SynoWG desktop=server-error' ;;
        *) return 0 ;;
    esac
    # An intercepted error is exactly when local observation may be useful.
    [ "$diagnose" = yes ] || fail 'DSM 本機入口回報錯誤，請核對上方診斷'
}
# The single-file build embeds digests for the SPK and all three management binaries.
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
helper=/usr/local/libexec/synowg
swu="SynoWG-r1000-$version.swu"
existing=no
switch_helper=no
if [ "$diagnose" = yes ]; then
    if ! active || [ ! -d "$helper" ] || [ ! -d "$pkg" ]; then
        fail '診斷更新僅適用已啟動且已授權的 SynoWG'
    fi
fi
if [ -e "$helper" ] || [ -L "$helper" ]; then
    existing=yes
    prior=$(readlink "$helper/current") || fail '既有管理工具版本不明'
    case "$prior" in
        "$version") ;;
        1.0.0-0001|1.0.0-0003|1.0.0-0004|1.0.0-0005)
            [ "$upgrade" = yes ] || fail '請使用 --upgrade-helper 或 --repair 同步更新已簽章的管理工具'
            if ! active || [ ! -S /run/synowg/local.sock ]; then fail '請先啟動套件及原管理服務'; fi
            if [ "$bundled" = yes ]; then
                [ -n "$update_prefix" ] || fail '此建置缺少管理工具的更新簽章'
                printf '%s' "$update_prefix" | base64 -d > "$swu" || fail '更新簽章格式錯誤'
            else
                fetch "$swu"
                verify "$swu"
            fi
            switch_helper=yes ;;
        *) fail '管理工具版本不符，已停止更新' ;;
    esac
fi
if [ "$diagnose" = yes ] && [ "$upgrade" = no ] && ! matches; then
    fail '僅觀察已安裝的同版套件，升級請使用 --repair'
fi
if [ ! -e "$pkg" ] && [ ! -L "$pkg" ]; then
    run_pkg install "$work/$spk" || fail 'DSM 安裝失敗，請查看套件中心的提示'
    installed=yes
elif previous && ! matches; then
    check_previous
    if active; then restore_start=yes; fi
    echo "透過 DSM 更新 SynoWG 至 $version，套件會短暫停用…"
    run_pkg install "$work/$spk" || fail 'DSM 套件更新失敗，請核對套件中心狀態'
fi
matches || fail '套件名稱或版本不符，請從 DSM 檢查套件狀態'
src="$pkg/target/bin/synowg"
regular "$src"
cp "$src" synowg
verify synowg
chmod 700 synowg
if [ "$bundled" = yes ]; then
    for item in ui/index.cgi bin/synowg-app-priv; do
        regular "$pkg/target/$item"
        cp "$pkg/target/$item" "${item##*/}"
        verify "${item##*/}"
    done
fi
if ! active; then
    run_pkg start SynoWG || fail 'DSM 套件啟動失敗'
    if [ "$restore_start" = no ]; then started=yes; fi
fi
active || fail 'DSM 套件尚未就緒'
check_desktop
check_portal
if [ "$switch_helper" = yes ]; then
    # Reconstruct the signed SWU from the pinned private copy. The original
    # worker verifies the signature, platform, ABI digest and monotonic version.
    if [ "$bundled" = yes ]; then cat synowg >> "$swu"; fi
    echo "正在由原授權服務驗證簽章並更新管理工具 $prior → $version…"
    ./synowg upgrade "$swu" 9<&- || fail '管理工具更新失敗，請核對原服務狀態'
fi
if [ "$existing" = yes ]; then
    [ "$(readlink "$helper/current")" = "$version" ] || fail '管理工具尚未切換至目標版本'
    regular "$helper/$version/synowg"
    expected=$(sha256sum synowg)
    echo "${expected%% *}  $helper/$version/synowg" | sha256sum -c - >/dev/null || fail '管理工具摘要不符'
elif [ "$diagnose" = no ]; then
    ./synowg authorize 9<&- || fail '管理元件授權失敗，請查看上方訊息後重試'
    authorized=yes
fi
if [ "$diagnose" = yes ]; then
    # Observation starts after the update has committed. No profile data is printed.
    restore_start=no
    started=no
    ./synowg preflight 9<&- >/dev/null || fail '核心相容性檢查未通過'
    echo "SynoWG helper=$version preflight=ok"
    echo '管理頁路徑 /webman/3rdparty/SynoWG/index.cgi'
    ./synowg web-check 9<&-
    exit 0
fi
./synowg preflight 9<&- || fail '核心相容性檢查未通過'
echo '安裝及核心檢查完成。請重新載入 DSM，從主選單開啟 SynoWG。'
echo '管理頁路徑 /webman/3rdparty/SynoWG/index.cgi'
exit 0
