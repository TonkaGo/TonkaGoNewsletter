package tonkagonewsletter

import (
	"html/template"
	"net/http"
	"strings"
)

// adminStatus is the data behind the admin status page. The real
// campaign/recipient/queue views move here in the bundle roadmap.
type adminStatus struct {
	Version string
	Path    string
	Feature string
	Bundled bool
	Moved   bool
}

func serveAdmin(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/admin/plugins/newsletter")
	feature := "Übersicht"
	switch {
	case strings.HasPrefix(path, "/recipients"):
		feature = "Empfängerauswahl"
	case strings.HasPrefix(path, "/campaigns"):
		feature = "Kampagnen"
	case strings.HasPrefix(path, "/queue"):
		feature = "Warteschlange"
	}
	status := adminStatus{Version: BundleManifest.Version, Path: path, Feature: feature}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := adminTemplate.Execute(w, status); err != nil {
		http.Error(w, "newsletter bundle render failed", http.StatusInternalServerError)
	}
}

var adminTemplate = template.Must(template.New("newsletter-admin").Parse(`<!doctype html>
<html lang="de"><head><meta charset="utf-8"><title>TonkaGoNewsletter</title></head>
<body>
<h1>TonkaGoNewsletter {{ .Version }}</h1>
<p>Bereich: {{ .Feature }}</p>
<p>Die Newsletter-Mechanik (Empfänger, Kampagnen, Warteschlange) zieht Schritt
für Schritt aus dem Core hierher; der Core behält SMTP, E-Mail-Dokumente,
Mail-Log und Einwilligungsspeicher.</p>
</body></html>`))
