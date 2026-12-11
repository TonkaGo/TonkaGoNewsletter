package tonkagonewsletter

import (
	"embed"
	"io/fs"

	"github.com/tonkago/tonkago/bundle"
)

// Bundle bricks ship inside the binary (bricks/<key>/brick.json +
// render.html). The host loads them before the project bricks
// directory, so a project folder with the same key overrides the
// bundle brick (docs/bundles.md).
//
//go:embed all:bricks
var bundleBricks embed.FS

// Bricks implements bundle.BrickProvider.
func (newsletterBundle) Bricks() bundle.BrickSource {
	sub, err := fs.Sub(bundleBricks, "bricks")
	if err != nil {
		return bundle.BrickSource{}
	}
	return bundle.BrickSource{FS: sub, Root: "."}
}
