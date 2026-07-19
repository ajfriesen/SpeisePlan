// Package web embeds the static assets (CSS, JS) served to the browser.
package web

import "embed"

//go:embed static
var Static embed.FS
