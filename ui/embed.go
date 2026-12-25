// Package ui embeds the DSM application in the unprivileged CGI.
package ui

import _ "embed"

//go:embed index.html
var Index string

//go:embed app.css
var Style string

//go:embed i18n.js
var Messages string

//go:embed app.js
var App string

//go:embed authorize.sh
var Authorize string
