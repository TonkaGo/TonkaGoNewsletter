package tonkagonewsletter

import (
    "io/fs"
    "strings"
    "testing"

    "github.com/tonkago/tonkago/bundle"
)

// The newsletter-signup brick ships inside the bundle binary; the
// host loads it before the project bricks directory.
func TestBundleShipsBricks(t *testing.T) {
    provider, ok := Bundle().(bundle.BrickProvider)
    if !ok {
        t.Fatal("newsletter bundle does not implement bundle.BrickProvider")
    }
    source := provider.Bricks()
    if source.FS == nil {
        t.Fatal("brick source FS is nil")
    }
    for _, key := range BundleManifest.BrickKeys {
        manifest, err := fs.ReadFile(source.FS, key+"/brick.json")
        if err != nil {
            t.Fatalf("brick %s manifest: %v", key, err)
        }
        if !strings.Contains(string(manifest), `"key": "`+key+`"`) {
            t.Fatalf("brick %s manifest key mismatch: %s", key, manifest)
        }
        if _, err := fs.ReadFile(source.FS, key+"/render.html"); err != nil {
            t.Fatalf("brick %s render template: %v", key, err)
        }
    }
}
