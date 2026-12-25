// Package build exposes only the pinned native artifacts compiled by scripts/native.sh.
package build

import "embed"

//go:embed out/wg out/wg-quick out/wireguard.ko out/synowg-app-priv
var Native embed.FS
