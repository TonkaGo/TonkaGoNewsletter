package tonkagonewsletter

import (
	"bytes"
	_ "embed"
	"github.com/TonkaGo/TonkaGoCore/bundle"
	"html/template"
	"io/fs"
	"net/http"
	"strings"

	newsletteradmin "github.com/TonkaGo/TonkaGoNewsletter/admin"
)

//go:embed studio-module.js
var studioModule string

// adminPage is one section of the bundle; Key names its template.
type adminPage struct{ Key, Label, Icon, Route string }

var adminPages = []adminPage{
	{"overview", "Overview", "grid_view", "/admin/plugins/newsletter"},
	{"recipients", "Recipients", "group", "/admin/plugins/newsletter/recipients"},
	{"campaigns", "Campaigns", "campaign", "/admin/plugins/newsletter/campaigns"},
	{"queue", "Queue", "outgoing_mail", "/admin/plugins/newsletter/queue"},
	{"settings", "Delivery", "tune", "/admin/plugins/newsletter/settings"},
}

// serveAdmin serves the plugin area under /admin/plugins/newsletter: the
// API (admin_api.go), the native studio module, the static assets and
// one HTML page per section. The pages load their data from the API.
func (b *newsletterBundle) serveAdmin(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, apiPrefix+"/") {
		b.api.ServeHTTP(w, r)
		return
	}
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
				http.Error(w, bundle.Translator(r)("Could not load asset."), http.StatusInternalServerError)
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
	section := adminPages[0].Key
	for _, page := range adminPages[1:] {
		if strings.HasPrefix(path, page.Route) {
			section = page.Key
		}
	}
	t := bundle.Translator(r)
	lang := func() string {
		if lang := r.Header.Get("X-Tonkago-Language"); lang != "" {
			return lang
		}
		return "en"
	}
	w.Header().Set("Cache-Control", "private, no-store")
	tmpl, err := template.New("layout.html").Funcs(template.FuncMap{"t": t, "lang": lang}).ParseFS(newsletteradmin.Files,
		"templates/layout.html", "templates/"+section+".html")
	if err != nil {
		http.Error(w, bundle.Translator(r)("Could not load template."), http.StatusInternalServerError)
		return
	}
	var output bytes.Buffer
	if err := tmpl.ExecuteTemplate(&output, "layout.html", map[string]any{"Section": section, "Pages": adminPages}); err != nil {
		http.Error(w, bundle.Translator(r)("Could not render page."), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(output.Bytes())
}
