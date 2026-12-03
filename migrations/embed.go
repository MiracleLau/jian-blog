package migrations

import "embed"

// FS contains the ordered SQL migrations embedded into the binary.
//
//go:embed *.sql
var FS embed.FS
