// Package migrations owns the Newsletter schema and campaign class.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
