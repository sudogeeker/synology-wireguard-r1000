#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p build/cache

verify() {
    printf '%s  %s\n' "$1" "$2" | sha256sum --check --status
}

# Never extract a partial download or a file that differs from the pinned release.
while read -r digest url; do
    [[ $digest == \#* || -z $digest ]] && continue
    case $url in
        *.txz) file=${url##*/} ;;
        */WireGuard/*)
            project=${url#*/WireGuard/}
            file="${project%%/*}-${url##*/v}.tar.gz" ;;
        *) echo 'Unknown source format' >&2; exit 1 ;;
    esac
    target=build/cache/$file
    if [[ ! -f $target ]] || ! verify "$digest" "$target"; then
        tmp=$(mktemp "$target.XXXXXXXX")
        trap 'rm -f "$tmp"' EXIT
        curl -fsSL --proto '=https' --proto-redir '=https' --retry 4 \
            --connect-timeout 30 --max-time 1800 "$url" -o "$tmp"
        verify "$digest" "$tmp" || { echo "SHA256 mismatch: $file" >&2; exit 1; }
        mv -f "$tmp" "$target"
        trap - EXIT
    fi
    echo "Verified $file"
done < build/sources.lock
