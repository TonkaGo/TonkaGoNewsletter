package tonkagonewsletter

import (
	"bytes"
	_ "embed"
	"html/template"
	"io/fs"
	"net/http"
	"strings"

	newsletteradmin "github.com/TonkaGo/TonkaGoNewsletter/admin"
)

//go:embed studio-module.js
var studioModule string

// serveAdmin serves the plugin pages under /admin/plugins/newsletter:
// the native studio module, the shared static assets and one HTML page
// per workspace section (overview, recipients, campaigns, queue). All
// data flows through the core admin API called from the browser, so
// the pages stay stateless.
func serveAdmin(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if path == "/admin/plugins/newsletter/studio-module.js" {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write([]byte(studioModule))
		return
	}
	if strings.HasPrefix(path, "/admin/plugins/newsletter/static/") {
		name := strings.TrimPrefix(path, "/admin/plugins/newsletter/static/")
		switch name {
		case "admin.js", "admin.css":
			data, err := fs.ReadFile(newsletteradmin.Files, "static/"+name)
			if err != nil {
				http.Error(w, "failed to load newsletter asset", http.StatusInternalServerError)
				return
			}
			if strings.HasSuffix(name, ".css") {
				w.Header().Set("Content-Type", "text/css; charset=utf-8")
			} else {
				w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			}
			w.Header().Set("X-Content-Type-Options", "nosniff")
			// The bundle is recompiled into the binary; browsers must
			// revalidate so an update reaches every session.
			w.Header().Set("Cache-Control", "no-cache")
			_, _ = w.Write(data)
		default:
			http.NotFound(w, r)
		}
		return
	}
	section := "overview"
	switch {
	case strings.HasPrefix(path, "/admin/plugins/newsletter/recipients"):
		section = "recipients"
	case strings.HasPrefix(path, "/admin/plugins/newsletter/campaigns"):
		section = "campaigns"
	case strings.HasPrefix(path, "/admin/plugins/newsletter/queue"):
		section = "queue"
	}
	tmpl, err := template.ParseFS(newsletteradmin.Files,
		"templates/layout.html", "templates/"+section+".html")
	if err != nil {
		http.Error(w, "failed to load newsletter template", http.StatusInternalServerError)
		return
	}
	var output bytes.Buffer
	if err := tmpl.ExecuteTemplate(&output, "layout.html", map[string]any{"Version": BundleManifest.Version}); err != nil {
		http.Error(w, "failed to render newsletter page", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(output.Bytes())
}
