package tonkagonewsletter

import (
	"bytes"
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAdminPageCatalog(t *testing.T) {
	labels := (&newsletterBundle{}).Labels()
	paths, err := filepath.Glob("admin/templates/*.html")
	if err != nil || len(paths) < 2 {
		t.Fatal(paths, err)
	}
	for _, path := range paths {
		if filepath.Base(path) == "layout.html" {
			continue
		}
		_, err := template.New("layout.html").Funcs(template.FuncMap{"t": func(s string) string { return s }, "lang": func() string { return "en" }}).ParseFiles("admin/templates/layout.html", path)
		if err != nil {
			t.Fatal(path, err)
		}
	}
	for key := range adminLabels {
		for _, lang := range []string{"de", "fr", "it", "es"} {
			if labels[lang][key] == "" {
				t.Fatal(key, lang)
			}
		}
	}
}

func TestNewsletterDynamicLabels(t *testing.T) {
	for _, lang := range []string{"en", "de", "fr", "it", "es"} {
		labels := (&newsletterBundle{}).Labels()[lang]
		translate := func(s string) string {
			if lang == "en" {
				return s
			}
			if labels[s] == "" {
				t.Errorf("missing %s label %q", lang, s)
			}
			return labels[s]
		}
		view, err := template.New("layout.html").Funcs(template.FuncMap{"t": translate, "lang": func() string { return lang }}).ParseFiles("admin/templates/layout.html", "admin/templates/recipients.html")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err = view.Execute(&out, map[string]string{"Version": "test"}); err != nil {
			t.Fatal(err)
		}
		for _, attr := range []string{`data-unpublished="` + translate("Unpublished") + `"`, `data-no-consent="` + translate("No recipients with confirmed consent.") + `"`} {
			if !strings.Contains(out.String(), attr) {
				t.Errorf("missing %s", attr)
			}
		}
	}
}

// Visible texts belong into the catalog, not into the script.
func TestAdminScriptHasNoGermanText(t *testing.T) {
	script, err := os.ReadFile("admin/static/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	for number, line := range strings.Split(string(script), "\n") {
		if strings.ContainsAny(line, "äöüÄÖÜß") {
			t.Errorf("admin.js:%d: German text %q", number+1, strings.TrimSpace(line))
		}
	}
}
