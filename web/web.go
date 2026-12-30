// Package web embeds the templates and static files.
package web

import "embed"

//go:embed all:templates static i18n
var FS embed.FS
