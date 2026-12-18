// Package migrations holds the goose migrations of the newsletter
// bundle (version table goose_bundle_newsletter). The newsletter_*
// tables were first created by the core migrations 0001 and 0058, which
// always run before these; the bundle owns them from here on.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
