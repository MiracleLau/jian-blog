// Package webassets embeds the admin UI and the default public theme.
package webassets

import "embed"

//go:embed admin/templates admin/static themes
var FS embed.FS
