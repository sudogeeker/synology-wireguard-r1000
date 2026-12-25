#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
bash scripts/fetch.sh
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
export GNUPGHOME=$stage/keys
mkdir -m 700 "$GNUPGHOME"
fp=AB9942E6D4A4CFC3412620A749FC7012A5DE03AE
curl -fsSL --retry 3 "https://keys.openpgp.org/vks/v1/by-fingerprint/$fp" | gpg --batch --import
verify() {
    local project=$1 version=$2 commit=$3 gitdir=$stage/$1
    git clone -q --depth 1 -b "v$version" "https://git.zx2c4.com/$project" "$gitdir"
    [[ $(git -C "$gitdir" rev-parse HEAD) == "$commit" ]]
    git -C "$gitdir" verify-tag --raw "v$version" 2>"$stage/status"
    grep -F "VALIDSIG $fp " "$stage/status"
    mkdir "$stage/$project-snapshot" "$stage/$project-signed"
    git -C "$gitdir" archive HEAD | tar -xf - -C "$stage/$project-signed"
    tar -xzf "build/cache/$project-$version.tar.gz" --strip-components=1 -C "$stage/$project-snapshot"
    diff --no-dereference -qr "$stage/$project-signed" "$stage/$project-snapshot"
}
verify wireguard-linux-compat 1.0.20220627 18fbcd68a35a892527345dc5679d0b2d860ee004
verify wireguard-tools 1.0.20260223 49ce333da02056ae7b22ee2aeb6afe8aaed79b19
