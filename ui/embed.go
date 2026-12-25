// Package ui contains the DSM administrator application. Assets are served after session checks.
package ui

import "embed"

//go:embed index.html app.css i18n.js app.js
var Assets embed.FS

//go:embed authorize.sh
var Authorize string
